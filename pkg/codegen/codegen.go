// Copyright 2019 DeepMap, Inc.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package codegen

import (
	"bufio"
	"bytes"
	"context"
	"embed"
	"errors"
	"fmt"
	"go/scanner"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"regexp"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"text/template"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"golang.org/x/tools/imports"
)

// Embed the templates directory
//
//go:embed templates
var templates embed.FS

// globalState stores all global state. Please don't put global state anywhere
// else so that we can easily track it.
var globalState struct {
	options Configuration
	spec    *openapi3.T
	// is31 is true when the loaded spec declares OpenAPI version >=3.1.
	// All version-aware behavior (e.g. nullable detection, webhook emission)
	// reads from this field. Do NOT expose this field to templates --
	// templates are version-blind and consume pre-computed derived fields
	// (e.g. Schema.Nullable) populated by version-aware Go helpers.
	// Adding `is31` to TemplateFunctions or branching on the OpenAPI
	// version inside a template is a layering violation.
	is31          bool
	importMapping importMap
	// initialismsMap stores initialisms as "lower(initialism) -> initialism" map.
	// List of initialisms was taken from https://staticcheck.io/docs/configuration/options/#initialisms.
	initialismsMap map[string]string
	// typeMapping is the merged type mapping (defaults + user overrides).
	typeMapping TypeMapping
	// resolvedNames maps schema path strings (e.g. "components/schemas/Pet")
	// to their resolved Go type names, assigned by the multi-pass name resolver.
	resolvedNames map[string]string
	// resolvedClientWrapperNames maps operationID to the resolved Go type name
	// for client response wrapper types (e.g., "createChatCompletion" -> "CreateChatCompletionResponseWrapper").
	resolvedClientWrapperNames map[string]string
	// streamingContentTypeRegexes are the compiled regexes (defaults + user)
	// used by ResponseContentDefinition.IsStreamingContentType.
	streamingContentTypeRegexes []*regexp.Regexp
	// contentTypeNameTags is the compiled output-options.content-types
	// mapping, resolving media types to user-configured short names for use
	// in generated type names. Nil-safe: a nil matcher matches nothing.
	contentTypeNameTags *contentTypeNameTags
	// schemaFieldTagGenerator renders struct tags for schema property
	// fields (defaults + output-options.struct-tags, including the legacy
	// yaml-tags injection). Built in Generate; lazily built for direct
	// callers via schemaFieldTagGenerator().
	schemaFieldTagGenerator *structTagGenerator
	// paramFieldTagGenerator renders struct tags for path parameter fields
	// on strict RequestObject structs; identical to the schema generator
	// except the legacy yaml-tags flag does not apply.
	paramFieldTagGenerator *structTagGenerator
}

// goImport represents a go package to be imported in the generated code
type goImport struct {
	Name string // package name
	Path string // package path
}

// String returns a go import statement
func (gi goImport) String() string {
	if gi.Name != "" {
		return fmt.Sprintf("%s %q", gi.Name, gi.Path)
	}
	return fmt.Sprintf("%q", gi.Path)
}

// importMap maps external OpenAPI specifications files/urls to external go packages
type importMap map[string]goImport

// importMappingCurrentPackage allows an Import Mapping to map to the current package, rather than an external package.
// This allows users to split their OpenAPI specification across multiple files, but keep them in the same package, which can reduce a bit of the overhead for users.
// We use `-` to indicate that this is a bit of a special case
const importMappingCurrentPackage = "-"

// GoImports returns a slice of go import statements, sorted so that the
// generated output is deterministic even when it is not passed through gofmt
// (output-options.skip-fmt), which would otherwise sort the import block.
func (im importMap) GoImports() []string {
	goImports := make([]string, 0, len(im))
	for _, v := range im {
		if v.Path == importMappingCurrentPackage {
			continue
		}
		goImports = append(goImports, v.String())
	}
	slices.Sort(goImports)
	return goImports
}

func constructImportMapping(importMapping map[string]string) importMap {
	var (
		pathToImport = importMap{}
		result       = importMap{}
	)

	{
		packagePaths := slices.Collect(maps.Values(importMapping))
		slices.Sort(packagePaths)

		for _, packagePath := range packagePaths {
			if _, ok := pathToImport[packagePath]; !ok && packagePath != importMappingCurrentPackage {
				split := strings.Split(packagePath, " ")
				if len(split) == 2 {
					// if we have 2 parts, we assume both the package name and path are provided, and we use them as is
					pathToImport[packagePath] = goImport{
						Name: split[0],
						Path: split[1],
					}
				} else {
					// otherwise, we auto-generate a package name based on the order of the imports, to ensure deterministic output
					pathToImport[packagePath] = goImport{
						Name: fmt.Sprintf("externalRef%d", len(pathToImport)),
						Path: packagePath,
					}
				}
			}
		}
	}
	for specPath, packagePath := range importMapping {
		if packagePath == importMappingCurrentPackage {
			result[specPath] = goImport{
				Path: importMappingCurrentPackage,
			}
		} else {
			result[specPath] = pathToImport[packagePath]
		}
	}
	return result
}

// Generate uses the Go templating engine to generate all of our server wrappers from
// the descriptions we've built up above from the schema objects.
// opts defines
func Generate(spec *openapi3.T, opts Configuration) (string, error) {
	return generate(spec, opts, true)
}

