package codegen

import (
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"regexp"
	"sort"
	"strings"

	"github.com/oapi-codegen/oapi-codegen/v2/pkg/util"
)

// defaultStreamingContentTypes are the regex patterns matched against
// response Content-Type to decide when the strict-server should emit a
// flush-per-chunk streaming path. User-supplied patterns are merged on top.
var defaultStreamingContentTypes = []string{
	"text/event-stream",
	"application/jsonl",
	"application/x-ndjson",
}

type AdditionalImport struct {
	Alias   string `yaml:"alias,omitempty"`
	Package string `yaml:"package"`
}

// Configuration defines code generation customizations
type Configuration struct {
	// PackageName to generate the code under
	PackageName string `yaml:"package"`
	// Generate specifies which supported output formats to generate
	Generate GenerateOptions `yaml:"generate,omitempty"`
	// CompatibilityOptions specifies backward compatibility settings for the code generator
	Compatibility CompatibilityOptions `yaml:"compatibility,omitempty"`
	// OutputOptions are used to modify the output code in some way.
	OutputOptions OutputOptions `yaml:"output-options,omitempty"`
	// ImportMapping specifies the golang package path for each external reference
	ImportMapping map[string]string `yaml:"import-mapping,omitempty"`
	// AllowRemoteRefsFrom lists the remote documents that external $refs in
	// the input specification may be fetched from while it is loaded. Each
	// entry is the URL of a referenced document exactly as it appears in the
	// $ref, without the fragment, or "*" to allow every URL. When empty, which
	// is the default, remote references are refused and only references to
	// local files are followed.
	AllowRemoteRefsFrom []string `yaml:"allow-remote-refs-from,omitempty"`
	// AdditionalImports defines any additional Go imports to add to the generated code
	AdditionalImports []AdditionalImport `yaml:"additional-imports,omitempty"`
	// NoVCSVersionOverride allows overriding the version of the application for cases where no Version Control System (VCS) is available when building, for instance when using a Nix derivation.
	// See documentation for how to use it in examples/no-vcs-version-override/README.md
	NoVCSVersionOverride *string `yaml:"-"`
}

// Validate checks whether Configuration represent a valid configuration
func (o Configuration) Validate() error {
	if o.PackageName == "" {
		return errors.New("package name must be specified")
	}

	for _, entry := range o.AllowRemoteRefsFrom {
		entry = strings.TrimSpace(entry)
		if entry == "*" {
			continue
		}
		u, err := url.Parse(entry)
		if err != nil || u.Scheme == "" || u.Host == "" || u.Fragment != "" || u.RawFragment != "" {
			return fmt.Errorf("allow-remote-refs-from entries are the URL of a referenced document without its fragment, or \"*\": got %q", entry)
		}
	}

	// Only one server type should be specified at a time.
	nServers := 0
	if o.Generate.IrisServer {
		nServers++
	}
	if o.Generate.ChiServer {
		nServers++
	}
	if o.Generate.FiberServer {
		nServers++
	}
	if o.Generate.FiberV3Server {
		nServers++
	}
	if o.Generate.EchoServer {
		nServers++
	}
	if o.Generate.Echo5Server {
		nServers++
	}
	if o.Generate.GorillaServer {
		nServers++
	}
	if o.Generate.StdHTTPServer {
		nServers++
	}
	if o.Generate.GinServer {
		nServers++
	}
	if nServers > 1 {
		return errors.New("only one server type is supported at a time")
	}

	var errs []error
	if problems := o.Generate.Validate(); problems != nil {
		for k, v := range problems {
			errs = append(errs, fmt.Errorf("`generate` configuration for %v was incorrect: %v", k, v))
		}
	}

	if problems := o.Compatibility.Validate(); problems != nil {
		for k, v := range problems {
			errs = append(errs, fmt.Errorf("`compatibility-options` configuration for %v was incorrect: %v", k, v))
		}
	}

	if problems := o.OutputOptions.Validate(); problems != nil {
		for k, v := range problems {
			errs = append(errs, fmt.Errorf("`output-options` configuration for %v was incorrect: %v", k, v))
		}
	}

	// compatibility.old-enum-conflicts names enum constants along a code path
	// of its own, which joins the pieces of a name with underscores and
	// relies on the normalizer to remove them again.
	if o.Compatibility.OldEnumConflicts && o.OutputOptions.Naming.EnumValues.KeepUnderscores {
		errs = append(errs, errors.New("`output-options.naming.enum-values.keep-underscores` cannot be combined with `compatibility.old-enum-conflicts`"))
	}

	// import-mapping keys are the paths of $ref'd documents (a relative
	// file path or URL). A JSON pointer key can never match anything —
	// references within the same document always resolve to the package
	// being generated — so it is a configuration mistake, not a mapping.
	for _, specPath := range SortedMapKeys(o.ImportMapping) {
		if strings.HasPrefix(specPath, "#") {
			errs = append(errs, fmt.Errorf("`import-mapping` key %q is a JSON pointer, but keys must be the path or URL of a $ref'd document; references within the same document cannot be remapped to another package — see https://github.com/oapi-codegen/oapi-codegen/tree/main/examples/import-mapping", specPath))
		}
	}

	err := errors.Join(errs...)
	if err != nil {
		return fmt.Errorf("failed to validate configuration: %w", err)
	}

	return nil
}