// generate is Generate with the validation of the spec's text optional. The
// tests of the encoders that write spec text into the generated source turn
// it off, to show that the output is well-formed whatever the text is, and
// not only for the text the validation lets through.
func generate(spec *openapi3.T, opts Configuration, validate bool) (string, error) {
	// Validate() already rejects these, but Generate is also called directly.
	if _, err := opts.Compatibility.schemaMergingVersion(); err != nil {
		return "", fmt.Errorf("invalid `compatibility` configuration: %w", err)
	}

	// This is global state
	globalState.options = opts
	globalState.spec = spec
	globalState.is31 = spec.IsOpenAPI31OrLater()
	globalState.importMapping = constructImportMapping(opts.ImportMapping)
	if opts.OutputOptions.TypeMapping != nil {
		globalState.typeMapping = DefaultTypeMapping.Merge(*opts.OutputOptions.TypeMapping)
	} else {
		globalState.typeMapping = DefaultTypeMapping
	}

	// Build the struct tag generators eagerly so invalid user templates in
	// output-options.struct-tags are reported as errors instead of being
	// skipped. Assigning here also resets any state from a prior Generate.
	schemaTagGen, err := newStructTagGenerator(
		defaultStructTagsConfig(opts.OutputOptions.EnableYamlTags).Merge(opts.OutputOptions.StructTags))
	if err != nil {
		return "", fmt.Errorf("error in output-options.struct-tags: %w", err)
	}
	globalState.schemaFieldTagGenerator = schemaTagGen
	paramTagGen, err := newStructTagGenerator(
		defaultStructTagsConfig(false).Merge(opts.OutputOptions.StructTags))
	if err != nil {
		return "", fmt.Errorf("error in output-options.struct-tags: %w", err)
	}
	globalState.paramFieldTagGenerator = paramTagGen

	filterOperationsByTag(spec, opts)
	filterOperationsByOperationID(spec, opts)
	if !opts.OutputOptions.SkipPrune {
		pruneUnusedComponents(spec)
	}

	// Reject spec values that cannot be represented in the generated Go source
	// (names, media types, enum values, extension hints containing quotes,
	// backticks, or control characters). Run after filtering/pruning so only
	// values that will actually be emitted are considered.
	if validate {
		if err := validateSpec(spec, allOfMergesUnions()); err != nil {
			return "", err
		}
	}
	if opts.Generate.StdHTTPServer {
		if err := ValidateStdHTTPPaths(spec); err != nil {
			return "", err
		}
	}

	// if we are provided an override for the response type suffix update it
	if opts.OutputOptions.ResponseTypeSuffix != "" {
		responseTypeSuffix = opts.OutputOptions.ResponseTypeSuffix
	}

	if globalState.options.OutputOptions.ClientTypeName == "" {
		globalState.options.OutputOptions.ClientTypeName = defaultClientTypeName
	}

	nameNormalizerFunction := NameNormalizerFunction(opts.OutputOptions.NameNormalizer)
	nameNormalizer = NameNormalizers[nameNormalizerFunction]
	if nameNormalizer == nil {
		return "", fmt.Errorf(`the name-normalizer option %v could not be found among options %q`,
			opts.OutputOptions.NameNormalizer, NameNormalizers.Options())
	}

	if nameNormalizerFunction != NameNormalizerFunctionToCamelCaseWithInitialisms && len(opts.OutputOptions.AdditionalInitialisms) > 0 {
		return "", fmt.Errorf("you have specified `additional-initialisms`, but the `name-normalizer` is not set to `ToCamelCaseWithInitialisms`. Please specify `name-normalizer: ToCamelCaseWithInitialisms` or remove the `additional-initialisms` configuration")
	}

	globalState.initialismsMap = makeInitialismsMap(opts.OutputOptions.AdditionalInitialisms)

	// Compile streaming-content-type patterns (defaults merged with user-supplied).
	// Validate() already caught syntax errors, but surface any regression here too.
	streamingRegexes, err := compileStreamingContentTypes(opts.OutputOptions.StreamingContentTypes)
	if err != nil {
		return "", err
	}
	globalState.streamingContentTypeRegexes = streamingRegexes

	// Compile the content-types short name mapping. Validate() already caught
	// syntax errors, but surface any regression here too.
	contentTypeTags, err := compileContentTypeNameTags(opts.OutputOptions.ContentTypes)
	if err != nil {
		return "", err
	}
	globalState.contentTypeNameTags = contentTypeTags

	// Multi-pass name resolution: gather all schemas, then resolve names globally.
	// Only enabled when resolve-type-name-collisions is set.
	if opts.OutputOptions.ResolveTypeNameCollisions {
		gathered := GatherSchemas(spec, opts)
		globalState.resolvedNames = ResolveNames(gathered)
		// Build a separate operationID -> wrapper name lookup for genResponseTypeName.
		// Keys must use the normalized operationID (via nameNormalizer) because
		// OperationDefinition.OperationId is normalized before templates run.
		globalState.resolvedClientWrapperNames = make(map[string]string)
		for _, gs := range gathered {
			if gs.Context == ContextClientResponseWrapper && gs.OperationID != "" {
				if name, ok := globalState.resolvedNames[gs.Path.String()]; ok {
					normalizedOpID := nameNormalizer(gs.OperationID)
					globalState.resolvedClientWrapperNames[normalizedOpID] = name
				}
			}
		}
	} else {
		globalState.resolvedNames = nil
		globalState.resolvedClientWrapperNames = nil
	}

	// This creates the golang templates text package
	TemplateFunctions["opts"] = func() Configuration { return globalState.options }
	t := template.New("oapi-codegen").Funcs(TemplateFunctions)
	// This parses all of our own template files into the template object
	// above
	err = LoadTemplates(templates, t)
	if err != nil {
		return "", fmt.Errorf("error parsing oapi-codegen templates: %w", err)
	}

	// load user-provided templates. Will Override built-in versions.
	for name, template := range opts.OutputOptions.UserTemplates {
		utpl := t.New(name)

		txt, err := GetUserTemplateText(template)
		if err != nil {
			return "", fmt.Errorf("error loading user-provided template %q: %w", name, err)
		}

		_, err = utpl.Parse(txt)
		if err != nil {
			return "", fmt.Errorf("error parsing user-provided template %q: %w", name, err)
		}
	}

	// Build per-framework clones of the base tree, layering each framework's
	// hook overrides over the shared server-*.tmpl skeletons. Must happen after
	// user templates are parsed (so user overrides propagate into the clones)
	// and before any template is executed (Clone forbids cloning an executed
	// tree).
	serverTemplates, err := buildServerTemplates(templates, t)
	if err != nil {
		return "", fmt.Errorf("error building per-framework server templates: %w", err)
	}

	ops, err := OperationDefinitions(spec)
	if err != nil {
		return "", fmt.Errorf("error creating operation definitions: %w", err)
	}

	// Webhooks (OpenAPI 3.1+) flow through the same OperationDefinition
	// shape as paths but render via webhook-specific templates. The
	// gather walks swagger.Webhooks unconditionally -- the map is only
	// populated by kin-openapi for 3.1+ documents, so 3.0 specs return
	// an empty slice naturally. allOps is used for cross-cutting passes
	// (type defs, import gathering); ops and webhookOps are passed
	// separately to path-vs-webhook template generators.
	webhookOps, err := WebhookOperationDefinitions(spec)
	if err != nil {
		return "", fmt.Errorf("error creating webhook operation definitions: %w", err)
	}

	// Callbacks (OpenAPI 3.0+) are nested under path operations. Like
	// webhooks they render via initiator/receiver templates, but they
	// are NOT version-gated -- callbacks have been part of the spec
	// since 3.0. Gather is no-op for specs without any callbacks.
	callbackOps, err := CallbackOperationDefinitions(spec)
	if err != nil {
		return "", fmt.Errorf("error creating callback operation definitions: %w", err)
	}
	allOps := append(append(append([]OperationDefinition{}, ops...), webhookOps...), callbackOps...)

	xGoTypeImports, err := OperationImports(allOps)
	if err != nil {
		return "", fmt.Errorf("error getting operation imports: %w", err)
	}

	// Type and constant emission is gated by Generate.Models. Both
	// component-derived types (from #/components) and op-derived types
	// (Params/RequestBody/hoisted-ResponseBody) flow through this gate
	// today; that conflation is historical but kept for backwards
	// compatibility (changing it would alter the symbols emitted by
	// `models: true`-alone configs and break downstream code in the wild).
	var typeDefinitions, constantDefinitions string
	var componentTypes []TypeDefinition
	if opts.Generate.Models {
		componentTypes, err = collectComponentTypes(t, spec, opts.OutputOptions.ExcludeSchemas)
		if err != nil {
			return "", fmt.Errorf("error collecting component types: %w", err)
		}
		componentDecls, err := GenerateTypes(t, componentTypes)
		if err != nil {
			return "", fmt.Errorf("error generating code for type definitions: %w", err)
		}

		// An operation works out the types of everything it refers to once
		// more, so a type with a name of its own (x-go-type-name) in a shared
		// response, request body or parameter comes up in the component and
		// in each operation which uses it. It is declared once.
		mergeEquivalentOperationTypes(componentTypes, allOps)

		// Pass allOps (regular paths + webhooks + callbacks) so op-derived
		// types from webhook/callback operations are emitted too.
		opTypes, err := collectOperationTypes(allOps)
		if err != nil {
			return "", fmt.Errorf("error collecting operation types: %w", err)
		}
		if err := checkOperationTypeNames(componentTypes, allOps); err != nil {
			return "", fmt.Errorf("error generating code for type definitions: %w", err)
		}
		opDecls, err := GenerateTypesForOperations(t, allOps)
		if err != nil {
			return "", fmt.Errorf("error generating Go types for operations: %w", err)
		}

		constantDefinitions, err = GenerateConstants(t, spec)
		if err != nil {
			return "", fmt.Errorf("error generating constants: %w", err)
		}

		imprts, err := GetTypeDefinitionsImports(spec, opts.OutputOptions.ExcludeSchemas)
		if err != nil {
			return "", fmt.Errorf("error getting type definition imports: %w", err)
		}
		maps.Copy(xGoTypeImports, imprts)

		// Boilerplate (enum Valid(), union accessors, additionalProperties
		// marshalers) scans the union of all declared types so methods are
		// emitted for inline types living inside operations too.
		allEmitted := slices.Concat(componentTypes, opTypes)
		enumsOut, allOfOut, unionOut, unionAndAdditionalOut, err := renderBoilerplate(t, allEmitted)
		if err != nil {
			return "", err
		}
		// Preserve historical concatenation order:
		// enums, component decls, op decls, allOf, union, union+additional.
		typeDefinitions = strings.Join([]string{enumsOut, componentDecls, opDecls, allOfOut, unionOut, unionAndAdditionalOut}, "")
	}

	var serverURLsDefinitions string
	if opts.Generate.ServerURLs {
		// Server-URL enum-typed variables are routed through the same
		// typedef.tmpl + constants.tmpl pipelines as any other
		// enum-bearing schema, so they get matching `type X string`,
		// `const ( … )` block, and `Valid()` method. We do this here
		// (rather than in collectComponentTypes) so the types are
		// emitted even when `generate.models` is disabled.
		if err := ValidateServerURLs(spec); err != nil {
			return "", err
		}
		serverURLEnumTypes, err := BuildServerURLTypeDefinitions(spec)
		if err != nil {
			return "", fmt.Errorf("error generating Go types for server URL variables: %w", err)
		}
		serverURLEnumTypeDecls, err := GenerateTypes(t, serverURLEnumTypes)
		if err != nil {
			return "", fmt.Errorf("error generating type declarations for server URL variables: %w", err)
		}
		serverURLEnumConstants, err := GenerateEnums(t, serverURLEnumTypes)
		if err != nil {
			return "", fmt.Errorf("error generating enums for server URL variables: %w", err)
		}

		serverURLsBody, err := GenerateServerURLs(t, spec)
		if err != nil {
			return "", fmt.Errorf("error generating Server URLs: %w", err)
		}

		serverURLsDefinitions = serverURLEnumTypeDecls + serverURLEnumConstants + serverURLsBody
	}

	var irisServerOut string
	if opts.Generate.IrisServer {
		irisServerOut, err = GenerateIrisServer(serverTemplates["iris"], ops)
		if err != nil {
			return "", fmt.Errorf("error generating Go handlers for Paths: %w", err)
		}
	}

	var echoServerOut string
	if opts.Generate.EchoServer {
		echoServerOut, err = GenerateEchoServer(serverTemplates["echo"], ops)
		if err != nil {
			return "", fmt.Errorf("error generating Go handlers for Paths: %w", err)
		}
	}

	var echo5ServerOut string
	if opts.Generate.Echo5Server {
		echo5ServerOut, err = GenerateEcho5Server(serverTemplates["echo5"], ops)
		if err != nil {
			return "", fmt.Errorf("error generating Go handlers for Paths: %w", err)
		}
	}

	var chiServerOut string
	if opts.Generate.ChiServer {
		chiServerOut, err = GenerateChiServer(serverTemplates["chi"], ops)
		if err != nil {
			return "", fmt.Errorf("error generating Go handlers for Paths: %w", err)
		}
	}

	var fiberServerOut string
	if opts.Generate.FiberServer {
		fiberServerOut, err = GenerateFiberServer(serverTemplates["fiber"], ops)
		if err != nil {
			return "", fmt.Errorf("error generating Go handlers for Paths: %w", err)
		}
	}

	var fiberV3ServerOut string
	if opts.Generate.FiberV3Server {
		fiberV3ServerOut, err = GenerateFiberV3Server(serverTemplates["fiberv3"], ops)
		if err != nil {
			return "", fmt.Errorf("error generating Go handlers for Paths: %w", err)
		}
	}

	var ginServerOut string
	if opts.Generate.GinServer {
		ginServerOut, err = GenerateGinServer(serverTemplates["gin"], ops)
		if err != nil {
			return "", fmt.Errorf("error generating Go handlers for Paths: %w", err)
		}
	}

	var gorillaServerOut string
	if opts.Generate.GorillaServer {
		gorillaServerOut, err = GenerateGorillaServer(serverTemplates["gorilla"], ops)
		if err != nil {
			return "", fmt.Errorf("error generating Go handlers for Paths: %w", err)
		}
	}

	var stdHTTPServerOut string
	if opts.Generate.StdHTTPServer {
		stdHTTPServerOut, err = GenerateStdHTTPServer(t, ops)
		if err != nil {
			return "", fmt.Errorf("error generating Go handlers for Paths: %w", err)
		}
	}

	var strictServerOut string
	if opts.Generate.Strict {
		if err := checkStrictResponseShortNames(ops); err != nil {
			return "", err
		}
		var responses []ResponseDefinition
		if spec.Components != nil {
			responses, err = GenerateResponseDefinitions("", spec.Components.Responses, "")
			if err != nil {
				return "", fmt.Errorf("error generation response definitions for schema: %w", err)
			}
		}
		strictServerResponses, err := GenerateStrictResponses(t, responses)
		if err != nil {
			return "", fmt.Errorf("error generation response definitions for schema: %w", err)
		}
		if !opts.Generate.Models && len(strictResponseBodyTypes(responses)) > 0 {
			// The models are generated into another file. What they declare
			// there has to be known here, so that it is not declared again.
			componentTypes, err = collectComponentTypes(t, spec, opts.OutputOptions.ExcludeSchemas)
			if err != nil {
				return "", fmt.Errorf("error collecting component types: %w", err)
			}
		}
		strictResponseBodyDecls, err := generateStrictResponseBodyTypes(t, responses, componentTypes, allOps)
		if err != nil {
			return "", fmt.Errorf("error generating the types of shared response bodies: %w", err)
		}
		strictServerResponses = strictResponseBodyDecls + strictServerResponses
		strictServerOut, err = GenerateStrictServer(t, serverTemplates, ops, opts)
		if err != nil {
			return "", fmt.Errorf("error generating Go handlers for Paths: %w", err)
		}
		strictServerOut = strictServerResponses + strictServerOut
	}

	var clientOut string
	if opts.Generate.Client {
		clientOut, err = GenerateClient(t, ops)
		if err != nil {
			return "", fmt.Errorf("error generating client: %w", err)
		}
	}

	var clientWithResponsesOut string
	if opts.Generate.Client {
		if err := checkClientResponseShortNames(ops); err != nil {
			return "", err
		}
		clientWithResponsesOut, err = GenerateClientWithResponses(t, ops)
		if err != nil {
			return "", fmt.Errorf("error generating client with responses: %w", err)
		}
	}

	// Webhook initiator pairs with the path Client. Emitted only when
	// Generate.Client is on AND the spec has webhooks (3.1+).
	var webhookInitiatorOut string
	if opts.Generate.Client && len(webhookOps) > 0 {
		webhookInitiatorOut, err = GenerateWebhookInitiator(t, webhookOps)
		if err != nil {
			return "", fmt.Errorf("error generating webhook initiator: %w", err)
		}
	}

	// Webhook receiver (stdhttp) pairs with the path StdHTTPServer.
	// Emitted only when Generate.StdHTTPServer is on AND the spec has
	// webhooks (3.1+). Uses the unified stdhttp receiver template,
	// parameterized with prefix "Webhook".
	var stdHTTPWebhookReceiverOut string
	if opts.Generate.StdHTTPServer && len(webhookOps) > 0 {
		stdHTTPWebhookReceiverOut, err = GenerateStdHTTPReceiver(t, "Webhook", webhookOps)
		if err != nil {
			return "", fmt.Errorf("error generating stdhttp webhook receiver: %w", err)
		}
	}

	// Webhook receiver (chi) -- chi shares stdhttp's (w, r) handler
	// signature, so the receiver shape is identical; only the template
	// path differs. Emitted only when Generate.ChiServer is on.
	var chiWebhookReceiverOut string
	if opts.Generate.ChiServer && len(webhookOps) > 0 {
		chiWebhookReceiverOut, err = GenerateChiReceiver(t, "Webhook", webhookOps)
		if err != nil {
			return "", fmt.Errorf("error generating chi webhook receiver: %w", err)
		}
	}

	// Webhook receiver (gorilla/mux) -- same (w, r) signature as
	// stdhttp/chi.
	var gorillaWebhookReceiverOut string
	if opts.Generate.GorillaServer && len(webhookOps) > 0 {
		gorillaWebhookReceiverOut, err = GenerateGorillaReceiver(t, "Webhook", webhookOps)
		if err != nil {
			return "", fmt.Errorf("error generating gorilla webhook receiver: %w", err)
		}
	}

	// Webhook receiver (echo v4) -- (ctx echo.Context) error signature.
	var echoWebhookReceiverOut string
	if opts.Generate.EchoServer && len(webhookOps) > 0 {
		echoWebhookReceiverOut, err = GenerateEchoReceiver(t, "Webhook", webhookOps)
		if err != nil {
			return "", fmt.Errorf("error generating echo webhook receiver: %w", err)
		}
	}

	// Webhook receiver (echo v5) -- (ctx *echo.Context) error signature.
	var echo5WebhookReceiverOut string
	if opts.Generate.Echo5Server && len(webhookOps) > 0 {
		echo5WebhookReceiverOut, err = GenerateEcho5Receiver(t, "Webhook", webhookOps)
		if err != nil {
			return "", fmt.Errorf("error generating echo5 webhook receiver: %w", err)
		}
	}

	// Webhook receiver (gin) -- (c *gin.Context) signature.
	var ginWebhookReceiverOut string
	if opts.Generate.GinServer && len(webhookOps) > 0 {
		ginWebhookReceiverOut, err = GenerateGinReceiver(t, "Webhook", webhookOps)
		if err != nil {
			return "", fmt.Errorf("error generating gin webhook receiver: %w", err)
		}
	}

	// Webhook receiver (fiber v2) -- (c *fiber.Ctx) error signature.
	var fiberWebhookReceiverOut string
	if opts.Generate.FiberServer && len(webhookOps) > 0 {
		fiberWebhookReceiverOut, err = GenerateFiberReceiver(t, "Webhook", webhookOps)
		if err != nil {
			return "", fmt.Errorf("error generating fiber webhook receiver: %w", err)
		}
	}

	// Webhook receiver (fiber v3) -- (c fiber.Ctx) error signature.
	var fiberV3WebhookReceiverOut string
	if opts.Generate.FiberV3Server && len(webhookOps) > 0 {
		fiberV3WebhookReceiverOut, err = GenerateFiberV3Receiver(t, "Webhook", webhookOps)
		if err != nil {
			return "", fmt.Errorf("error generating fiber v3 webhook receiver: %w", err)
		}
	}

	// Webhook receiver (iris) -- (ctx iris.Context) signature.
	var irisWebhookReceiverOut string
	if opts.Generate.IrisServer && len(webhookOps) > 0 {
		irisWebhookReceiverOut, err = GenerateIrisReceiver(t, "Webhook", webhookOps)
		if err != nil {
			return "", fmt.Errorf("error generating iris webhook receiver: %w", err)
		}
	}

	// Callback initiator pairs with the path Client. Emitted whenever
	// Generate.Client is on and the spec declares any callbacks --
	// callbacks predate 3.1 so this is not version-gated.
	var callbackInitiatorOut string
	if opts.Generate.Client && len(callbackOps) > 0 {
		callbackInitiatorOut, err = GenerateCallbackInitiator(t, callbackOps)
		if err != nil {
			return "", fmt.Errorf("error generating callback initiator: %w", err)
		}
	}

	// Callback receiver (stdhttp) pairs with the path StdHTTPServer.
	// Same reasoning as the initiator: not version-gated. Uses the
	// unified stdhttp receiver template with prefix "Callback".
	var stdHTTPCallbackReceiverOut string
	if opts.Generate.StdHTTPServer && len(callbackOps) > 0 {
		stdHTTPCallbackReceiverOut, err = GenerateStdHTTPReceiver(t, "Callback", callbackOps)
		if err != nil {
			return "", fmt.Errorf("error generating stdhttp callback receiver: %w", err)
		}
	}

	// Callback receiver (chi).
	var chiCallbackReceiverOut string
	if opts.Generate.ChiServer && len(callbackOps) > 0 {
		chiCallbackReceiverOut, err = GenerateChiReceiver(t, "Callback", callbackOps)
		if err != nil {
			return "", fmt.Errorf("error generating chi callback receiver: %w", err)
		}
	}

	// Callback receiver (gorilla/mux).
	var gorillaCallbackReceiverOut string
	if opts.Generate.GorillaServer && len(callbackOps) > 0 {
		gorillaCallbackReceiverOut, err = GenerateGorillaReceiver(t, "Callback", callbackOps)
		if err != nil {
			return "", fmt.Errorf("error generating gorilla callback receiver: %w", err)
		}
	}

	// Callback receiver (echo v4).
	var echoCallbackReceiverOut string
	if opts.Generate.EchoServer && len(callbackOps) > 0 {
		echoCallbackReceiverOut, err = GenerateEchoReceiver(t, "Callback", callbackOps)
		if err != nil {
			return "", fmt.Errorf("error generating echo callback receiver: %w", err)
		}
	}

	// Callback receiver (echo v5).
	var echo5CallbackReceiverOut string
	if opts.Generate.Echo5Server && len(callbackOps) > 0 {
		echo5CallbackReceiverOut, err = GenerateEcho5Receiver(t, "Callback", callbackOps)
		if err != nil {
			return "", fmt.Errorf("error generating echo5 callback receiver: %w", err)
		}
	}

	// Callback receiver (gin).
	var ginCallbackReceiverOut string
	if opts.Generate.GinServer && len(callbackOps) > 0 {
		ginCallbackReceiverOut, err = GenerateGinReceiver(t, "Callback", callbackOps)
		if err != nil {
			return "", fmt.Errorf("error generating gin callback receiver: %w", err)
		}
	}

	// Callback receiver (fiber v2).
	var fiberCallbackReceiverOut string
	if opts.Generate.FiberServer && len(callbackOps) > 0 {
		fiberCallbackReceiverOut, err = GenerateFiberReceiver(t, "Callback", callbackOps)
		if err != nil {
			return "", fmt.Errorf("error generating fiber callback receiver: %w", err)
		}
	}

	// Callback receiver (fiber v3).
	var fiberV3CallbackReceiverOut string
	if opts.Generate.FiberV3Server && len(callbackOps) > 0 {
		fiberV3CallbackReceiverOut, err = GenerateFiberV3Receiver(t, "Callback", callbackOps)
		if err != nil {
			return "", fmt.Errorf("error generating fiber v3 callback receiver: %w", err)
		}
	}

	// Callback receiver (iris).
	var irisCallbackReceiverOut string
	if opts.Generate.IrisServer && len(callbackOps) > 0 {
		irisCallbackReceiverOut, err = GenerateIrisReceiver(t, "Callback", callbackOps)
		if err != nil {
			return "", fmt.Errorf("error generating iris callback receiver: %w", err)
		}
	}

	var inlinedSpec string
	if opts.Generate.EmbeddedSpec {
		inlinedSpec, err = GenerateInlinedSpec(t, globalState.importMapping, spec)
		if err != nil {
			return "", fmt.Errorf("error generating Go handlers for Paths: %w", err)
		}
	}

	var buf bytes.Buffer
	w := bufio.NewWriter(&buf)

	externalImports := append(globalState.importMapping.GoImports(), importMap(xGoTypeImports).GoImports()...)
	importsOut, err := GenerateImports(
		t,
		externalImports,
		opts.PackageName,
		opts.NoVCSVersionOverride,
	)
	if err != nil {
		return "", fmt.Errorf("error generating imports: %w", err)
	}

	_, err = w.WriteString(importsOut)
	if err != nil {
		return "", fmt.Errorf("error writing imports: %w", err)
	}

	_, err = w.WriteString(constantDefinitions)
	if err != nil {
		return "", fmt.Errorf("error writing constants: %w", err)
	}

	_, err = w.WriteString(serverURLsDefinitions)
	if err != nil {
		return "", fmt.Errorf("error writing Server URLs: %w", err)
	}

	_, err = w.WriteString(typeDefinitions)
	if err != nil {
		return "", fmt.Errorf("error writing type definitions: %w", err)
	}

	if opts.Generate.Client {
		_, err = w.WriteString(clientOut)
		if err != nil {
			return "", fmt.Errorf("error writing client: %w", err)
		}
		_, err = w.WriteString(clientWithResponsesOut)
		if err != nil {
			return "", fmt.Errorf("error writing client: %w", err)
		}
		if webhookInitiatorOut != "" {
			_, err = w.WriteString(webhookInitiatorOut)
			if err != nil {
				return "", fmt.Errorf("error writing webhook initiator: %w", err)
			}
		}
		if callbackInitiatorOut != "" {
			_, err = w.WriteString(callbackInitiatorOut)
			if err != nil {
				return "", fmt.Errorf("error writing callback initiator: %w", err)
			}
		}
	}

	if opts.Generate.IrisServer {
		_, err = w.WriteString(irisServerOut)
		if err != nil {
			return "", fmt.Errorf("error writing server path handlers: %w", err)
		}
		if irisWebhookReceiverOut != "" {
			_, err = w.WriteString(irisWebhookReceiverOut)
			if err != nil {
				return "", fmt.Errorf("error writing iris webhook receiver: %w", err)
			}
		}
		if irisCallbackReceiverOut != "" {
			_, err = w.WriteString(irisCallbackReceiverOut)
			if err != nil {
				return "", fmt.Errorf("error writing iris callback receiver: %w", err)
			}
		}
	}

	if opts.Generate.EchoServer {
		_, err = w.WriteString(echoServerOut)
		if err != nil {
			return "", fmt.Errorf("error writing server path handlers: %w", err)
		}
		if echoWebhookReceiverOut != "" {
			_, err = w.WriteString(echoWebhookReceiverOut)
			if err != nil {
				return "", fmt.Errorf("error writing echo webhook receiver: %w", err)
			}
		}
		if echoCallbackReceiverOut != "" {
			_, err = w.WriteString(echoCallbackReceiverOut)
			if err != nil {
				return "", fmt.Errorf("error writing echo callback receiver: %w", err)
			}
		}
	}

	if opts.Generate.Echo5Server {
		_, err = w.WriteString(echo5ServerOut)
		if err != nil {
			return "", fmt.Errorf("error writing server path handlers: %w", err)
		}
		if echo5WebhookReceiverOut != "" {
			_, err = w.WriteString(echo5WebhookReceiverOut)
			if err != nil {
				return "", fmt.Errorf("error writing echo5 webhook receiver: %w", err)
			}
		}
		if echo5CallbackReceiverOut != "" {
			_, err = w.WriteString(echo5CallbackReceiverOut)
			if err != nil {
				return "", fmt.Errorf("error writing echo5 callback receiver: %w", err)
			}
		}
	}

	if opts.Generate.ChiServer {
		_, err = w.WriteString(chiServerOut)
		if err != nil {
			return "", fmt.Errorf("error writing server path handlers: %w", err)
		}
		if chiWebhookReceiverOut != "" {
			_, err = w.WriteString(chiWebhookReceiverOut)
			if err != nil {
				return "", fmt.Errorf("error writing chi webhook receiver: %w", err)
			}
		}
		if chiCallbackReceiverOut != "" {
			_, err = w.WriteString(chiCallbackReceiverOut)
			if err != nil {
				return "", fmt.Errorf("error writing chi callback receiver: %w", err)
			}
		}
	}

	if opts.Generate.FiberServer {
		_, err = w.WriteString(fiberServerOut)
		if err != nil {
			return "", fmt.Errorf("error writing server path handlers: %w", err)
		}
		if fiberWebhookReceiverOut != "" {
			_, err = w.WriteString(fiberWebhookReceiverOut)
			if err != nil {
				return "", fmt.Errorf("error writing fiber webhook receiver: %w", err)
			}
		}
		if fiberCallbackReceiverOut != "" {
			_, err = w.WriteString(fiberCallbackReceiverOut)
			if err != nil {
				return "", fmt.Errorf("error writing fiber callback receiver: %w", err)
			}
		}
	}

	if opts.Generate.FiberV3Server {
		_, err = w.WriteString(fiberV3ServerOut)
		if err != nil {
			return "", fmt.Errorf("error writing server path handlers: %w", err)
		}
		if fiberV3WebhookReceiverOut != "" {
			_, err = w.WriteString(fiberV3WebhookReceiverOut)
			if err != nil {
				return "", fmt.Errorf("error writing fiber v3 webhook receiver: %w", err)
			}
		}
		if fiberV3CallbackReceiverOut != "" {
			_, err = w.WriteString(fiberV3CallbackReceiverOut)
			if err != nil {
				return "", fmt.Errorf("error writing fiber v3 callback receiver: %w", err)
			}
		}
	}

	if opts.Generate.GinServer {
		_, err = w.WriteString(ginServerOut)
		if err != nil {
			return "", fmt.Errorf("error writing server path handlers: %w", err)
		}
		if ginWebhookReceiverOut != "" {
			_, err = w.WriteString(ginWebhookReceiverOut)
			if err != nil {
				return "", fmt.Errorf("error writing gin webhook receiver: %w", err)
			}
		}
		if ginCallbackReceiverOut != "" {
			_, err = w.WriteString(ginCallbackReceiverOut)
			if err != nil {
				return "", fmt.Errorf("error writing gin callback receiver: %w", err)
			}
		}
	}

	if opts.Generate.GorillaServer {
		_, err = w.WriteString(gorillaServerOut)
		if err != nil {
			return "", fmt.Errorf("error writing server path handlers: %w", err)
		}
		if gorillaWebhookReceiverOut != "" {
			_, err = w.WriteString(gorillaWebhookReceiverOut)
			if err != nil {
				return "", fmt.Errorf("error writing gorilla webhook receiver: %w", err)
			}
		}
		if gorillaCallbackReceiverOut != "" {
			_, err = w.WriteString(gorillaCallbackReceiverOut)
			if err != nil {
				return "", fmt.Errorf("error writing gorilla callback receiver: %w", err)
			}
		}
	}

	if opts.Generate.StdHTTPServer {
		_, err = w.WriteString(stdHTTPServerOut)
		if err != nil {
			return "", fmt.Errorf("error writing server path handlers: %w", err)
		}
		if stdHTTPWebhookReceiverOut != "" {
			_, err = w.WriteString(stdHTTPWebhookReceiverOut)
			if err != nil {
				return "", fmt.Errorf("error writing stdhttp webhook receiver: %w", err)
			}
		}
		if stdHTTPCallbackReceiverOut != "" {
			_, err = w.WriteString(stdHTTPCallbackReceiverOut)
			if err != nil {
				return "", fmt.Errorf("error writing stdhttp callback receiver: %w", err)
			}
		}
	}

	if opts.Generate.Strict {
		_, err = w.WriteString(strictServerOut)
		if err != nil {
			return "", fmt.Errorf("error writing server path handlers: %w", err)
		}
	}

	if opts.Generate.EmbeddedSpec {
		_, err = w.WriteString(inlinedSpec)
		if err != nil {
			return "", fmt.Errorf("error writing inlined spec: %w", err)
		}
	}

	err = w.Flush()
	if err != nil {
		return "", fmt.Errorf("error flushing output buffer: %w", err)
	}

	// remove any byte-order-marks which break Go-Code
	goCode := SanitizeCode(buf.String())

	// The generation code produces unindented horrors. Use the Go Imports
	// to make it all pretty.
	if opts.OutputOptions.SkipFmt {
		return goCode, nil
	}

	outBytes, err := imports.Process(opts.PackageName+".go", []byte(goCode), nil)
	if err != nil {
		errLine := -1
		var scanErr scanner.ErrorList
		if errors.As(err, &scanErr) && scanErr.Len() > 0 {
			errLine = scanErr[0].Pos.Line
		}
		if errLine > 0 {
			return goCode, fmt.Errorf("error formatting Go code at line %d: %w", errLine, err)
		}
		return goCode, fmt.Errorf("error formatting Go code: %w", err)
	}
	return string(outBytes), nil
}

// collectComponentTypes returns the TypeDefinitions collected from
// components/{schemas,parameters,responses,requestBodies,securitySchemes}.
// These are the "outer" types gated by Generate.Models.
func collectComponentTypes(t *template.Template, swagger *openapi3.T, excludeSchemas []string) ([]TypeDefinition, error) {
	if swagger.Components == nil {
		return nil, nil
	}
	schemaTypes, err := GenerateTypesForSchemas(t, swagger.Components.Schemas, excludeSchemas)
	if err != nil {
		return nil, fmt.Errorf("error generating Go types for component schemas: %w", err)
	}
	paramTypes, err := GenerateTypesForParameters(t, swagger.Components.Parameters)
	if err != nil {
		return nil, fmt.Errorf("error generating Go types for component parameters: %w", err)
	}
	responseTypes, err := GenerateTypesForResponses(t, swagger.Components.Responses)
	if err != nil {
		return nil, fmt.Errorf("error generating Go types for component responses: %w", err)
	}
	bodyTypes, err := GenerateTypesForRequestBodies(t, swagger.Components.RequestBodies)
	if err != nil {
		return nil, fmt.Errorf("error generating Go types for component request bodies: %w", err)
	}
	var securitySchemeTypes []TypeDefinition
	if globalState.options.Compatibility.EnableAuthScopesOnContext {
		securitySchemeTypes, err = GenerateTypesForSecuritySchemes(t, swagger.Components.SecuritySchemes)
		if err != nil {
			return nil, fmt.Errorf("error generating Go types for component security schemes: %w", err)
		}
	}
	allTypes := append(schemaTypes, paramTypes...)
	allTypes = append(allTypes, responseTypes...)
	allTypes = append(allTypes, bodyTypes...)
	allTypes = append(allTypes, securitySchemeTypes...)
	return allTypes, nil
}