// Warnings returns informational diagnostics about cross-field configuration
// combinations that aren't outright errors but are likely to produce
// generated code that doesn't compile, or that requires the user to know a
// specific multi-config convention. The warnings are surfaced on stderr by
// the CLI so the user notices before running `go build`.
func (o Configuration) Warnings() map[string]string {
	warnings := make(map[string]string)

	// `generate-types-for-anonymous-schemas` hoists inline schemas into
	// named Go types. The declarations of those named types are emitted
	// only when `generate.models: true`. If the flag is set with
	// `models: false` alongside a client or server generator, the
	// generated code will reference type names that this config does
	// not declare.
	//
	// This is fine when a sibling config (e.g. a `models: true` config
	// emitting into the same Go package) declares the types, but is a
	// hard compile failure if no sibling is present. We can't tell the
	// two cases apart from a single config, so we warn rather than
	// error — split-config users can ignore the warning; single-config
	// users get a heads-up before `go build` fails.
	if o.OutputOptions.GenerateTypesForAnonymousSchemas && !o.Generate.Models && o.Generate.AnyOperationGenerator() {
		warnings["generate-types-for-anonymous-schemas"] = "the flag is set with `generate.models: false` and a client/server generator. The hoisted named types this config emits references to will not be declared by this config. If a sibling config emits `generate.models: true` into the same Go package with the same flag setting, you can ignore this warning. Otherwise, set `generate.models: true` in this config or remove the flag to fall back to anonymous structs."
	}

	if o.Compatibility.OldMergeSchemas {
		warnings["old-merge-schemas"] = fmt.Sprintf("is deprecated; set `compatibility.schema-merging-behavior: %s` instead, which it is an alias for.", SchemaMergingV1)
	}

	return warnings
}

// UpdateDefaults sets reasonable default values for unset fields in Configuration
func (o Configuration) UpdateDefaults() Configuration {
	if reflect.ValueOf(o.Generate).IsZero() {
		o.Generate = GenerateOptions{
			EchoServer:   true,
			Models:       true,
			EmbeddedSpec: true,
		}
	}
	return o
}

// GenerateOptions specifies which supported output formats to generate.
type GenerateOptions struct {
	// IrisServer specifies whether to generate iris server boilerplate
	IrisServer bool `yaml:"iris-server,omitempty"`
	// ChiServer specifies whether to generate chi server boilerplate
	ChiServer bool `yaml:"chi-server,omitempty"`
	// FiberServer specifies whether to generate fiber server boilerplate
	FiberServer bool `yaml:"fiber-server,omitempty"`
	// FiberV3Server specifies whether to generate fiber v3 server boilerplate
	FiberV3Server bool `yaml:"fiber-v3-server,omitempty"`
	// EchoServer specifies whether to generate echo server boilerplate
	EchoServer bool `yaml:"echo-server,omitempty"`
	// Echo5Server specifies whether to generate echo v5 server boilerplate
	Echo5Server bool `yaml:"echo5-server,omitempty"`
	// GinServer specifies whether to generate gin server boilerplate
	GinServer bool `yaml:"gin-server,omitempty"`
	// GorillaServer specifies whether to generate Gorilla server boilerplate
	GorillaServer bool `yaml:"gorilla-server,omitempty"`
	// StdHTTPServer specifies whether to generate stdlib http server boilerplate
	StdHTTPServer bool `yaml:"std-http-server,omitempty"`
	// Strict specifies whether to generate strict server wrapper
	Strict bool `yaml:"strict-server,omitempty"`
	// Client specifies whether to generate client boilerplate
	Client bool `yaml:"client,omitempty"`
	// Models specifies whether to generate type definitions
	Models bool `yaml:"models,omitempty"`
	// EmbeddedSpec indicates whether to embed the swagger spec in the generated code
	EmbeddedSpec bool `yaml:"embedded-spec,omitempty"`
	// ServerURLs generates types for the `Server` definitions' URLs, instead of needing to provide your own values
	ServerURLs bool `yaml:"server-urls,omitempty"`
}

// RouterImports returns the framework-specific and strict middleware imports
// needed based on which server type is selected.
func (g GenerateOptions) RouterImports() []AdditionalImport {
	var imports []AdditionalImport

	switch {
	case g.EchoServer:
		imports = append(imports, AdditionalImport{Package: "github.com/labstack/echo/v4"})
	case g.Echo5Server:
		imports = append(imports, AdditionalImport{Package: "github.com/labstack/echo/v5"})
	case g.ChiServer:
		imports = append(imports, AdditionalImport{Package: "github.com/go-chi/chi/v5"})
	case g.GinServer:
		imports = append(imports, AdditionalImport{Package: "github.com/gin-gonic/gin"})
		imports = append(imports, AdditionalImport{Package: "github.com/gin-gonic/gin/binding"})
	case g.GorillaServer:
		imports = append(imports, AdditionalImport{Package: "github.com/gorilla/mux"})
	case g.FiberServer:
		imports = append(imports, AdditionalImport{Package: "github.com/gofiber/fiber/v2"})
	case g.FiberV3Server:
		imports = append(imports, AdditionalImport{Package: "github.com/gofiber/fiber/v3"})
	case g.IrisServer:
		imports = append(imports, AdditionalImport{Package: "github.com/kataras/iris/v12"})
		imports = append(imports, AdditionalImport{Package: "github.com/kataras/iris/v12/core/router"})
	case g.StdHTTPServer:
	}

	return imports
}

// AnyOperationGenerator returns true if any code generator that emits
// per-operation Go code (clients, server frameworks, strict-server) is
// enabled. Used to detect configurations where operation-derived type
// references would be emitted without a corresponding declaration.
func (g GenerateOptions) AnyOperationGenerator() bool {
	return g.Client || g.IrisServer || g.EchoServer || g.Echo5Server ||
		g.ChiServer || g.FiberServer || g.FiberV3Server || g.GinServer || g.GorillaServer ||
		g.StdHTTPServer || g.Strict
}

func (oo GenerateOptions) Validate() map[string]string {
	return nil
}

func (oo GenerateOptions) Warnings() map[string]string {
	return make(map[string]string)
}