// collectOperationTypes returns the operation-derived TypeDefinitions that
// flow into the boilerplate scan: op.TypeDefinitions (Params, hoisted
// AdditionalTypes from params/bodies/response schemas) plus the per-
// response AdditionalTypeDefinitions from client response wrappers.
// These are the "outer" types gated by AnyOperationGenerator.
//
// Note: these are NOT the same set of types that param-types.tmpl /
// request-bodies.tmpl declare — those templates iterate ops directly.
// The slice returned here is what the *boilerplate* (enums, union and
// additionalProperties marshalers) must scan so methods don't go missing
// for inline types living inside operations.
func collectOperationTypes(ops []OperationDefinition) ([]TypeDefinition, error) {
	var out []TypeDefinition
	for _, op := range ops {
		out = append(out, op.TypeDefinitions...)
		respDefs, err := op.GetResponseTypeDefinitions()
		if err != nil {
			return nil, fmt.Errorf("error collecting response type definitions for %s: %w", op.OperationId, err)
		}
		for _, rd := range respDefs {
			out = append(out, rd.AdditionalTypeDefinitions...)
		}
	}
	return out, nil
}

// mergeEquivalentOperationTypes removes from each operation the types which a
// component, or an operation before it, declares under the same name from an
// equivalent schema. This is the rule GenerateTypes has for component types.
//
// The names an operation makes up for its types hold its operationId, so only
// a name the spec fixes with x-go-type-name is found twice. A name which two
// different schemas claim is left in place: checkOperationTypeNames reports it
// against a component, and the Go compiler against another operation.
func mergeEquivalentOperationTypes(componentTypes []TypeDefinition, ops []OperationDefinition) {
	declared := make(map[string]TypeDefinition, len(componentTypes))
	for _, td := range componentTypes {
		if _, found := declared[td.TypeName]; !found {
			declared[td.TypeName] = td
		}
	}
	for i := range ops {
		// A new slice: the operation shares this one with the copy of it that
		// the servers and the client are generated from.
		kept := make([]TypeDefinition, 0, len(ops[i].TypeDefinitions))
		for _, td := range ops[i].TypeDefinitions {
			prev, found := declared[td.TypeName]
			if found && TypeDefinitionsEquivalent(prev, td) {
				continue
			}
			if !found {
				declared[td.TypeName] = td
			}
			kept = append(kept, td)
		}
		ops[i].TypeDefinitions = kept
	}
}

// strictResponseBodyTypes returns the types nested in the bodies of the strict
// server's components/responses envelopes that are form or text.
//
// Such an envelope is typed by its schema, as a JSON one is, and the types
// nested in the schema are named after the component:
// <Component><Tag>ResponseBody<Property>. For JSON the model pass declares the
// component's types and the envelope uses those. For form and text nothing
// does, since no client decodes them, and the copies that each operation
// declares are named after the operation.
func strictResponseBodyTypes(responses []ResponseDefinition) []TypeDefinition {
	var types []TypeDefinition
	for _, response := range responses {
		for _, content := range response.Contents {
			if content.IsJSON() || !content.usesSchemaReceiver() {
				continue
			}
			types = append(types, content.Schema.AdditionalTypes...)
		}
		for _, header := range response.Headers {
			if header.IsJson() {
				types = append(types, header.Schema.AdditionalTypes...)
			}
		}
	}
	return types
}