// CompatibilityOptions specifies backward compatibility settings for the
// code generator.
type CompatibilityOptions struct {
	// In the past, we merged schemas for `allOf` by inlining each schema
	// within the schema list. This approach, though, is incorrect because
	// `allOf` merges at the schema definition level, not at the resulting model
	// level. So, new behavior merges OpenAPI specs but generates different code
	// than we have in the past. Set OldMergeSchemas to true for the old behavior.
	// Please see https://github.com/oapi-codegen/oapi-codegen/issues/531
	//
	// Deprecated: set SchemaMergingBehavior to "v1" instead, which this is an
	// alias for.
	OldMergeSchemas bool `yaml:"old-merge-schemas,omitempty"`
	// SchemaMergingBehavior selects how schemas composed with allOf are merged
	// into Go types, and how anyOf and oneOf are turned into Go unions. Each
	// value is a version of that behavior:
	//
	//   - "v1": allOf members that are $refs are embedded in the Go struct, and
	//     the fields of inline members are inlined. This was the only behavior
	//     before v1.11.0; OldMergeSchemas: true is an alias for it. For anyOf and
	//     oneOf it does what v2 does.
	//   - "v2": allOf members are merged keyword by keyword into one Go type,
	//     and anyOf and oneOf become a union type with As*, From* and Merge*
	//     methods. The default since v1.11.0.
	//   - "v3": allOf members are merged by what allOf means, a value that
	//     matches every member, and members no value can match are an error.
	//     Unions model more of the spec: an allOf of several unions keeps each,
	//     a oneOf or anyOf that only adds constraints makes no union, and the
	//     As* of a variant with additionalProperties: false rejects keys no
	//     part of the object declares. Added in v2.9.0 as an option; it becomes
	//     the default after at least one release as an option.
	//
	// Leaving it unset means "v2". The versions are compared in
	// https://github.com/oapi-codegen/oapi-codegen/blob/main/docs/schema-merging.md
	SchemaMergingBehavior string `yaml:"schema-merging-behavior,omitempty"`
	// In the past, when a schema combined `allOf` with sibling fields at the
	// same level (`properties`, `required`, `additionalProperties`,
	// `description`), those siblings were silently discarded and the schema
	// was emitted as a Go type alias to its sole `allOf` target. New behavior
	// merges the parent's siblings with the `allOf` members so the generated
	// type carries every field declared in the spec. This is a more accurate
	// translation of OpenAPI semantics, but it changes the shape of generated
	// types: a schema that previously produced `type X = Y` may now produce
	// a distinct struct embedding Y with extra fields, which is not
	// interchangeable with Y in downstream Go code. Set OldAllOfSiblingMerging
	// to true to restore the prior behavior.
	// Please see https://github.com/oapi-codegen/oapi-codegen/issues/697
	OldAllOfSiblingMerging bool `yaml:"old-allof-sibling-merging,omitempty"`
	// Enum values can generate conflicting typenames, so we've updated the
	// code for enum generation to avoid these conflicts, but it will result
	// in some enum types being renamed in existing code. Set OldEnumConflicts to true
	// to revert to old behavior. Please see:
	// Please see https://github.com/oapi-codegen/oapi-codegen/issues/549
	OldEnumConflicts bool `yaml:"old-enum-conflicts,omitempty"`
	// It was a mistake to generate a go type definition for every $ref in
	// the OpenAPI schema. New behavior uses type aliases where possible, but
	// this can generate code which breaks existing builds. Set OldAliasing to true
	// for old behavior.
	// Please see https://github.com/oapi-codegen/oapi-codegen/issues/549
	OldAliasing bool `yaml:"old-aliasing,omitempty"`
	// When an object contains no members, and only an additionalProperties specification,
	// it is flattened to a map
	DisableFlattenAdditionalProperties bool `yaml:"disable-flatten-additional-properties,omitempty"`
	// When an object property is both required and readOnly the go model is generated
	// as a pointer. Set DisableRequiredReadOnlyAsPointer to true to mark them as non pointer.
	// Please see https://github.com/oapi-codegen/oapi-codegen/issues/604
	DisableRequiredReadOnlyAsPointer bool `yaml:"disable-required-readonly-as-pointer,omitempty"`
	// When set to true, always prefix enum values with their type name instead of only
	// when typenames would be conflicting.
	AlwaysPrefixEnumValues bool `yaml:"always-prefix-enum-values,omitempty"`
	// DisableEnumValueConflictResolution turns off cross-enum value conflict
	// resolution. By default, when two enums declare the same value, the
	// generated constants are prefixed with their type name so they don't
	// collide. Set this to true to disable that resolution and restore the
	// prior behavior, in which conflict detection compared already-prefixed
	// constant names and could miss overlaps depending on declaration order.
	// Please see https://github.com/oapi-codegen/oapi-codegen/issues/2391
	DisableEnumValueConflictResolution bool `yaml:"disable-enum-value-conflict-resolution,omitempty"`
	// Our generated code for Chi has historically inverted the order in which Chi middleware is
	// applied such that the last invoked middleware ends up executing first in the Chi chain
	// This resolves the behavior such that middlewares are chained in the order they are invoked.
	// Please see https://github.com/oapi-codegen/oapi-codegen/issues/786
	ApplyChiMiddlewareFirstToLast bool `yaml:"apply-chi-middleware-first-to-last,omitempty"`
	// Our generated code for gorilla/mux has historically inverted the order in which gorilla/mux middleware is
	// applied such that the last invoked middleware ends up executing first in the middlewares chain
	// This resolves the behavior such that middlewares are chained in the order they are invoked.
	// Please see https://github.com/oapi-codegen/oapi-codegen/issues/841
	ApplyGorillaMiddlewareFirstToLast bool `yaml:"apply-gorilla-middleware-first-to-last,omitempty"`
	// CircularReferenceLimit allows controlling the limit for circular reference checking.
	// In some OpenAPI specifications, we have a higher number of circular
	// references than is allowed out-of-the-box, but can be tuned to allow
	// traversing them.
	// Deprecated: In kin-openapi v0.126.0 (https://github.com/getkin/kin-openapi/tree/v0.126.0?tab=readme-ov-file#v01260) the Circular Reference Counter functionality was removed, instead resolving all references with backtracking, to avoid needing to provide a limit to reference counts.
	CircularReferenceLimit int `yaml:"circular-reference-limit"`
	// AllowUnexportedStructFieldNames makes it possible to output structs that have fields that are unexported.
	//
	// This is expected to be used in conjunction with `x-go-name` and `x-oapi-codegen-only-honour-go-name` to override the resulting output field name, and `x-oapi-codegen-extra-tags` to not produce JSON tags for `encoding/json`, such as:
	//
	//  ```yaml
	//   id:
	//     type: string
	//     x-go-name: accountIdentifier
	//     x-oapi-codegen-extra-tags:
	//       json: "-"
	//     x-oapi-codegen-only-honour-go-name: true
	//   ```
	//
	// NOTE that this can be confusing to users of your OpenAPI specification, who may see a field present and therefore be expecting to see/use it in the request/response, without understanding the nuance of how `oapi-codegen` generates the code.
	AllowUnexportedStructFieldNames bool `yaml:"allow-unexported-struct-field-names"`

	// PreserveOriginalOperationIdCasingInEmbeddedSpec ensures that the `operationId` from the source spec is kept intact in case when embedding it into the Embedded Spec output.
	// When `oapi-codegen` parses the original OpenAPI specification, it will apply the configured `output-options.name-normalizer` to each operation's `operationId` before that is used to generate code from.
	// However, this is also applied to the copy of the `operationId`s in the `embedded-spec` generation, which means that the embedded OpenAPI specification is then out-of-sync with the input specificiation.
	// To ensure that the `operationId` in the embedded spec is preserved as-is from the input specification, set this.
	// NOTE that this will not impact generated code.
	// NOTE that if you're using `include-operation-ids` or `exclude-operation-ids` you may want to ensure that the `operationId`s used are correct.
	PreserveOriginalOperationIdCasingInEmbeddedSpec bool `yaml:"preserve-original-operation-id-casing-in-embedded-spec"`

	// HeadersImplicitlyRequired treats all response headers as required, ignoring
	// the `required` property from the header definition. Prior to v2.6.0,
	// oapi-codegen generated all response headers as direct values (implicitly
	// required). The OpenAPI specification defaults headers to optional
	// (required: false), so the corrected behavior generates optional headers as
	// pointers. Set this to true to restore the old behavior where all headers
	// are treated as required.
	// Please see https://github.com/oapi-codegen/oapi-codegen/issues/2267
	HeadersImplicitlyRequired bool `yaml:"headers-implicitly-required,omitempty"`

	// EnableAuthScopesOnContext re-enables the legacy emission of security
	// scheme scopes by generated server code: the per-scheme context key
	// types (e.g. `bearerAuthContextKey`), the scope constants (e.g.
	// `BearerAuthScopes`), and the per-operation calls that store the
	// operation's scopes into the request context.
	//
	// A security scheme that is a $ref into a spec covered by import-mapping
	// does not declare its own context key type; its scopes constant is an
	// alias of the one in the mapped package, so `context.Value` lookups use
	// the same key across the generated packages. This requires the mapped
	// spec's config to also set this flag, so that the referenced constant
	// exists. Please see
	// https://github.com/oapi-codegen/oapi-codegen/issues/2383
	//
	// Deprecated: this mechanism is off by default because it flattens the
	// OpenAPI `security` requirements into a per-scheme list of scopes, and
	// cannot represent alternative schemes (OR), combined schemes (AND), or
	// anonymous (`{}`) alternatives. Authentication and authorization should
	// instead be performed at runtime using the request validation
	// middleware, which evaluates the spec's security requirements directly.
	// Please see https://github.com/oapi-codegen/oapi-codegen/issues/1524
	EnableAuthScopesOnContext bool `yaml:"enable-auth-scopes-on-context,omitempty"`

	// SortHandlerRegistrations restores the historical behavior of registering
	// generated route handlers in sorted (lexicographic, by path then method)
	// order. By default handlers are registered in the order their paths are
	// declared in the spec, so that on routers which match in registration
	// order (e.g. Fiber, Gorilla/mux) overlapping paths can be disambiguated by
	// ordering them in the spec. Set this to true to opt out and go back to the
	// old sorted registration order.
	// Please see https://github.com/oapi-codegen/oapi-codegen/issues/1887
	SortHandlerRegistrations bool `yaml:"sort-handler-registrations,omitempty"`

	// OverlaysUseYamlJsonpath reads the targets of `output-options.overlay`
	// actions in the JSONPath dialect used by oapi-codegen before v2.9.0
	// (yaml-jsonpath), by translating them to RFC 9535. The setting applies
	// to the whole overlay: by default every target is read as RFC 9535
	// JSONPath, including targets that are valid in both dialects but mean
	// something else in each, such as `$.paths.*.*[?(!@.servers)]`; there
	// is no per-target detection. The translation covers the differences
	// found in practice, but is not an exact emulation; its known
	// limitations are documented in the internal/overlay/legacyjsonpath
	// package.
	// Please see https://github.com/oapi-codegen/oapi-codegen/issues/2502
	OverlaysUseYamlJsonpath bool `yaml:"overlays-use-yaml-jsonpath,omitempty"`

	// A parameter whose `content` is not JSON, or lists more than one media
	// type, is not decoded: it is passed along as the string it arrived as.
	// When such a parameter was declared under `components/parameters` and
	// used by `$ref`, its field in a `<Operation>Params` struct, and its
	// argument in a client or server method, used to be typed by the
	// component's name, declared as `type Note string`. Clients and servers
	// generated for such a parameter did not compile, as they assign a plain
	// string to it; only the models did. New behavior types those fields and
	// arguments as `string`, as it does for the same parameter declared
	// inline, and declares the component's type as an alias,
	// `type Note = string`, as it does for a parameter whose schema is a
	// string. Code that defines methods on the component's type, or relies
	// on it being distinct from `string`, no longer compiles.
	//
	// A parameter whose `content` is a JSON media type other than
	// `application/json`, such as `application/vnd.api+json`, was typed as
	// a `string` as well, although clients and servers encode and decode it
	// as JSON, so that the only value they could exchange was a JSON string.
	// New behavior types it by its schema, as it does for
	// `application/json`.
	//
	// Set OldParamTypeMapping to true for old behavior in both cases.
	// Please see https://github.com/oapi-codegen/oapi-codegen/issues/2731
	// and https://github.com/oapi-codegen/oapi-codegen/issues/2732
	OldParamTypeMapping bool `yaml:"old-param-type-mapping,omitempty"`
}