// generateStrictResponseBodyTypes declares the types strictResponseBodyTypes
// returns, with their enum constants and methods, for the strict server to
// emit beside the envelopes.
//
// A type with a name of its own (x-go-type-name) is left to the model pass,
// which declares it for a component or for the operations that use the
// response. Enum constants always take the name of their type as a prefix:
// each operation that uses the response has a copy of the enum, and the names
// of its constants must stay as they are.
func generateStrictResponseBodyTypes(t *template.Template, responses []ResponseDefinition, componentTypes []TypeDefinition, ops []OperationDefinition) (string, error) {
	declared := make(map[string]TypeDefinition, len(componentTypes))
	for _, td := range componentTypes {
		declared[td.TypeName] = td
	}
	for _, op := range ops {
		for _, td := range op.TypeDefinitions {
			declared[td.TypeName] = td
		}
	}

	var types []TypeDefinition
	for _, td := range strictResponseBodyTypes(responses) {
		if prev, found := declared[td.TypeName]; found {
			if TypeDefinitionsEquivalent(prev, td) {
				continue
			}
			return "", fmt.Errorf("duplicate typename '%s' detected: a response in components/responses declares it, and so does a model; "+
				"please use x-go-type-name to rename one of them", td.TypeName)
		}
		td.ForceEnumPrefix = true
		types = append(types, td)
	}
	if len(types) == 0 {
		return "", nil
	}

	decls, err := GenerateTypes(t, types)
	if err != nil {
		return "", err
	}
	enums, allOf, unions, unionsAndAdditional, err := renderBoilerplate(t, types)
	if err != nil {
		return "", err
	}
	return enums + decls + allOf + unions + unionsAndAdditional, nil
}

// checkOperationTypeNames reports a type declared for an operation (its
// parameters, bodies and the types hoisted out of them) under the same name as
// a component type. Both are declared at package level, so the generated code
// would not compile.
func checkOperationTypeNames(componentTypes []TypeDefinition, ops []OperationDefinition) error {
	names := make(map[string]bool, len(componentTypes))
	for _, td := range componentTypes {
		names[td.TypeName] = true
	}
	for _, op := range ops {
		for _, td := range op.TypeDefinitions {
			if names[td.TypeName] {
				return fmt.Errorf("duplicate typename '%s' detected: operation %s declares it, and so does a component; "+
					"please use x-go-name to rename one of them", td.TypeName, op.OperationId)
			}
		}
	}
	return nil
}

// renderBoilerplate runs the enum, additionalProperties, union, and
// union+additionalProperties passes over the union of all emitted types.
// These passes are "inner" — they emit methods/constants subordinate to
// whichever outer types were declared.
func renderBoilerplate(t *template.Template, allEmitted []TypeDefinition) (enumsOut, allOfOut, unionOut, unionAndAdditionalOut string, err error) {
	enumsOut, err = GenerateEnums(t, allEmitted)
	if err != nil {
		return "", "", "", "", fmt.Errorf("error generating code for type enums: %w", err)
	}
	allOfOut, err = GenerateAdditionalPropertyBoilerplate(t, allEmitted)
	if err != nil {
		return "", "", "", "", fmt.Errorf("error generating allOf boilerplate: %w", err)
	}
	unionOut, err = GenerateUnionBoilerplate(t, allEmitted)
	if err != nil {
		return "", "", "", "", fmt.Errorf("error generating union boilerplate: %w", err)
	}
	unionAndAdditionalOut, err = GenerateUnionAndAdditionalProopertiesBoilerplate(t, allEmitted)
	if err != nil {
		return "", "", "", "", fmt.Errorf("error generating boilerplate for union types with additionalProperties: %w", err)
	}
	return enumsOut, allOfOut, unionOut, unionAndAdditionalOut, nil
}

// GenerateConstants generates operation ids, context keys, paths, etc. to be exported as constants
//
// Scopes constants are derived from components/securitySchemes rather than
// from the operations' security requirements (which are filtered to defined
// schemes anyway), so that a spec holding shared definitions with no paths
// still exports the constants other packages alias via import-mapping.
func GenerateConstants(t *template.Template, swagger *openapi3.T) (string, error) {
	var constants Constants

	if swagger.Components != nil {
		for _, schemeName := range SortedSecuritySchemeKeys(swagger.Components.SecuritySchemes) {
			provider := SecuritySchemeProvider{Name: SanitizeGoIdentity(schemeName)}
			alias := importedSecuritySchemeScopes(swagger.Components.SecuritySchemes[schemeName].Ref)
			if alias == securitySchemeScopesConstant(provider.Name) {
				// The scheme $refs a spec that import-mapping assigns to the
				// current package under the same name: the sibling config
				// generating that spec into this package already declares
				// the constant, so re-declaring it here would collide.
				continue
			}
			provider.ImportedScopes = alias
			constants.SecuritySchemeProviders = append(constants.SecuritySchemeProviders, provider)
		}
	}

	return GenerateTemplates([]string{"constants.tmpl"}, t, constants)
}

// securitySchemeScopesConstant returns the name of the generated scopes
// context-key constant for a security scheme name. It must mirror the name
// construction in constants.tmpl (`sanitizeGoIdentity | ucFirst` + "Scopes").
func securitySchemeScopesConstant(schemeName string) string {
	return UppercaseFirstCharacter(SanitizeGoIdentity(schemeName)) + "Scopes"
}

// importedSecuritySchemeScopes resolves a security scheme's $ref through
// import-mapping to the scopes constant declared by the package generated
// from the ref'd document. It returns "" when the scheme must be declared
// locally: it is defined inline, the ref is internal, or the ref'd document
// has no import-mapping entry (each package then keeps its own declaration,
// matching the behavior from before typed context keys existed). For a
// document mapped to the current package ("-") the returned constant is
// unqualified — the sibling config generating that document declares it.
func importedSecuritySchemeScopes(ref string) string {
	if ref == "" || strings.HasPrefix(ref, "#") {
		return ""
	}
	pathParts := strings.Split(ref, "#")
	if len(pathParts) != 2 {
		return ""
	}
	goPkg, ok := globalState.importMapping[pathParts[0]]
	if !ok {
		return ""
	}
	componentParts := strings.Split(pathParts[1], "/")
	constName := securitySchemeScopesConstant(componentParts[len(componentParts)-1])
	if goPkg.Path == importMappingCurrentPackage {
		return constName
	}
	return fmt.Sprintf("%s.%s", goPkg.Name, constName)
}

// GenerateTypesForSchemas generates type definitions for any custom types defined in the
// components/schemas section of the Swagger spec.
func GenerateTypesForSchemas(t *template.Template, schemas map[string]*openapi3.SchemaRef, excludeSchemas []string) ([]TypeDefinition, error) {
	excludeSchemasMap := make(map[string]bool)
	for _, schema := range excludeSchemas {
		excludeSchemasMap[schema] = true
	}
	types := make([]TypeDefinition, 0)
	// We're going to define Go types for every object under components/schemas
	for _, schemaName := range SortedSchemaKeys(schemas) {
		if _, ok := excludeSchemasMap[schemaName]; ok {
			continue
		}
		schemaRef := schemas[schemaName]

		goSchema, err := generateGoSchema(newRootGenContext([]string{schemaName}), schemaRef, []string{schemaName})
		if err != nil {
			return nil, fmt.Errorf("error converting Schema %s to Go type: %w", schemaName, err)
		}

		goTypeName, err := renameSchema(schemaName, schemaRef)
		if err != nil {
			return nil, fmt.Errorf("error making name for components/schemas/%s: %w", schemaName, err)
		}

		if resolved := resolvedNameForComponent("schemas", schemaName); resolved != "" {
			goTypeName = resolved
		}

		types = append(types, TypeDefinition{
			JsonName: schemaName,
			TypeName: goTypeName,
			Schema:   goSchema,
		})

		types = append(types, goSchema.AdditionalTypes...)
	}
	return types, nil
}

// GenerateTypesForParameters generates type definitions for any custom types defined in the
// components/parameters section of the Swagger spec.
func GenerateTypesForParameters(t *template.Template, params map[string]*openapi3.ParameterRef) ([]TypeDefinition, error) {
	var types []TypeDefinition
	for _, paramName := range SortedMapKeys(params) {
		paramOrRef := params[paramName]

		goType, err := paramToGoType(paramOrRef.Value, nil)
		if err != nil {
			return nil, fmt.Errorf("error generating Go type for schema in parameter %s: %w", paramName, err)
		}

		goTypeName, err := componentParameterTypeName(paramName, paramOrRef)
		if err != nil {
			return nil, err
		}

		// A oneOf/anyOf parameter's members were named from an empty path
		// (N0, N1, ...) and never declared, so the code did not compile.
		// Name them after the parameter's type, <Name>0, and declare them.
		if len(goType.UnionElements) > 0 && paramOrRef.Ref == "" {
			goType, err = paramToGoType(paramOrRef.Value, []string{goTypeName})
			if err != nil {
				return nil, fmt.Errorf("error generating Go type for schema in parameter %s: %w", paramName, err)
			}
			types = append(types, goType.AdditionalTypes...)
		}

		types = append(types, TypeDefinition{
			JsonName: paramName,
			Schema:   goType,
			TypeName: goTypeName,
		})
	}
	return types, nil
}

// componentParameterTypeName returns the Go type name that
// GenerateTypesForParameters declares for components/parameters/<paramName>.
// It honours x-go-name on the parameter and resolved-name collision handling.
//
// An entry that is a `$ref` to another entry of components/parameters has no
// type of its own. It is the entry it points to, however many `$ref`s away
// that is, so it is declared under that entry's name, where the two
// declarations are the same and one is dropped. describeParameters uses the
// same name for an operation's parameter, which would otherwise be typed by
// the name in its `$ref`, a type that nothing declares (issue #2772).
func componentParameterTypeName(paramName string, paramOrRef *openapi3.ParameterRef) (string, error) {
	paramName, paramOrRef = componentParameterAliasTarget(paramName, paramOrRef)

	goTypeName, err := renameParameter(paramName, paramOrRef)
	if err != nil {
		return "", fmt.Errorf("error making name for components/parameters/%s: %w", paramName, err)
	}

	if resolved := resolvedNameForComponent("parameters", paramName); resolved != "" {
		goTypeName = resolved
	}

	if paramOrRef.Ref != "" {
		// The entry points outside this spec's components/parameters, such
		// as into another file. Name it after what it points to.
		refType, err := RefPathToGoType(paramOrRef.Ref)
		if err != nil {
			return "", fmt.Errorf("error generating Go type for (%s) in parameter %s: %w", paramOrRef.Ref, paramName, err)
		}
		goTypeName = SchemaNameToTypeName(refType)
	}

	return goTypeName, nil
}