// The values of CompatibilityOptions.SchemaMergingBehavior.
const (
	SchemaMergingV1 = "v1"
	SchemaMergingV2 = "v2"
	SchemaMergingV3 = "v3"
)

// schemaMergingVersion returns the schema-merging-behavior these options
// select: the configured version, v1 for the deprecated OldMergeSchemas, and
// v2 when neither is set. Both Validate and Generate reject the options when
// it returns an error.
func (co CompatibilityOptions) schemaMergingVersion() (string, error) {
	switch co.SchemaMergingBehavior {
	case "":
		if co.OldMergeSchemas {
			return SchemaMergingV1, nil
		}
		return SchemaMergingV2, nil
	case SchemaMergingV1:
		return SchemaMergingV1, nil
	case SchemaMergingV2:
		if co.OldMergeSchemas {
			return "", fmt.Errorf("`old-merge-schemas: true` is an alias for `schema-merging-behavior: %s`, which conflicts with `schema-merging-behavior: %s`",
				SchemaMergingV1, co.SchemaMergingBehavior)
		}
		return SchemaMergingV2, nil
	case SchemaMergingV3:
		if co.OldMergeSchemas {
			return "", fmt.Errorf("`old-merge-schemas: true` is an alias for `schema-merging-behavior: %s`, which conflicts with `schema-merging-behavior: %s`",
				SchemaMergingV1, co.SchemaMergingBehavior)
		}
		if co.OldAllOfSiblingMerging {
			return "", fmt.Errorf("`old-allof-sibling-merging` applies only to `schema-merging-behavior` %s and %s",
				SchemaMergingV1, SchemaMergingV2)
		}
		return SchemaMergingV3, nil
	default:
		return "", fmt.Errorf("unknown `schema-merging-behavior` %q; valid values are %q, %q and %q",
			co.SchemaMergingBehavior, SchemaMergingV1, SchemaMergingV2, SchemaMergingV3)
	}
}