// componentParameterAliasTarget follows a components/parameters entry that is
// a `$ref` to another entry of the spec being generated, through as many such
// entries as it takes, and returns the name and the entry it ends at. An entry
// that is no such `$ref` is returned as it is.
func componentParameterAliasTarget(paramName string, paramOrRef *openapi3.ParameterRef) (string, *openapi3.ParameterRef) {
	if globalState.spec == nil || globalState.spec.Components == nil {
		return paramName, paramOrRef
	}
	params := globalState.spec.Components.Parameters

	// The loader rejects a `$ref` that leads back to itself; the bound only
	// keeps a spec built in code from looping here.
	for range len(params) {
		targetName, ok := strings.CutPrefix(paramOrRef.Ref, componentParametersRefPrefix)
		if !ok {
			break
		}
		target, ok := params[targetName]
		if !ok || target == nil || target.Value == nil {
			break
		}
		paramName, paramOrRef = targetName, target
	}
	return paramName, paramOrRef
}

// componentParametersRefPrefix is what a `$ref` to an entry of this spec's
// components/parameters starts with.
const componentParametersRefPrefix = "#/components/parameters/"

// componentParameterRefTypeName resolves a parameter `$ref` that points at a
// components/parameters entry of the spec being generated to the Go type name
// GenerateTypesForParameters declares for that entry. It returns "" when the
// ref points somewhere else, in which case the caller must not assume a local
// type of that name exists.
//
// A `$ref` is relative to the document it is written in. One in a path item
// that was itself pulled in from another file reads the same as one in this
// spec, but points into that file's components. Comparing the parameter the
// ref resolved to with the one this spec's entry resolved to tells the two
// apart.
func componentParameterRefTypeName(paramOrRef *openapi3.ParameterRef) (string, error) {
	paramName, ok := strings.CutPrefix(paramOrRef.Ref, componentParametersRefPrefix)
	if !ok {
		return "", nil
	}
	if globalState.spec == nil || globalState.spec.Components == nil {
		return "", nil
	}
	componentRef, ok := globalState.spec.Components.Parameters[paramName]
	if !ok || componentRef == nil || componentRef.Value == nil || componentRef.Value != paramOrRef.Value {
		return "", nil
	}
	return componentParameterTypeName(paramName, componentRef)
}

// componentResponseTypeName returns the Go type name that GenerateTypesForResponses
// declares for the JSON content of components/responses/<responseName> under
// mediaType. It honours x-go-name on the response, resolved-name collision
// handling, and the per-media-type suffix used when a response declares more
// than one JSON media type.
//
// GenerateResponseDefinitions uses the same name when it renders the strict
// server's <Name>JSONResponse envelope for a component response, so that an
// inline response-root schema which needs hoisting (a oneOf/anyOf union, an
// object with additionalProperties, or any object under
// generate-types-for-anonymous-schemas) references the model type declared
// here instead of a synthetic <Name>JSONResponseBody type that nothing
// declares (issue #2539).
func componentResponseTypeName(responseName string, responseOrRef *openapi3.ResponseRef, mediaType string) (string, error) {
	goTypeName, err := renameResponse(responseName, responseOrRef)
	if err != nil {
		return "", fmt.Errorf("error making name for components/responses/%s: %w", responseName, err)
	}

	if resolved := resolvedNameForComponent("responses", responseName, mediaType); resolved != "" {
		goTypeName = resolved
	}

	if responseOrRef.Ref != "" {
		// Generate a reference type for referenced parameters
		refType, err := RefPathToGoType(responseOrRef.Ref)
		if err != nil {
			return "", fmt.Errorf("error generating Go type for (%s) in parameter %s: %w", responseOrRef.Ref, responseName, err)
		}
		goTypeName = SchemaNameToTypeName(refType)
	}

	if suffix := responseMediaTypeSuffix(responseOrRef.Value.Content, mediaType); suffix != "" {
		goTypeName += suffix
	}

	return goTypeName, nil
}

// componentResponseRefTypeName resolves a `$ref` that points at a
// components/responses entry of the spec being generated to the Go type name
// GenerateTypesForResponses declares for that entry's content under mediaType.
// It returns "" when the ref points somewhere else (another document, or a
// component this spec doesn't declare), in which case the caller must not
// assume a local type of that name exists.
func componentResponseRefTypeName(ref string, mediaType string) (string, error) {
	const prefix = "#/components/responses/"
	if !strings.HasPrefix(ref, prefix) {
		return "", nil
	}
	if globalState.spec == nil || globalState.spec.Components == nil {
		return "", nil
	}
	responseName := strings.TrimPrefix(ref, prefix)
	componentRef, ok := globalState.spec.Components.Responses[responseName]
	if !ok || componentRef == nil || componentRef.Value == nil {
		return "", nil
	}
	return componentResponseTypeName(responseName, componentRef, mediaType)
}

// componentResponseSchemaPath returns the schema path that names the types
// nested in a components/responses entry's JSON content under mediaType.
//
// When a response has multiple JSON content types, include the content type in
// the schema path so that inline types (e.g., oneOf union members) get unique
// names per content type. See the matching logic in GetResponseTypeDefinitions.
//
// We only add the content type segment when collision resolution is enabled
// (resolve-type-name-collisions) and jsonCount > 1, to avoid changing type
// names for existing users. Ideally the media type would always be part of the
// path for consistency.
// TODO: revisit this at the next major version change — always include the
// media type in the schema path.
func componentResponseSchemaPath(responseName string, content openapi3.Content, mediaType string) []string {
	schemaPath := []string{responseName}
	if suffix := responseMediaTypeSuffix(content, mediaType); suffix != "" && globalState.options.OutputOptions.ResolveTypeNameCollisions {
		schemaPath = append(schemaPath, suffix)
	}
	return schemaPath
}

// GenerateTypesForResponses generates type definitions for any custom types defined in the
// components/responses section of the Swagger spec.
func GenerateTypesForResponses(t *template.Template, responses openapi3.ResponseBodies) ([]TypeDefinition, error) {
	var types []TypeDefinition

	for _, responseName := range SortedMapKeys(responses) {
		responseOrRef := responses[responseName]

		// We have to generate the response object. We're only going to
		// handle media types that conform to JSON. Other responses should
		// simply be specified as strings or byte arrays.
		response := responseOrRef.Value
		content := response.Content

		SortedMapKeys := SortedMapKeys(content)
		for _, mediaType := range SortedMapKeys {
			response := response.Content[mediaType]
			if !isJSONMediaType(mediaType) {
				continue
			}

			schemaPath := componentResponseSchemaPath(responseName, content, mediaType)
			goType, err := GenerateGoSchema(response.Schema, schemaPath)
			if err != nil {
				return nil, fmt.Errorf("error generating Go type for schema in response %s: %w", responseName, err)
			}

			goTypeName, err := componentResponseTypeName(responseName, responseOrRef, mediaType)
			if err != nil {
				return nil, err
			}

			typeDef := TypeDefinition{
				JsonName: responseName,
				Schema:   goType,
				TypeName: goTypeName,
			}

			types = append(types, typeDef)
			types = append(types, goType.AdditionalTypes...)
		}
	}
	return types, nil
}

// GenerateTypesForRequestBodies generates type definitions for any custom types defined in the
// components/requestBodies section of the Swagger spec.
func GenerateTypesForRequestBodies(t *template.Template, bodies map[string]*openapi3.RequestBodyRef) ([]TypeDefinition, error) {
	var types []TypeDefinition

	for _, requestBodyName := range SortedMapKeys(bodies) {
		requestBodyRef := bodies[requestBodyName]

		// As for responses, we will only generate Go code for JSON bodies,
		// the other body formats are up to the user.
		response := requestBodyRef.Value
		for _, mediaType := range SortedMapKeys(response.Content) {
			body := response.Content[mediaType]
			if !isJSONMediaType(mediaType) {
				continue
			}

			goType, err := GenerateGoSchema(body.Schema, []string{requestBodyName})
			if err != nil {
				return nil, fmt.Errorf("error generating Go type for schema in body %s: %w", requestBodyName, err)
			}

			goTypeName, err := renameRequestBody(requestBodyName, requestBodyRef)
			if err != nil {
				return nil, fmt.Errorf("error making name for components/schemas/%s: %w", requestBodyName, err)
			}

			if resolved := resolvedNameForComponent("requestBodies", requestBodyName, mediaType); resolved != "" {
				goTypeName = resolved
			}

			typeDef := TypeDefinition{
				JsonName: requestBodyName,
				Schema:   goType,
				TypeName: goTypeName,
			}

			if requestBodyRef.Ref != "" {
				// Generate a reference type for referenced bodies
				refType, err := RefPathToGoType(requestBodyRef.Ref)
				if err != nil {
					return nil, fmt.Errorf("error generating Go type for (%s) in body %s: %w", requestBodyRef.Ref, requestBodyName, err)
				}
				typeDef.TypeName = SchemaNameToTypeName(refType)
			}
			types = append(types, typeDef)
			types = append(types, goType.AdditionalTypes...)
		}
	}
	return types, nil
}

// GenerateTypesForSecuritySchemes generates type definitions for any custom types defined in the
// components/securitySchemes section of the Swagger spec.
func GenerateTypesForSecuritySchemes(t *template.Template, schemes map[string]*openapi3.SecuritySchemeRef) ([]TypeDefinition, error) {
	var types []TypeDefinition

	for _, schemeName := range SortedSecuritySchemeKeys(schemes) {
		if importedSecuritySchemeScopes(schemes[schemeName].Ref) != "" {
			// The scheme $refs a spec assigned to another package by
			// import-mapping. That package declares the context key type;
			// the scopes constant alias emitted by GenerateConstants
			// carries it over, so no local type is declared.
			continue
		}
		// Generate a type to be used as a key in context.WithValue
		goTypeName := LowercaseFirstCharacter(SchemaNameToTypeName(schemeName)) + "ContextKey"
		goType := Schema{
			GoType:      "string",
			Description: fmt.Sprintf("is the context key for %s security scheme", schemeName),
		}

		types = append(types, TypeDefinition{
			JsonName: schemeName,
			TypeName: goTypeName,
			Schema:   goType,
		})
	}

	return types, nil
}

// GenerateTypes passes a bunch of types to the template engine, and buffers
// its output into a string.
func GenerateTypes(t *template.Template, types []TypeDefinition) (string, error) {
	m := map[string]TypeDefinition{}
	var ts []TypeDefinition

	for _, typ := range types {
		if prevType, found := m[typ.TypeName]; found {
			// If type names collide, we need to see if they refer to the same
			// exact type definition, in which case, we can de-dupe. If they
			// don't match, we error out.
			if TypeDefinitionsEquivalent(prevType, typ) {
				continue
			}
			return "", fmt.Errorf("duplicate typename '%s' detected, can't auto-rename, "+
				"please use x-go-name to specify your own name for one of them", typ.TypeName)
		}

		m[typ.TypeName] = typ

		ts = append(ts, typ)
	}

	context := struct {
		Types []TypeDefinition
	}{
		Types: ts,
	}

	return GenerateTemplates([]string{"typedef.tmpl"}, t, context)
}

// resolvedNameForComponent looks up the resolved Go type name for a component
// identified by its section (e.g., "schemas", "parameters") and name.
// For content-bearing sections (responses, requestBodies), an optional
// contentType can be provided to match the exact media type entry.
// Returns empty string if no resolved name is available.
func resolvedNameForComponent(section, name string, contentType ...string) string {
	if len(globalState.resolvedNames) == 0 {
		return ""
	}

	// Direct key match for schemas, parameters, headers
	key := "components/" + section + "/" + name
	if resolved, ok := globalState.resolvedNames[key]; ok {
		return resolved
	}

	// For responses and requestBodies, the path includes content type info.
	// If a specific content type was provided, do an exact match.
	if len(contentType) > 0 && contentType[0] != "" {
		exactKey := key + "/content/" + contentType[0]
		if resolved, ok := globalState.resolvedNames[exactKey]; ok {
			return resolved
		}
	}

	// Fall back to prefix match for callers that don't specify content type.
	// Sort matching keys so the result is deterministic across runs.
	prefix := key + "/"
	var matches []string
	for k := range globalState.resolvedNames {
		if strings.HasPrefix(k, prefix) {
			matches = append(matches, k)
		}
	}
	if len(matches) > 0 {
		if len(matches) > 1 {
			slices.Sort(matches)
		}
		return globalState.resolvedNames[matches[0]]
	}

	return ""
}

// resolvedNameForRefPath looks up the resolved Go type name for a $ref path
// like "#/components/responses/Foo", optionally scoped to a specific content type.
func resolvedNameForRefPath(refPath, contentType string) string {
	if len(globalState.resolvedNames) == 0 || !strings.HasPrefix(refPath, "#/") {
		return ""
	}
	parts := strings.Split(refPath, "/")
	if len(parts) != 4 || parts[1] != "components" {
		return ""
	}
	return resolvedNameForComponent(parts[2], parts[3], contentType)
}

func GenerateEnums(t *template.Template, types []TypeDefinition) (string, error) {
	enums := []EnumDefinition{}

	// Keep track of which enums we've generated
	m := map[string]bool{}

	// These are all types defined globally
	for _, tp := range types {
		if found := m[tp.TypeName]; found {
			continue
		}

		m[tp.TypeName] = true

		if len(tp.Schema.EnumValues) > 0 {
			wrapper := ""
			if tp.Schema.GoType == "string" {
				wrapper = `"`
			}
			enums = append(enums, EnumDefinition{
				Schema:         tp.Schema,
				TypeName:       tp.TypeName,
				ValueWrapper:   wrapper,
				PrefixTypeName: globalState.options.Compatibility.AlwaysPrefixEnumValues || tp.ForceEnumPrefix,
			})
		}
	}

	// Now, go through all the enums, and figure out if we have conflicts with
	// any others.
	if globalState.options.Compatibility.DisableEnumValueConflictResolution {
		// Legacy behavior: compare generated constant names via GetValues().
		// This is order-dependent because GetValues() reflects already-applied
		// prefixes, so enums processed later (in sorted schema-name order) may
		// miss conflicts with enums that were prefixed in an earlier iteration.
		// Preserved here as an escape hatch for users who need to keep their
		// existing generated output.
		for i := range enums {
			e1 := enums[i]
			for j := i + 1; j < len(enums); j++ {
				e2 := enums[j]
				for e1key := range e1.GetValues() {
					if _, found := e2.GetValues()[e1key]; found {
						e1.PrefixTypeName = true
						e2.PrefixTypeName = true
						enums[i] = e1
						enums[j] = e2
						break
					}
				}
			}
		}
	} else {
		// Resolve cross-enum constant-name collisions by prefixing each
		// conflicting enum's constants with its type name. Prefixing can itself
		// introduce a new collision — a prefixed name like "Enum1One" matching
		// another enum's raw value — so we iterate to a fixed point.
		for {
			changed := false
			for i := range enums {
				for j := i + 1; j < len(enums); j++ {
					if enums[i].PrefixTypeName && enums[j].PrefixTypeName {
						continue
					}
					if enumsConflict(enums[i], enums[j]) {
						if !enums[i].PrefixTypeName {
							enums[i].PrefixTypeName = true
							changed = true
						}
						if !enums[j].PrefixTypeName {
							enums[j].PrefixTypeName = true
							changed = true
						}
					}
				}
			}
			if !changed {
				break
			}
		}
	}

	// Check each enum against global type names and self-conflict.
	for i := range enums {
		e1 := enums[i]

		// now see if this enum conflicts with any global type names.
		for _, tp := range types {
			// Skip over enums, since we've handled those above.
			if len(tp.Schema.EnumValues) > 0 {
				continue
			}
			_, found := e1.Schema.EnumValues[tp.TypeName]
			if found {
				e1.PrefixTypeName = true
				enums[i] = e1
			}
		}

		// Another edge case is that an enum value can conflict with its own
		// type name.
		_, found := e1.GetValues()[e1.TypeName]
		if found {
			e1.PrefixTypeName = true
			enums[i] = e1
		}
	}

	// A non-string enum is emitted without quotes, so each value is copied
	// into the const block as Go source. Only a number or boolean literal is
	// acceptable there; anything else would be an identifier or an expression
	// the spec got to choose.
	for _, e := range enums {
		if e.ValueWrapper != "" {
			continue
		}
		for _, value := range SortedMapKeys(e.Schema.EnumValues) {
			if !isNumberOrBoolLiteral(e.Schema.EnumValues[value]) {
				return "", fmt.Errorf("enum value %q of %s is not a number or boolean literal, which its Go type %s requires", e.Schema.EnumValues[value], e.TypeName, e.Schema.GoType)
			}
		}
	}

	return GenerateTemplates([]string{"constants.tmpl"}, t, Constants{
		EnumDefinitions:  enums,
		SkipEnumValidate: globalState.options.OutputOptions.SkipEnumValidate,
		SkipEnumValues:   globalState.options.OutputOptions.SkipEnumValues,
	})
}

// isNumberOrBoolLiteral reports whether s is a Go number or boolean literal
// that may be emitted unquoted as the value of a non-string enum constant.
func isNumberOrBoolLiteral(s string) bool {
	if s == "true" || s == "false" {
		return true
	}
	_, err := strconv.ParseFloat(s, 64)
	return err == nil
}

// enumsConflict reports whether two enums must be disambiguated by prefixing.
//
// They conflict when they share a raw value name, or when their current
// effective constant names collide. The raw-value check uses Schema.EnumValues,
// which is immutable, so the result is independent of any prefixing already
// applied earlier in the same pass — otherwise prefixing one enum could mask
// its conflict with a third (the order-dependent bug this resolution fixes).
// The effective-name check uses GetValues() to catch collisions *introduced* by
// prefixing, e.g. a prefixed "Enum1One" matching another enum's raw value.
func enumsConflict(a, b EnumDefinition) bool {
	for name := range a.Schema.EnumValues {
		if _, ok := b.Schema.EnumValues[name]; ok {
			return true
		}
	}
	bValues := b.GetValues()
	for name := range a.GetValues() {
		if _, ok := bValues[name]; ok {
			return true
		}
	}
	return false
}

// GenerateImports generates our import statements and package definition.
func GenerateImports(t *template.Template, externalImports []string, packageName string, versionOverride *string) (string, error) {
	// Read build version for incorporating into generated files
	// Unit tests have ok=false, so we'll just use "unknown" for the
	// version if we can't read this.

	modulePath := "unknown module path"
	moduleVersion := "unknown version"
	if bi, ok := debug.ReadBuildInfo(); ok {
		if bi.Main.Path != "" {
			modulePath = bi.Main.Path
		}
		if bi.Main.Version != "" {
			moduleVersion = bi.Main.Version
		}
		if versionOverride != nil {
			moduleVersion = *versionOverride
		}
	}

	context := struct {
		ExternalImports   []string
		PackageName       string
		ModuleName        string
		Version           string
		AdditionalImports []AdditionalImport
		RouterImports     []AdditionalImport
	}{
		ExternalImports:   externalImports,
		PackageName:       packageName,
		ModuleName:        modulePath,
		Version:           moduleVersion,
		AdditionalImports: globalState.options.AdditionalImports,
		RouterImports:     globalState.options.Generate.RouterImports(),
	}

	out, err := GenerateTemplates([]string{"imports.tmpl"}, t, context)
	if err != nil {
		return "", err
	}
	return dedupeImportLines(out), nil
}

// dedupeImportLines drops repeated lines from the import block of the rendered
// imports template. The template imports a fixed set of packages, and an
// x-go-type-import or additional-imports entry may name one of them again,
// e.g. `x-go-type-import: {path: time}`; Go rejects the second import of the
// same name. Lines are compared exactly, so an aliased import of a package is
// left alone.
func dedupeImportLines(src string) string {
	lines := strings.Split(src, "\n")
	out := make([]string, 0, len(lines))
	seen := make(map[string]bool)
	inBlock := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		switch {
		case !inBlock && trimmed == "import (":
			inBlock = true
		case inBlock && trimmed == ")":
			inBlock = false
		case inBlock && trimmed != "":
			if seen[trimmed] {
				continue
			}
			seen[trimmed] = true
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

// GenerateAdditionalPropertyBoilerplate generates all the glue code which provides
// the API for interacting with additional properties and JSON-ification
func GenerateAdditionalPropertyBoilerplate(t *template.Template, typeDefs []TypeDefinition) (string, error) {
	var filteredTypes []TypeDefinition

	m := map[string]bool{}

	for _, t := range typeDefs {
		if found := m[t.TypeName]; found {
			continue
		}

		m[t.TypeName] = true

		if t.Schema.HasAdditionalProperties {
			filteredTypes = append(filteredTypes, t)
		}
	}

	context := struct {
		Types []TypeDefinition
	}{
		Types: filteredTypes,
	}

	return GenerateTemplates([]string{"additional-properties.tmpl"}, t, context)
}

func GenerateUnionBoilerplate(t *template.Template, typeDefs []TypeDefinition) (string, error) {
	var filteredTypes []TypeDefinition
	seen := map[string]bool{}
	for _, t := range typeDefs {
		if seen[t.TypeName] {
			continue
		}
		seen[t.TypeName] = true
		if len(t.Schema.UnionElements) != 0 {
			filteredTypes = append(filteredTypes, t)
		}
	}

	if len(filteredTypes) == 0 {
		return "", nil
	}

	context := struct {
		Types []TypeDefinition
	}{
		Types: filteredTypes,
	}

	return GenerateTemplates([]string{"union.tmpl"}, t, context)
}

func GenerateUnionAndAdditionalProopertiesBoilerplate(t *template.Template, typeDefs []TypeDefinition) (string, error) {
	var filteredTypes []TypeDefinition
	seen := map[string]bool{}
	for _, t := range typeDefs {
		if seen[t.TypeName] {
			continue
		}
		seen[t.TypeName] = true
		if len(t.Schema.UnionElements) != 0 && t.Schema.HasAdditionalProperties {
			filteredTypes = append(filteredTypes, t)
		}
	}

	if len(filteredTypes) == 0 {
		return "", nil
	}
	context := struct {
		Types []TypeDefinition
	}{
		Types: filteredTypes,
	}

	return GenerateTemplates([]string{"union-and-additional-properties.tmpl"}, t, context)
}

// SanitizeCode runs sanitizers across the generated Go code to ensure the
// generated code will be able to compile.
func SanitizeCode(goCode string) string {
	// remove any byte-order-marks which break Go-Code
	// See: https://groups.google.com/forum/#!topic/golang-nuts/OToNIPdfkks
	return strings.ReplaceAll(goCode, "\uFEFF", "")
}

// GetUserTemplateText attempts to retrieve the template text from a passed in URL or file
// path when inputData is more than one line.
// This function will attempt to load a file first, and if it fails, will try to get the
// data from the remote endpoint.
// The timeout for remote download file is 30 seconds.
func GetUserTemplateText(inputData string) (template string, err error) {
	// if the input data is more than one line, assume its a template and return that data.
	if strings.Contains(inputData, "\n") {
		return inputData, nil
	}

	// load data from file
	data, err := os.ReadFile(inputData)
	// return data if found and loaded
	if err == nil {
		return string(data), nil
	}

	// check for non "not found" errors
	if !os.IsNotExist(err) {
		return "", fmt.Errorf("failed to open file %s: %w", inputData, err)
	}

	// attempt to get data from url with timeout
	const downloadTimeout = 30 * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), downloadTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, inputData, http.NoBody)
	if err != nil {
		return "", fmt.Errorf("failed to create request GET %s: %w", inputData, err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to execute GET request data from %s: %w", inputData, err)
	}
	if resp != nil {
		defer func() {
			_ = resp.Body.Close()
		}()
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("got non %d status code on GET %s", resp.StatusCode, inputData)
	}
	data, err = io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("failed to read response body from GET %s: %w", inputData, err)
	}

	return string(data), nil
}