func (co CompatibilityOptions) Validate() map[string]string {
	if _, err := co.schemaMergingVersion(); err != nil {
		return map[string]string{"schema-merging-behavior": err.Error()}
	}
	return nil
}

// OutputOptions are used to modify the output code in some way.
type OutputOptions struct {
	// Whether to skip go imports on the generated code
	SkipFmt bool `yaml:"skip-fmt,omitempty"`
	// Whether to skip pruning unused components on the generated code
	SkipPrune bool `yaml:"skip-prune,omitempty"`
	// SkipChiUnimplementedStubs disables generation of the Unimplemented server stub,
	// which is currently only generated for Chi servers.
	SkipChiUnimplementedStubs bool `yaml:"skip-chi-unimplemented-stubs,omitempty"`
	// SkipEnumValidate disables the generation of the `Valid()` method on
	// enum types. By default each generated enum type includes a `Valid()
	// bool` method which returns true when the value matches one of the
	// defined constants; set this to true to suppress that method when it
	// conflicts with user-defined methods of the same name.
	SkipEnumValidate bool `yaml:"skip-enum-validate,omitempty"`
	// SkipEnumValues disables the generation of the `Values()` method on
	// enum types. By default each generated enum type includes a
	// `Values() []<EnumType>` method which returns a new slice containing
	// all defined constants, in the order the spec lists the enum's values;
	// set this to true to suppress that method when it conflicts with
	// user-defined methods of the same name.
	SkipEnumValues bool `yaml:"skip-enum-values,omitempty"`
	// SkipEnumViaOneOf disables detection of the OpenAPI 3.1 enum-via-oneOf
	// idiom: a schema with `type: string|integer` and `oneOf:` members that
	// each carry `const` + `title` will normally be emitted as a Go enum with
	// named constants. Set this to true to fall through to the standard union
	// generator instead.
	SkipEnumViaOneOf bool `yaml:"skip-enum-via-oneof,omitempty"`
	// SkipOpenEnumViaUnion disables detection of the open-enum idiom: an
	// `anyOf` or `oneOf` of exactly two inline members of the same primitive
	// type and format, neither of them nullable, one with an `enum` and one
	// without, which says "one of these known values, or any other value of
	// the type". Such a schema is normally emitted as the bare primitive
	// (`type Source = string`) with a constant of that primitive type for
	// each known value, and no `Valid()` or `Values()` method. Set this to
	// true to fall through to the standard union generator instead, which is
	// what every such schema generated before this detection was added.
	SkipOpenEnumViaUnion bool `yaml:"skip-open-enum-via-union,omitempty"`
	// LenientUnionAccessors makes a union's As* methods ignore the properties
	// a variant with `additionalProperties: false` doesn't declare, as they
	// do for any other variant. By default, with schema-merging-behavior v3,
	// such a variant's As* returns an error for a property that neither the
	// variant nor anything else in the union's object declares, so that data
	// of another variant isn't taken for it. The older values ignore this
	// option: their As* always ignore such properties.
	LenientUnionAccessors bool `yaml:"lenient-union-accessors,omitempty"`
	// Only include operations that have one of these tags. Ignored when empty.
	IncludeTags []string `yaml:"include-tags,omitempty"`
	// Exclude operations that have one of these tags. Ignored when empty.
	ExcludeTags []string `yaml:"exclude-tags,omitempty"`
	// Only include operations that have one of these operation-ids. Ignored when empty.
	IncludeOperationIDs []string `yaml:"include-operation-ids,omitempty"`
	// Exclude operations that have one of these operation-ids. Ignored when empty.
	ExcludeOperationIDs []string `yaml:"exclude-operation-ids,omitempty"`
	// Override built-in templates from user-provided files
	UserTemplates map[string]string `yaml:"user-templates,omitempty"`

	// Exclude from generation schemas with given names. Ignored when empty.
	ExcludeSchemas []string `yaml:"exclude-schemas,omitempty"`
	// The suffix used for responses types
	ResponseTypeSuffix string `yaml:"response-type-suffix,omitempty"`
	// Override the default generated client type with the value
	ClientTypeName string `yaml:"client-type-name,omitempty"`
	// AdditionalInitialisms is a list of additional initialisms to use when generating names.
	// NOTE that this has no effect unless the `name-normalizer` is set to `ToCamelCaseWithInitialisms`
	AdditionalInitialisms []string `yaml:"additional-initialisms,omitempty"`
	// StreamingContentTypes are regex patterns matched against response
	// Content-Type to decide when to generate a flush-per-chunk streaming
	// response path. User-provided patterns are merged with the defaults
	// (text/event-stream, application/jsonl, application/x-ndjson); invalid
	// regexes fail Validate().
	StreamingContentTypes []string `yaml:"streaming-content-types,omitempty"`
	// Whether to generate nullable type for nullable fields
	NullableType bool `yaml:"nullable-type,omitempty"`

	// DisableTypeAliasesForType allows defining which OpenAPI `type`s will explicitly not use type aliases
	// Currently supports:
	//   "array"
	DisableTypeAliasesForType []string `yaml:"disable-type-aliases-for-type"`

	// SkipResponseBodyGetters decides whether to generate getter methods for response bodies.
	SkipResponseBodyGetters bool `yaml:"skip-response-body-getters,omitempty"`

	// NameNormalizer is the method used to normalize Go names and types, for instance converting the text `MyApi` to `MyAPI`. Corresponds with the constants defined for `codegen.NameNormalizerFunction`
	NameNormalizer string `yaml:"name-normalizer,omitempty"`

	// Naming holds opt-in adjustments to how the name normalizer derives the
	// names of enum constants and struct fields, and whether it applies to
	// names the spec states itself.
	Naming NamingOptions `yaml:"naming,omitempty"`

	// Overlay defines configuration for the OpenAPI Overlay (https://github.com/OAI/Overlay-Specification) to manipulate the OpenAPI specification before generation. This allows modifying the specification without needing to apply changes directly to it, making it easier to keep it up-to-date.
	Overlay OutputOptionsOverlay `yaml:"overlay"`

	// EnableYamlTags adds YAML tags to generated structs, in addition to default JSON ones.
	// Superseded by StructTags: when a `yaml` entry is present in `struct-tags`, this flag
	// has no effect.
	EnableYamlTags bool `yaml:"yaml-tags,omitempty"`

	// StructTags configures which struct tags are generated on struct fields and how their
	// values are rendered. Each entry is a tag name plus a Go text/template evaluated
	// against the field (see StructTagInfo for the available variables). Entries are
	// merged by name on top of the defaults, so a `json` entry replaces the default json
	// template while new names add tags. Tags render in alphabetical order; a template
	// that renders to the empty string suppresses that tag on that field.
	StructTags StructTagsConfig `yaml:"struct-tags,omitempty"`

	// ClientResponseBytesFunction decides whether to enable the generation of a `Bytes()` method on response objects for `ClientWithResponses`
	ClientResponseBytesFunction bool `yaml:"client-response-bytes-function,omitempty"`

	// ClientResponseErrorOnUnexpectedResponse makes the `Parse...Response` functions of `ClientWithResponses` return `ErrOapiCodegenClientUnexpectedResponse`, together with the response, for a response which the spec does not declare for the operation: a status code it does not list, or a Content-Type other than the ones it lists for that status code.
	ClientResponseErrorOnUnexpectedResponse bool `yaml:"client-response-error-on-unexpected-response,omitempty"`

	// SkipClientResponseContentType disables the generation of a `ContentType()` method on response objects for `ClientWithResponses`, which is otherwise generated by default.
	SkipClientResponseContentType bool `yaml:"skip-client-response-content-type,omitempty"`

	// PreferSkipOptionalPointer allows defining at a global level whether to omit the pointer for a type to indicate that the field/type is optional.
	// This is the same as adding `x-go-type-skip-optional-pointer` to each field (manually, or using an OpenAPI Overlay)
	PreferSkipOptionalPointer bool `yaml:"prefer-skip-optional-pointer,omitempty"`

	// PreferSkipOptionalPointerWithOmitzero allows generating the `omitzero` JSON tag types that would have had an optional pointer.
	// This is the same as adding `x-omitzero` to each field (manually, or using an OpenAPI Overlay).
	// A field can set `x-omitzero: false` to disable the `omitzero` JSON tag.
	// NOTE that this must be used alongside `prefer-skip-optional-pointer`, otherwise makes no difference.
	PreferSkipOptionalPointerWithOmitzero bool `yaml:"prefer-skip-optional-pointer-with-omitzero,omitempty"`

	// PreferSkipOptionalPointerOnContainerTypes allows disabling the generation of an "optional pointer" for an optional field that is a container type (such as a slice or a map), which ends up requiring an additional, unnecessary, `... != nil` check
	PreferSkipOptionalPointerOnContainerTypes bool `yaml:"prefer-skip-optional-pointer-on-container-types,omitempty"`

	// ResolveTypeNameCollisions, when set to true, automatically renames
	// types that collide across different OpenAPI component sections
	// (schemas, parameters, requestBodies, responses, headers) by appending
	// a suffix based on the component section (e.g., "Parameter", "Response",
	// "RequestBody"). It also detects collisions between component types and
	// client response wrapper types (e.g., issue #1474). Without this, the
	// codegen will error on duplicate type names, requiring manual resolution
	// via x-go-name.
	//
	// It covers struct field names as well. Properties of one object whose
	// JSON names derive the same Go field name ("host-fqdn" and "host_fqdn"
	// are both "HostFqdn") are each renamed to that name and a short hash of
	// the JSON name, as in "HostFqdn_cea8c90". Every colliding property is
	// renamed, so that a field's name depends only on its own property and
	// stays put as the spec changes around it. A field named with x-go-name
	// is never renamed. Without this, such a collision is an error.
	//
	// The option is still named for type names, which is all it covered at
	// first, so that existing configurations keep working.
	ResolveTypeNameCollisions bool `yaml:"resolve-type-name-collisions,omitempty"`

	// GenerateTypesForAnonymousSchemas, when true, causes oapi-codegen to
	// emit a named Go type for every inline schema that would otherwise
	// generate as an anonymous `struct { ... }`. The type's name is derived
	// from the schema path (e.g. `GetRolesIdResponseBody_Data`). Default
	// false. Equivalent to adding `x-go-type-name` to every inline schema;
	// when both are present at the same site, `x-go-type-name` wins.
	//
	// The hoisted named types are declared by the same emission path that
	// `generate.models` controls. In a single-config setup, this flag is
	// only effective when `generate.models: true` is also set in the same
	// config — otherwise the generated client/server code will reference
	// type names that no emission path declares, and `go build` will fail.
	//
	// In a multi-config setup where one config emits `models` and a
	// sibling config emits a client or server framework into the same
	// Go package, the flag must be set consistently across all configs.
	// Mixing the flag (set in one config, omitted in the other) causes
	// references and declarations to disagree on whether to use the
	// hoisted name or the inline struct. The sibling config that does
	// not emit `models` will produce a warning at codegen time noting
	// that it does not declare the hoisted names; you can ignore the
	// warning when the sibling models config will declare them.
	//
	// See https://github.com/oapi-codegen/oapi-codegen/issues/1139
	GenerateTypesForAnonymousSchemas bool `yaml:"generate-types-for-anonymous-schemas,omitempty"`

	// TypeMapping allows customizing OpenAPI type/format to Go type mappings.
	// User-specified mappings are merged on top of the defaults.
	TypeMapping *TypeMapping `yaml:"type-mapping,omitempty"`

	// ContentTypes maps a short name to a list of regex patterns matched
	// against request/response media types. When a media type matches a
	// pattern, the short name is used as the tag in generated type names
	// (e.g. mapping `V1: ['^application/vnd\.mycompany\.v1\+json$']` produces
	// `FindPetsV1RequestBody` instead of the default name derived from the
	// media type), and models are generated for that media type even when it
	// isn't one of the built-in supported types. Wire-level handling
	// (marshaling, binding) is still derived from the media type itself, so
	// renaming e.g. `application/x-www-form-urlencoded` keeps form encoding.
	//
	// A key which ends in `+json` is the exception: the media types listed
	// under it are handled as JSON, e.g.
	// `AmzJSON+json: ['^application/x-amz-json-1\.1$']`. Such a media type
	// is typed by its schema, and encoded and decoded as JSON by clients and
	// servers, wherever it is used: in request bodies, in responses, and in
	// parameters with `content`. The marker is not part of the short name,
	// which is `AmzJSON` here. Without the marker a key only names types,
	// `JSON` included. `application/json` and every media type with a
	// `+json` suffix are JSON under any short name, or none.
	//
	// Typed fields on client response structs are only generated for media
	// types the client knows how to deserialize (JSON-like, YAML and XML).
	// Mapping any other media type (e.g. `CSV: ['^text/csv$']`) generates
	// models and named request bodies, but client responses for it expose
	// only the raw body.
	//
	// User entries are merged on top of the built-in defaults by key
	// replacement (pattern lists are not merged):
	//
	//   JSON:      ['^application/json$']
	//   Formdata:  ['^application/x-www-form-urlencoded$']
	//   Multipart: ['^multipart/']
	//   Text:      ['^text/plain$']
	//
	// An empty pattern list disables a key, so renaming a built-in means
	// adding the new key and emptying the old one, e.g.
	// `Form: ['^application/x-www-form-urlencoded$']` plus `Formdata: []` —
	// otherwise the media type matches under both short names, which is a
	// generation-time error. Media types that match no pattern keep the
	// remaining built-in behavior (vendored `+json` types get a name derived
	// from the media type; anything else is passed through untyped).
	// NOTE that mapping two media types that appear on the same request or
	// response to the same short name produces colliding type names; give
	// each a short name of its own.
	//
	// See https://github.com/oapi-codegen/oapi-codegen/blob/main/docs/content-types.md
	ContentTypes map[string][]string `yaml:"content-types,omitempty"`
}