// LoadTemplates loads all of our template files into a text/template. The
// path of template is relative to the templates directory.
func LoadTemplates(src embed.FS, t *template.Template) error {
	return fs.WalkDir(src, "templates", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("error walking directory %s: %w", path, err)
		}
		if d.IsDir() {
			return nil
		}
		// hooks.tmpl files hold a framework's {{define}} overrides for the
		// shared server-*.tmpl skeletons. They are intentionally NOT loaded
		// into the shared base tree: buildServerTemplates parses each one into
		// a per-framework clone instead. Loading them here would let one
		// framework's overrides clobber the skeleton defaults that other
		// frameworks (and unmigrated ones) rely on.
		if d.Name() == "hooks.tmpl" {
			return nil
		}

		buf, err := src.ReadFile(path)
		if err != nil {
			return fmt.Errorf("error reading file '%s': %w", path, err)
		}

		templateName := strings.TrimPrefix(path, "templates/")
		tmpl := t.New(templateName)
		_, err = tmpl.Parse(string(buf))
		if err != nil {
			return fmt.Errorf("parsing template '%s': %w", path, err)
		}
		return nil
	})
}

// serverTemplateHooks maps a server framework key to the embedded path of its
// hooks file. A hooks file is a set of {{define "..."}} blocks that override the
// {{block}} defaults in the shared server-*.tmpl skeletons.
//
// Only frameworks whose generated code deviates from the skeleton defaults need
// an entry. The skeleton defaults ARE the stdhttp shape, so stdhttp (and the
// frameworks not yet migrated to the layering: echo, gin, fiber, iris) run the
// templates straight from the base tree with no clone.
var serverTemplateHooks = map[string]string{
	"chi":     "templates/chi/hooks.tmpl",
	"gorilla": "templates/gorilla/hooks.tmpl",
	"echo":    "templates/echo/hooks.tmpl",
	"echo5":   "templates/echo/v5/hooks.tmpl",
	"fiber":   "templates/fiber/hooks.tmpl",
	"fiberv3": "templates/fiber-v3/hooks.tmpl",
	"gin":     "templates/gin/hooks.tmpl",
	"iris":    "templates/iris/hooks.tmpl",
}

// buildServerTemplates clones the base template tree once per framework in
// serverTemplateHooks and parses that framework's hooks file into the clone.
// text/template permits redefining a template that has not yet been executed,
// so parsing the {{define}} overrides replaces the skeleton {{block}} defaults
// in the clone (last definition wins). It must be called before the base tree
// is executed, because a template cannot be cloned once it has run.
func buildServerTemplates(src embed.FS, base *template.Template) (map[string]*template.Template, error) {
	result := make(map[string]*template.Template, len(serverTemplateHooks))
	for framework, path := range serverTemplateHooks {
		clone, err := base.Clone()
		if err != nil {
			return nil, fmt.Errorf("cloning base templates for %s: %w", framework, err)
		}
		buf, err := src.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("reading hooks file '%s': %w", path, err)
		}
		if _, err := clone.Parse(string(buf)); err != nil {
			return nil, fmt.Errorf("parsing hooks file '%s': %w", path, err)
		}
		result[framework] = clone
	}
	return result, nil
}

func OperationSchemaImports(s *Schema) (map[string]goImport, error) {
	res := map[string]goImport{}

	for _, p := range s.Properties {
		imprts, err := GoSchemaImports(&openapi3.SchemaRef{Value: p.Schema.OAPISchema})
		if err != nil {
			return nil, err
		}
		maps.Copy(res, imprts)
	}

	imprts, err := GoSchemaImports(&openapi3.SchemaRef{Value: s.OAPISchema})
	if err != nil {
		return nil, err
	}
	maps.Copy(res, imprts)
	return res, nil
}

func OperationImports(ops []OperationDefinition) (map[string]goImport, error) {
	res := map[string]goImport{}
	for _, op := range ops {
		for _, pd := range [][]ParameterDefinition{op.PathParams, op.QueryParams} {
			for _, p := range pd {
				imprts, err := OperationSchemaImports(&p.Schema)
				if err != nil {
					return nil, err
				}
				maps.Copy(res, imprts)
			}
		}

		for _, b := range op.Bodies {
			imprts, err := OperationSchemaImports(&b.Schema)
			if err != nil {
				return nil, err
			}
			maps.Copy(res, imprts)
		}

		for _, b := range op.Responses {
			for _, c := range b.Contents {
				imprts, err := OperationSchemaImports(&c.Schema)
				if err != nil {
					return nil, err
				}
				maps.Copy(res, imprts)
			}
			if !op.IsWebhook && !op.IsCallback {
				for _, h := range b.Headers {
					imprts, err := OperationSchemaImports(&h.Schema)
					if err != nil {
						return nil, err
					}
					maps.Copy(res, imprts)
				}
			}
		}

	}
	return res, nil
}

func GetTypeDefinitionsImports(swagger *openapi3.T, excludeSchemas []string) (map[string]goImport, error) {
	res := map[string]goImport{}
	if swagger.Components == nil {
		return res, nil
	}

	schemaImports, err := GetSchemaImports(swagger.Components.Schemas, excludeSchemas)
	if err != nil {
		return nil, err
	}

	reqBodiesImports, err := GetRequestBodiesImports(swagger.Components.RequestBodies)
	if err != nil {
		return nil, err
	}

	responsesImports, err := GetResponsesImports(swagger.Components.Responses)
	if err != nil {
		return nil, err
	}

	parametersImports, err := GetParametersImports(swagger.Components.Parameters)
	if err != nil {
		return nil, err
	}

	for _, imprts := range []map[string]goImport{schemaImports, reqBodiesImports, responsesImports, parametersImports} {
		maps.Copy(res, imprts)
	}
	return res, nil
}

func GoSchemaImports(schemas ...*openapi3.SchemaRef) (map[string]goImport, error) {
	res := map[string]goImport{}
	for _, sref := range schemas {
		if sref == nil {
			return nil, nil
		}

		if gi, err := ParseGoImportExtension(sref); err != nil {
			return nil, err
		} else if gi != nil {
			res[gi.String()] = *gi
		}

		if sref.Value == nil || IsGoTypeReference(sref.Ref) {
			continue
		}
		schemaVal := sref.Value

		t := schemaPrimaryType(schemaVal.Type)
		if t.Slice() == nil || t.Is("object") {
			for _, v := range schemaVal.Properties {
				imprts, err := GoSchemaImports(v)
				if err != nil {
					return nil, err
				}
				maps.Copy(res, imprts)
			}
		} else if t.Is("array") {
			imprts, err := GoSchemaImports(schemaVal.Items)
			if err != nil {
				return nil, err
			}
			maps.Copy(res, imprts)
		}
	}
	return res, nil
}

func GetSchemaImports(schemas map[string]*openapi3.SchemaRef, excludeSchemas []string) (map[string]goImport, error) {
	res := map[string]goImport{}
	excludeSchemasMap := make(map[string]bool)
	for _, schema := range excludeSchemas {
		excludeSchemasMap[schema] = true
	}
	for schemaName, schema := range schemas {
		if _, ok := excludeSchemasMap[schemaName]; ok {
			continue
		}

		imprts, err := GoSchemaImports(schema)
		if err != nil {
			return nil, err
		}
		maps.Copy(res, imprts)
	}
	return res, nil
}

func GetRequestBodiesImports(bodies map[string]*openapi3.RequestBodyRef) (map[string]goImport, error) {
	res := map[string]goImport{}
	for _, r := range bodies {
		response := r.Value
		for mediaType, body := range response.Content {
			if !isJSONMediaType(mediaType) {
				continue
			}

			imprts, err := GoSchemaImports(body.Schema)
			if err != nil {
				return nil, err
			}
			maps.Copy(res, imprts)
		}
	}
	return res, nil
}

func GetResponsesImports(responses map[string]*openapi3.ResponseRef) (map[string]goImport, error) {
	res := map[string]goImport{}
	for _, r := range responses {
		response := r.Value
		for mediaType, body := range response.Content {
			if !isJSONMediaType(mediaType) {
				continue
			}

			imprts, err := GoSchemaImports(body.Schema)
			if err != nil {
				return nil, err
			}
			maps.Copy(res, imprts)
		}
		for _, header := range response.Headers {
			if header == nil || header.Value == nil {
				continue
			}
			if header.Value.Schema != nil {
				imprts, err := GoSchemaImports(header.Value.Schema)
				if err != nil {
					return nil, err
				}
				maps.Copy(res, imprts)
			} else if mt, ok := singleJSONContent(header.Value.Content); ok && mt != nil {
				imprts, err := GoSchemaImports(mt.Schema)
				if err != nil {
					return nil, err
				}
				maps.Copy(res, imprts)
			}
		}
	}
	return res, nil
}

func GetParametersImports(params map[string]*openapi3.ParameterRef) (map[string]goImport, error) {
	res := map[string]goImport{}
	for _, param := range params {
		if param.Value == nil {
			continue
		}
		imprts, err := GoSchemaImports(param.Value.Schema)
		if err != nil {
			return nil, err
		}
		maps.Copy(res, imprts)
	}
	return res, nil
}

func SetGlobalStateSpec(spec *openapi3.T) {
	globalState.spec = spec
}