func (oo OutputOptions) Validate() map[string]string {
	if NameNormalizerFunction(oo.NameNormalizer) != NameNormalizerFunctionToCamelCaseWithInitialisms && len(oo.AdditionalInitialisms) > 0 {
		return map[string]string{
			"additional-initialisms": "You have specified `additional-initialisms`, but the `name-normalizer` is not set to `ToCamelCaseWithInitialisms`. Please specify `name-normalizer: ToCamelCaseWithInitialisms` or remove the `additional-initialisms` configuration",
		}
	}

	if problems := oo.Naming.Validate(); problems != nil {
		return problems
	}

	if _, err := compileStreamingContentTypes(oo.StreamingContentTypes); err != nil {
		return map[string]string{
			"streaming-content-types": err.Error(),
		}
	}

	if _, err := compileContentTypeNameTags(oo.ContentTypes); err != nil {
		return map[string]string{
			"content-types": err.Error(),
		}
	}

	if _, err := newStructTagGenerator(defaultStructTagsConfig(oo.EnableYamlTags).Merge(oo.StructTags)); err != nil {
		return map[string]string{
			"struct-tags": err.Error(),
		}
	}

	return nil
}

// compileStreamingContentTypes returns the merged default + user-provided
// patterns compiled into regexes. The first compile error is returned
// including the offending pattern.
func compileStreamingContentTypes(user []string) ([]*regexp.Regexp, error) {
	all := make([]string, 0, len(defaultStreamingContentTypes)+len(user))
	all = append(all, defaultStreamingContentTypes...)
	all = append(all, user...)
	out := make([]*regexp.Regexp, 0, len(all))
	for _, p := range all {
		re, err := regexp.Compile(p)
		if err != nil {
			return nil, fmt.Errorf("invalid streaming-content-type pattern %q: %w", p, err)
		}
		out = append(out, re)
	}
	return out, nil
}

// contentTypeTagPattern constrains the short names usable as keys in
// output-options.content-types: they're spliced into Go type names, so they
// must be valid exported-identifier fragments.
var contentTypeTagPattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]*$`)

// defaultContentTypes is the built-in short name to media-type-pattern
// mapping. User entries in output-options.content-types are merged on top by
// key replacement: a user key with the same name replaces the whole default
// entry (patterns are not merged), and an empty pattern list disables a key.
//
// Vendored JSON media types (e.g. application/vnd.api+json) aren't listed
// here because their default tag is derived from the media type itself;
// they're handled as a fallback after this mapping. Likewise YAML/XML/HAL
// tags only apply to client response deserialization and stay out of this
// mapping so they don't cause request-body models to be generated by default.
func defaultContentTypes() map[string][]string {
	return map[string][]string{
		"JSON":      {`^application/json$`},
		"Formdata":  {`^application/x-www-form-urlencoded$`},
		"Multipart": {`^multipart/`},
		"Text":      {`^text/plain$`},
	}
}

// jsonContentTypeMarker, at the end of a key of output-options.content-types,
// says that the media types listed under that key are JSON (see
// isJSONMediaType): `Thing+json` names types with the short name `Thing`,
// and handles its media types as JSON. It reads like the +json suffix of a
// media type, and is no part of the short name.
//
// A key without it only names types, whatever the short name: a media type
// listed under `JSON` is not JSON for that.
const jsonContentTypeMarker = "+json"

// contentTypeNameTags resolves media types to the short name (tag) used in
// generated type names, from the defaults merged with
// output-options.content-types.
type contentTypeNameTags struct {
	tags     []string
	patterns [][]*regexp.Regexp
	// json holds, for each tag, whether the media types under it are JSON:
	// its key had the +json marker.
	json []bool
}

// compileContentTypeNameTags validates and compiles the defaults merged with
// the user's output-options.content-types mapping (user keys replace default
// keys wholesale). A key is a short name, or a short name and the +json
// marker. Tags are stored sorted so matching (and ambiguity reporting) is
// deterministic.
func compileContentTypeNameTags(user map[string][]string) (*contentTypeNameTags, error) {
	mapping := defaultContentTypes()
	marked := map[string]bool{}
	keyOf := map[string]string{}
	for _, key := range SortedMapKeys(user) {
		tag, isJSON := strings.CutSuffix(key, jsonContentTypeMarker)
		if other, found := keyOf[tag]; found {
			return nil, fmt.Errorf("content-types keys %q and %q are both the short name %q: keep one of them", other, key, tag)
		}
		keyOf[tag] = key
		mapping[tag] = user[key]
		marked[tag] = isJSON
	}

	m := &contentTypeNameTags{}
	tags := make([]string, 0, len(mapping))
	for tag := range mapping {
		tags = append(tags, tag)
	}
	sort.Strings(tags)
	for _, tag := range tags {
		if !contentTypeTagPattern.MatchString(tag) {
			return nil, fmt.Errorf("content-types short name %q is not usable in Go type names: it must match %s, and its key may end in %q to have its media types handled as JSON", tag, contentTypeTagPattern, jsonContentTypeMarker)
		}
		regexes := make([]*regexp.Regexp, 0, len(mapping[tag]))
		for _, pattern := range mapping[tag] {
			re, err := regexp.Compile(pattern)
			if err != nil {
				return nil, fmt.Errorf("invalid content-types pattern %q under %q: %w", pattern, tag, err)
			}
			regexes = append(regexes, re)
		}
		m.tags = append(m.tags, tag)
		m.patterns = append(m.patterns, regexes)
		m.json = append(m.json, marked[tag])
	}
	return m, nil
}

// defaultContentTypeNameTags is the compiled default mapping, used when
// Generate() hasn't populated globalState (e.g. helpers exercised directly
// in tests).
var defaultContentTypeNameTags = func() *contentTypeNameTags {
	m, err := compileContentTypeNameTags(nil)
	if err != nil {
		panic(fmt.Sprintf("compiling default content-types: %v", err))
	}
	return m
}()

// activeContentTypeNameTags returns the matcher for the current generation
// run, falling back to the compiled defaults.
func activeContentTypeNameTags() *contentTypeNameTags {
	if globalState.contentTypeNameTags != nil {
		return globalState.contentTypeNameTags
	}
	return defaultContentTypeNameTags
}

// TagFor returns the short name whose patterns match the given media type,
// or "" when no pattern matches (callers fall back to media-type-derived
// naming, or to untyped handling). Matching patterns under more than one
// short name is an error.
func (m *contentTypeNameTags) TagFor(contentType string) (string, error) {
	var matched []string
	for i, regexes := range m.patterns {
		for _, re := range regexes {
			if re.MatchString(contentType) {
				matched = append(matched, m.tags[i])
				break
			}
		}
	}
	switch len(matched) {
	case 0:
		return "", nil
	case 1:
		return matched[0], nil
	default:
		return "", fmt.Errorf("content type %q matches content-types patterns under multiple short names: %s", contentType, strings.Join(matched, ", "))
	}
}

// IsJSON reports whether the media type matches a pattern under a key with
// the +json marker.
func (m *contentTypeNameTags) IsJSON(contentType string) bool {
	for i := range m.tags {
		if !m.json[i] {
			continue
		}
		for _, re := range m.patterns[i] {
			if re.MatchString(contentType) {
				return true
			}
		}
	}
	return false
}

// isJSONMediaType reports whether values of the media type are JSON, which
// decides everything that depends on it: whether a body, a response or a
// parameter with `content` is typed by its schema, and whether it is
// encoded and decoded as JSON.
//
// A media type is JSON if it is application/json or has a +json suffix,
// such as application/vnd.api+json. It is also JSON if
// output-options.content-types lists it under a key with the +json marker,
// which is how to have a media type that does not look like JSON handled as
// JSON.
//
// Every such decision in this package goes through here, so that they
// cannot disagree: issue #2732 was the type of a parameter being decided by
// one rule and its decoding by another.
func isJSONMediaType(mediaType string) bool {
	return isJSONMediaTypeByName(mediaType) || activeContentTypeNameTags().IsJSON(mediaType)
}

// isJSONMediaTypeByName reports whether the media type is JSON by its name:
// application/json, or a +json suffix. Whether a media type is JSON is for
// isJSONMediaType to say. This is for what differs between one which says so
// itself and one which the configuration declares.
func isJSONMediaTypeByName(mediaType string) bool {
	return util.IsMediaTypeJson(mediaType)
}

type OutputOptionsOverlay struct {
	// Path is the path to the Overlay file. Action targets are RFC 9535
	// JSONPath expressions; set CompatibilityOptions.OverlaysUseYamlJsonpath
	// to read all of them in the dialect of earlier versions instead.
	Path string `yaml:"path"`

	// Strict defines whether the Overlay should be applied in a strict way, highlighting any actions that will not take any effect. This can, however, lead to more work when testing new actions in an Overlay, so can be turned off with this setting.
	// Defaults to true.
	Strict *bool `yaml:"strict,omitempty"`
}
