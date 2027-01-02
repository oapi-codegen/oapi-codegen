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
	"cmp"
	"fmt"
	"go/ast"
	"go/token"
	"hash/fnv"
	"maps"
	"mime"
	"slices"
	"strconv"
	"strings"
	"text/template"
	"unicode"

	"github.com/getkin/kin-openapi/openapi3"
)

type ParameterDefinition struct {
	// SpecName is the parameter's name as the spec has it, e.g. param_name.
	// Templates read ParamName instead.
	SpecName string
	In       string // Where the parameter is defined - path, header, cookie, query
	Required bool   // Is this a required parameter?
	Spec     *openapi3.Parameter
	Schema   Schema

	// Shared is true for a parameter declared at the path-item level, which
	// is inherited by every method on the path. Its helper types are declared
	// once for the path item rather than once per operation, so operation type
	// collection skips them (issue #2090).
	Shared bool
}

// ParamName returns the parameter's name for the templates, which write it
// between the double quotes of a string literal and in line comments: it is
// the contents of a string literal whose value is the name (see
// goStringContent). Go code that needs the name itself reads SpecName.
func (pd ParameterDefinition) ParamName() string {
	return goStringContent(pd.SpecName)
}

// TypeDef is here as an adapter after a large refactoring so that I don't
// have to update all the templates. It returns the type definition for a parameter,
// without the leading '*' for optional ones.
func (pd ParameterDefinition) TypeDef() string {
	typeDecl := pd.Schema.TypeDecl()
	return typeDecl
}

// RequiresNilCheck indicates whether the generated property should have a nil check performed on it before other checks.
// This should be used in templates when performing `nil` checks, but NOT when i.e. determining if there should be an optional pointer given to the type - in that case, use `HasOptionalPointer`
func (pd ParameterDefinition) RequiresNilCheck() bool {
	return pd.ZeroValueIsNil() || pd.HasOptionalPointer()
}

// ZeroValueIsNil is a helper function to determine if the given Go type used
// for this property has `nil` as its Go zero value. Slices (OpenAPI `array`)
// and maps (OpenAPI `object` with only `additionalProperties`, rendered as
// `map[K]V`) both satisfy this — templates use it to decide whether to emit a
// nil-check before reading the field.
func (pd ParameterDefinition) ZeroValueIsNil() bool {
	if pd.Schema.OAPISchema == nil {
		return false
	}

	if schemaPrimaryType(pd.Schema.OAPISchema.Type).Is("array") {
		return true
	}

	// `any` parameters (typeless schemas, bare `type: "null"`, and OpenAPI
	// 3.1 multi-type unions) have nil as their zero value. Without the nil
	// check the generated client would pass a nil interface to
	// StyleParamWithOptions, which panics reflecting on it.
	if pd.Schema.GoType == "any" {
		return true
	}

	return strings.HasPrefix(pd.Schema.GoType, "map[")
}

// JsonTag generates the struct tag annotation for a parameter field on a
// strict RequestObject struct. If Parameter Foo is marshaled to json as "foo",
// this will create the annotation 'json:"foo"'. Tags configured via
// output-options.struct-tags are rendered too (the legacy yaml-tags flag does
// not apply to these fields).
// It also includes any additional struct tags from x-oapi-codegen-extra-tags
// at the parameter or schema level (parameter-level takes precedence).
func (pd *ParameterDefinition) JsonTag() string {
	fieldTags := paramFieldTagGenerator().generateTagsMap(StructTagInfo{
		FieldName:  pd.SpecName,
		IsOptional: !pd.Required,
		OmitEmpty:  !pd.Required,
	})

	// Merge x-oapi-codegen-extra-tags from schema level first, then parameter level
	// so that parameter-level takes precedence.
	if pd.Spec != nil && pd.Spec.Schema != nil && pd.Spec.Schema.Value != nil {
		if extension, ok := pd.Spec.Schema.Value.Extensions[extPropExtraTags]; ok {
			if tags, err := extExtraTags(extension); err == nil {
				for k, v := range tags {
					fieldTags[k] = v
				}
			}
		}
	}
	if pd.Spec != nil {
		if extension, ok := pd.Spec.Extensions[extPropExtraTags]; ok {
			if tags, err := extExtraTags(extension); err == nil {
				for k, v := range tags {
					fieldTags[k] = v
				}
			}
		}
	}

	return structTag(fieldTags)
}

func (pd *ParameterDefinition) IsJson() bool {
	p := pd.Spec
	if len(p.Content) == 1 {
		for k := range p.Content {
			if isJSONMediaType(k) {
				return true
			}
		}
	}
	return false
}

func (pd *ParameterDefinition) IsPassThrough() bool {
	return isPassThroughParameter(pd.Spec)
}

func (pd *ParameterDefinition) IsStyled() bool {
	p := pd.Spec
	return p.Schema != nil
}

// IsRepeatableHeader reports whether this is a header parameter that may
// arrive on several header lines: one whose schema is an array. The lines of
// a header carry one list, the same as a single line with commas between its
// members (RFC 9110, section 5.3), and commas are also what separates the
// members of an array in a header, so the generated server joins the lines
// before it binds them. Every other header parameter has to arrive on exactly
// one line.
func (pd *ParameterDefinition) IsRepeatableHeader() bool {
	return pd.In == "header" && pd.IsStyled() && pd.SchemaType() == "array"
}

// Style returns the parameter's serialization style for the templates, as
// the contents of a string literal (see goStringContent).
func (pd *ParameterDefinition) Style() string {
	style := pd.Spec.Style
	if style == "" {
		in := pd.Spec.In
		switch in {
		case "path", "header":
			return "simple"
		case "query", "cookie":
			return "form"
		default:
			panic("unknown parameter format")
		}
	}
	return goStringContent(style)
}

func (pd *ParameterDefinition) Explode() bool {
	if pd.Spec.Explode == nil {
		in := pd.Spec.In
		switch in {
		case "path", "header":
			return false
		case "query", "cookie":
			return true
		default:
			panic("unknown parameter format")
		}
	}
	return *pd.Spec.Explode
}

// SchemaType returns the single OpenAPI type of this parameter's schema
// (e.g. "string", "integer") with the OpenAPI 3.1 "null" nullability marker
// stripped, or empty string when the schema declares no type or a
// multi-type union (unions are carried by SchemaTypes instead). Like
// SchemaFormat, it is for the templates, which write it between the double
// quotes of a string literal (see goStringContent).
func (pd *ParameterDefinition) SchemaType() string {
	if pd.Spec.Schema != nil && pd.Spec.Schema.Value != nil && pd.Spec.Schema.Value.Type != nil {
		t := schemaPrimaryType(pd.Spec.Schema.Value.Type)
		if s := t.Slice(); len(s) == 1 {
			return goStringContent(s[0])
		}
	}
	return ""
}

// SchemaTypes returns the members of this parameter's OpenAPI 3.1
// multi-type union (e.g. ["string", "integer"]) with the "null" nullability
// marker stripped, or nil when the schema declares at most one non-null
// type. Non-nil only for genuine unions, where the generated bind call
// passes the list to the runtime (Types option, runtime v1.7.0+) so the
// value can bind into the parameter's `any` destination.
func (pd *ParameterDefinition) SchemaTypes() []string {
	if pd.Spec.Schema == nil || pd.Spec.Schema.Value == nil {
		return nil
	}
	return schemaUnionTypes(pd.Spec.Schema.Value.Type)
}

// SchemaFormat returns the OpenAPI format string for this parameter's schema (e.g. "byte", "date-time"),
// or empty string if unavailable.
func (pd *ParameterDefinition) SchemaFormat() string {
	if pd.Spec.Schema != nil && pd.Spec.Schema.Value != nil {
		return goStringContent(pd.Spec.Schema.Value.Format)
	}
	return ""
}

// SanitizedParamName returns the parameter name sanitized to be a valid Go
// identifier. This is needed for routers like net/http's ServeMux where path
// wildcards (e.g. {name}) must be valid Go identifiers. For the original
// OpenAPI parameter name (e.g. for error messages or JSON tags), use ParamName.
func (pd ParameterDefinition) SanitizedParamName() string {
	return SanitizeGoIdentifier(pd.SpecName)
}

// reservedVariableNames are the names a path parameter cannot have in the
// generated functions it is an argument or a variable of, since the templates
// use them there: as a package, or as an argument or a variable of their own.
var reservedVariableNames = map[string]struct{}{
	// Predeclared, but not known to IsPredeclaredGoIdentifier.
	"any": {},

	// Packages.
	"binding":   {},
	"bytes":     {},
	"chi":       {},
	"context":   {},
	"echo":      {},
	"errors":    {},
	"fiber":     {},
	"fmt":       {},
	"gin":       {},
	"http":      {},
	"io":        {},
	"iris":      {},
	"mime":      {},
	"multipart": {},
	"mux":       {},
	"runtime":   {},
	"strings":   {},
	"time":      {},
	"url":       {},

	// Arguments, receivers and variables.
	"body":            {},
	"bodyReader":      {},
	"bodyStr":         {},
	"buf":             {},
	"c":               {},
	"contentType":     {},
	"ctx":             {},
	"data":            {},
	"decErr":          {},
	"err":             {},
	"handler":         {},
	"headers":         {},
	"operationPath":   {},
	"paramValue":      {},
	"params":          {},
	"plainValue":      {},
	"query":           {},
	"queryURL":        {},
	"r":               {},
	"req":             {},
	"reqEditors":      {},
	"request":         {},
	"response":        {},
	"rsp":             {},
	"server":          {},
	"serverURL":       {},
	"sh":              {},
	"siw":             {},
	"structuredValue": {},
	"w":               {},
}

// isReservedVariableName returns whether the generated functions already use
// the given name, so that a path parameter needs another one.
func isReservedVariableName(name string) bool {
	if _, reserved := reservedVariableNames[name]; reserved {
		return true
	}
	// The client numbers its variables: pathParam0, pathParamBuf0.
	return strings.HasPrefix(name, "pathParam")
}

// GoVariableName is the name of the parameter as an argument or a variable of a
// generated function. It gets a "p" before it if it is a word of Go or if the
// function already uses that name.
func (pd ParameterDefinition) GoVariableName() string {
	name := LowercaseFirstCharacters(pd.GoName())
	if IsGoKeyword(name) || IsPredeclaredGoIdentifier(name) || isReservedVariableName(name) {
		name = "p" + UppercaseFirstCharacter(name)
	}
	if unicode.IsNumber([]rune(name)[0]) {
		name = "n" + name
	}
	return name
}

// GoName is the Go name of the parameter, and the only place that name is
// made: everything that declares or refers to the parameter takes it from
// here.
//
// A query, header or cookie parameter is a field of the operation's
// parameters struct, so it is named as a struct field. A path parameter is a
// function argument, and a field only of the strict server's request object;
// it does not take part in the naming of struct fields, which could otherwise
// turn it into an argument the generated functions already have, such as ctx.
func (pd ParameterDefinition) GoName() string {
	if pd.In != "path" {
		return goFieldName(pd.SpecName, pd.Spec.Extensions)
	}

	goName := pd.SpecName
	if extension, ok := pd.Spec.Extensions[extGoName]; ok {
		if extGoFieldName, err := extParseGoFieldName(extension); err == nil {
			// Kept as it is only when it is an identifier.
			if explicitNamesVerbatim() && token.IsIdentifier(extGoFieldName) {
				return extGoFieldName
			}
			goName = extGoFieldName
		}
	}
	return SchemaNameToTypeName(goName)
}

// Deprecated: Use HasOptionalPointer, as it is clearer what the intent is.
func (pd ParameterDefinition) IndirectOptional() bool {
	return !pd.Required && !pd.Schema.SkipOptionalPointer
}

// HasOptionalPointer indicates whether the generated property has an optional pointer associated with it.
// This takes into account the `x-go-type-skip-optional-pointer` extension, allowing a parameter definition to control whether the pointer should be skipped.
func (pd ParameterDefinition) HasOptionalPointer() bool {
	return !pd.Required && !pd.Schema.SkipOptionalPointer
}

type ParameterDefinitions []ParameterDefinition

func (p ParameterDefinitions) FindByName(name string) *ParameterDefinition {
	for _, param := range p {
		if param.SpecName == name {
			return &param
		}
	}
	return nil
}

// DescribeParameters walks the given parameters dictionary, and generates the above
// descriptors into a flat list. This makes it a lot easier to traverse the
// data in the template engine.
func DescribeParameters(params openapi3.Parameters, path []string) ([]ParameterDefinition, error) {
	return describeParameters(params, path, false)
}

// describeParameters is DescribeParameters for operation parameters (shared
// false) and for parameters shared by a whole path item (shared true), whose
// path carries no operation name.
func describeParameters(params openapi3.Parameters, path []string, shared bool) ([]ParameterDefinition, error) {
	outParams := make([]ParameterDefinition, 0, len(params))
	for _, paramOrRef := range params {
		param := paramOrRef.Value

		paramPath := append(slices.Clone(path), param.Name)
		goType, err := paramToGoType(param, paramPath)
		if err != nil {
			return nil, fmt.Errorf("error generating type for param (%s): %s",
				param.Name, err)
		}

		// An inline oneOf/anyOf parameter is a union struct whose only field
		// is unexported, so left anonymous it could be neither named nor
		// built outside the generated package (issue #2560). Name it the way
		// its members already are, <Op>Params<Name> next to
		// <Op>Params<Name>0, so it gets the union's methods. A parameter
		// shared by a path item has no operation name to start from, so its
		// members are just <Name>0; the union is <Name>Param, since a bare
		// <Name> such as Id is likely to be a schema's name too.
		if len(goType.UnionElements) > 0 && goType.RefType == "" && !IsGoTypeReference(paramOrRef.Ref) {
			typeName := SchemaNameToTypeName(PathToTypeName(slices.Clone(paramPath)))
			if shared {
				typeName += "Param"
			}
			goType.AdditionalTypes = append(goType.AdditionalTypes, TypeDefinition{
				TypeName: typeName,
				JsonName: strings.Join(paramPath, "."),
				Schema:   goType,
			})
			goType.RefType = typeName
		}

		pd := ParameterDefinition{
			SpecName: param.Name,
			In:       param.In,
			Required: param.Required,
			Spec:     param,
			Schema:   goType,
		}

		// A parameter-level `x-go-type-skip-optional-pointer` overrides the
		// schema-level setting. `GenStructFromSchema` applies the same override
		// when rendering the params struct; without mirroring it here, the
		// client/server templates disagree with the struct definition and emit
		// a dereference (`*params.Field`) on a field declared without a pointer.
		if extension, ok := param.Extensions[extPropGoTypeSkipOptionalPointer]; ok {
			if skipOptionalPointer, err := extParsePropGoTypeSkipOptionalPointer(extension); err == nil {
				pd.Schema.SkipOptionalPointer = skipOptionalPointer
			}
		}

		// If this is a reference to a predefined type, simply use the reference
		// name as the type. $ref: "#/components/schemas/custom_type" becomes
		// "CustomType".
		//
		// A pass-through parameter (non-JSON content) is read as a plain string
		// from the request, so it keeps the string type the templates assign
		// from. Naming it after the component made the generated server assign
		// a string to the named type and the client pass the named type where a
		// string is expected, so it did not compile (issue #2731).
		// compatibility.old-param-type-mapping names it after the component
		// all the same, for those who generate only the models.
		keepString := isPassThroughParameter(param) && !globalState.options.Compatibility.OldParamTypeMapping
		if IsGoTypeReference(paramOrRef.Ref) && !keepString {
			// A parameter of this spec's components is named as the model
			// pass declared it, which is not always the name in the `$ref`:
			// an entry that is itself a `$ref` to another entry is declared
			// as that entry (issue #2772).
			goType, err := componentParameterRefTypeName(paramOrRef)
			if err == nil && goType == "" {
				goType, err = RefPathToGoType(paramOrRef.Ref)
			}
			if err != nil {
				return nil, fmt.Errorf("error dereferencing (%s) for param (%s): %s",
					paramOrRef.Ref, param.Name, err)
			}
			pd.Schema.GoType = goType
		}
		outParams = append(outParams, pd)
	}
	return outParams, nil
}

// isPassThroughParameter reports whether the parameter is read as an opaque
// string rather than decoded: its `content` is not JSON, or it lists more
// than one media type, in which case there is no telling which to decode.
func isPassThroughParameter(param *openapi3.Parameter) bool {
	if param == nil {
		return false
	}
	if len(param.Content) > 1 {
		return true
	}
	for mediaType := range param.Content {
		return !isJSONMediaType(mediaType)
	}
	return false
}

// paramNeedsHoisting reports whether a parameter's schema produces a named
// helper type — an anyOf/oneOf union member, an inline object, etc. — as
// opposed to a bare primitive. Only such parameters can cause the redeclaration
// collision fixed for issue #2090, so only they participate in collision
// detection. The check is exact: it describes the parameter and asks whether it
// hoisted anything, rather than second-guessing which schema shapes hoist.
func paramNeedsHoisting(paramRef *openapi3.ParameterRef) (bool, error) {
	if paramRef == nil || paramRef.Value == nil {
		return false, nil
	}
	described, err := DescribeParameters(openapi3.Parameters{paramRef}, nil)
	if err != nil {
		return false, err
	}
	for _, pd := range described {
		if len(pd.Schema.AdditionalTypes) > 0 {
			return true, nil
		}
	}
	return false, nil
}

// sharedParamScope is one path item whose path-item-level parameters are shared
// by every method on it. hashKey is a string unique to the scope, hashed to
// disambiguate colliding names; source is a human-readable identifier for the
// scope used in generated doc comments.
type sharedParamScope struct {
	item    *openapi3.PathItem
	hashKey string
	source  string
}

// enumerateSharedParamScopes returns every path item in the spec that can
// declare path-item-level (shared) parameters: regular paths, webhooks, and
// callback path items. All three share the one global Go type namespace, so
// they must be considered together when detecting and resolving collisions.
func enumerateSharedParamScopes(swagger *openapi3.T) []sharedParamScope {
	var scopes []sharedParamScope

	if swagger.Paths != nil {
		for _, requestPath := range SortedMapKeys(swagger.Paths.Map()) {
			item := swagger.Paths.Value(requestPath)
			if item != nil {
				scopes = append(scopes, sharedParamScope{item: item, hashKey: requestPath, source: requestPath})
			}
		}
	}
	for _, webhookName := range SortedMapKeys(swagger.Webhooks) {
		if item := swagger.Webhooks[webhookName]; item != nil {
			scopes = append(scopes, sharedParamScope{item: item, hashKey: "webhook:" + webhookName, source: "webhook " + webhookName})
		}
	}
	if swagger.Paths != nil {
		for _, requestPath := range SortedMapKeys(swagger.Paths.Map()) {
			pathItem := swagger.Paths.Value(requestPath)
			if pathItem == nil {
				continue
			}
			for _, parentMethod := range SortedMapKeys(pathItem.Operations()) {
				parentOp := pathItem.Operations()[parentMethod]
				for _, cbName := range SortedMapKeys(parentOp.Callbacks) {
					cbRef := parentOp.Callbacks[cbName]
					if cbRef == nil || cbRef.Value == nil {
						continue
					}
					cb := cbRef.Value
					cbKeys := append([]string(nil), cb.Keys()...)
					slices.Sort(cbKeys)
					for _, urlExpr := range cbKeys {
						if item := cb.Value(urlExpr); item != nil {
							scopes = append(scopes, sharedParamScope{
								item:    item,
								hashKey: "callback:" + requestPath + ":" + parentMethod + ":" + cbName + ":" + urlExpr,
								source:  "callback " + cbName + " " + urlExpr,
							})
						}
					}
				}
			}
		}
	}
	return scopes
}

// resolveSharedParameters is the pre-pass for shared (path-item-level)
// parameter naming (issue #2090). It describes each scope's shared parameters
// once and returns them keyed by path item, ready for the operation loops to
// attach.
//
// A shared parameter's helper types are declared once for its path item, so
// two methods on the same path never collide. Names still collide *across*
// path items, though — the same `{id}` reused by sibling paths is the common
// case — so a helper-type name produced by more than one scope is disambiguated
// by prefixing every colliding scope's parameters with a short, stable hash of
// the scope (git-style: extended to the full hash only if two scopes' short
// hashes clash). A parameter that doesn't collide keeps its historical
// undecorated name, so existing generated code is unaffected.
func resolveSharedParameters(swagger *openapi3.T) (map[*openapi3.PathItem][]ParameterDefinition, error) {
	scopes := enumerateSharedParamScopes(swagger)

	// Count, per shared-parameter name, how many scopes hoist a helper type
	// under it. A name produced by two or more scopes collides.
	nameCounts := map[string]int{}
	for _, scope := range scopes {
		if len(scope.item.Operations()) == 0 {
			continue
		}
		for _, paramRef := range scope.item.Parameters {
			hoists, err := paramNeedsHoisting(paramRef)
			if err != nil {
				return nil, err
			}
			if hoists {
				nameCounts[paramRef.Value.Name]++
			}
		}
	}
	colliding := map[string]bool{}
	for name, n := range nameCounts {
		if n >= 2 {
			colliding[name] = true
		}
	}

	// Assign a disambiguating token to every scope that carries a colliding
	// parameter. Tokens are hashes of the scope key; a short prefix is used
	// unless two scopes' short prefixes clash, in which case both fall back to
	// the full hash.
	tokenScopeKeys := map[*openapi3.PathItem]string{}
	var needToken []string
	for _, scope := range scopes {
		if len(scope.item.Operations()) == 0 {
			continue
		}
		for _, paramRef := range scope.item.Parameters {
			if paramRef.Value != nil && colliding[paramRef.Value.Name] {
				tokenScopeKeys[scope.item] = scope.hashKey
				needToken = append(needToken, scope.hashKey)
				break
			}
		}
	}
	tokens := assignScopeTokens(needToken)

	result := map[*openapi3.PathItem][]ParameterDefinition{}
	for _, scope := range scopes {
		if _, done := result[scope.item]; done {
			continue
		}
		token := ""
		if key, ok := tokenScopeKeys[scope.item]; ok {
			token = tokens[key]
		}
		described, err := describeSharedParameters(scope.item.Parameters, scope.source, token, colliding)
		if err != nil {
			return nil, err
		}
		markShared(described)
		result[scope.item] = described
	}
	return result, nil
}

// assignScopeTokens maps each scope key to a stable identifier token derived
// from an FNV hash of the key. It uses a short prefix of the hash, extending
// any keys whose short prefixes collide to the full hash (git-style). The
// tokens are lowercase so they camel-case cleanly when threaded through type
// naming (e.g. "a1b2c3d" becomes the "A1b2c3d" prefix of "A1b2c3dId0").
func assignScopeTokens(keys []string) map[string]string {
	const shortLen = 7
	full := map[string]string{}
	short := map[string]string{}
	for _, key := range keys {
		h := fnv.New64a()
		_, _ = h.Write([]byte(key))
		sum := fmt.Sprintf("h%x", h.Sum64())
		full[key] = sum
		short[key] = sum[:min(shortLen+1, len(sum))]
	}
	shortCounts := map[string]int{}
	for _, key := range keys {
		shortCounts[short[key]]++
	}
	tokens := map[string]string{}
	for _, key := range keys {
		if shortCounts[short[key]] > 1 {
			tokens[key] = full[key]
		} else {
			tokens[key] = short[key]
		}
	}
	return tokens
}

// describeSharedParameters describes a scope's shared parameters once. A
// parameter whose name collides across scopes is prefixed with the scope's
// disambiguating token so its helper types are uniquely named; a parameter
// that does not collide keeps its historical undecorated name (issue #2090).
// For the disambiguated types, a doc comment is set explaining the otherwise
// opaque hash prefix and pointing back to the source path.
func describeSharedParameters(params openapi3.Parameters, source, token string, colliding map[string]bool) ([]ParameterDefinition, error) {
	out := make([]ParameterDefinition, 0, len(params))
	for _, paramRef := range params {
		collides := token != "" && paramRef.Value != nil && colliding[paramRef.Value.Name]
		var path []string
		if collides {
			path = []string{token}
		}
		described, err := describeParameters(openapi3.Parameters{paramRef}, path, true)
		if err != nil {
			return nil, err
		}
		if collides {
			for i := range described {
				for j := range described[i].Schema.AdditionalTypes {
					td := &described[i].Schema.AdditionalTypes[j]
					td.Comment = fmt.Sprintf(
						"// %s is a helper type for the shared %q parameter of %q, prefixed with a per-path hash to disambiguate it from the same-named parameter on another path.",
						td.TypeName, paramRef.Value.Name, source)
				}
			}
		}
		out = append(out, described...)
	}
	return out, nil
}

// markShared flags every parameter as shared at the path-item level, so its
// helper types are declared once for the path item rather than once per
// operation (issue #2090).
func markShared(params []ParameterDefinition) {
	for i := range params {
		params[i].Shared = true
	}
}

// sharedParameterTypeDefs returns the helper TypeDefinitions produced by
// path-item-level parameters. These are emitted once for the path item
// (attributed to its first operation) instead of once per operation.
func sharedParameterTypeDefs(sharedParams []ParameterDefinition) []TypeDefinition {
	var typeDefs []TypeDefinition
	for _, param := range sharedParams {
		typeDefs = append(typeDefs, param.Schema.AdditionalTypes...)
	}
	return typeDefs
}

type SecurityDefinition struct {
	ProviderName string
	Scopes       []string
}

func DescribeSecurityDefinition(securityRequirements openapi3.SecurityRequirements) []SecurityDefinition {
	outDefs := make([]SecurityDefinition, 0)

	for _, sr := range securityRequirements {
		if len(sr) == 0 {
			return nil
		}
		for _, k := range SortedMapKeys(sr) {
			v := sr[k]
			outDefs = append(outDefs, SecurityDefinition{ProviderName: k, Scopes: v})
		}
	}

	return outDefs
}

// filterOutUndefinedSecuritySchemes drops any SecurityDefinition whose ProviderName
// is not present in defined. A `security` requirement that references an
// unknown scheme would otherwise produce a constant declaration and middleware
// references against a context-key type that is never emitted (the type is
// only generated for entries in components/securitySchemes).
func filterOutUndefinedSecuritySchemes(defs []SecurityDefinition, defined map[string]struct{}) []SecurityDefinition {
	out := make([]SecurityDefinition, 0, len(defs))
	for _, d := range defs {
		if _, ok := defined[d.ProviderName]; ok {
			out = append(out, d)
		}
	}
	return out
}

// OperationDefinition describes an Operation
type OperationDefinition struct {
	// OperationId is the `operationId` field from the OpenAPI Specification, after going through a `nameNormalizer`, and will be used to generate function names
	OperationId string
	// SpecOperationId is the raw `operationId` value as it appears in the OpenAPI spec, before normalization to a Go identifier. Empty when the spec didn't supply one (in which case the codegen-generated ID is the only available identifier and is exposed via OperationId).
	SpecOperationId string

	PathParams          []ParameterDefinition // Parameters in the path, eg, /path/:param
	HeaderParams        []ParameterDefinition // Parameters in HTTP headers
	QueryParams         []ParameterDefinition // Parameters in the query, /path?param
	CookieParams        []ParameterDefinition // Parameters in cookies
	TypeDefinitions     []TypeDefinition      // These are all the types we need to define for this operation
	SecurityDefinitions []SecurityDefinition  // These are the security providers
	BodyRequired        bool
	Bodies              []RequestBodyDefinition // The list of bodies for which to generate handlers.
	Responses           []ResponseDefinition    // The list of responses that can be accepted by handlers.
	Summary             string                  // Summary string from Swagger, used to generate a comment
	Method              string                  // GET, POST, DELETE, etc.
	Path                string                  // The Swagger path for the operation, like /resource/{id}
	// SpecOrder is the source line on which this operation's path is
	// declared in the spec, used to register routes in the order the paths
	// appear in the spec rather than sorted (issue #1887). Zero when the
	// source location is unavailable (e.g. a programmatically-built spec),
	// in which case route registration falls back to the default order.
	SpecOrder   int
	Spec        *openapi3.Operation
	IsAlias     bool   // True when this path is a $ref alias of another path item
	AliasTarget string // When IsAlias is true, this is the OperationId of the canonical operation (for route registration to reference the correct wrapper)
	PathItemRef string // The path item's $ref (if any); used to qualify externally-loaded schemas referenced from this operation's responses

	// IsWebhook is true when this OperationDefinition was sourced from
	// spec.Webhooks (OpenAPI 3.1+). Webhook operations have no path
	// template; the target URL is supplied per-call by the initiator.
	IsWebhook bool
	// WebhookName is the spec.Webhooks map key when IsWebhook is true.
	WebhookName string

	// IsCallback is true when this OperationDefinition was sourced from
	// a parent operation's `callbacks:` block (OpenAPI 3.0+). Callback
	// operations have no path template at codegen time; the target URL
	// is the runtime callback URL discovered via the spec's callback
	// expression (typically a field on the parent operation's request
	// body) and is supplied per-call by the initiator.
	IsCallback bool
	// CallbackName is the parent operation's `callbacks:` map key
	// (e.g. "treePlanted") when IsCallback is true.
	CallbackName string
}

// HandlerName returns the OperationId to use when referencing the server-side
// wrapper function. For alias operations this is the canonical operation's ID,
// since the alias doesn't generate its own wrapper.
func (o *OperationDefinition) HandlerName() string {
	if o.IsAlias {
		return o.AliasTarget
	}
	return o.OperationId
}

// MiddlewareKey returns the identifier to use as the key in per-operation
// middleware maps. The raw spec OperationId is preferred so map keys mirror
// the OpenAPI spec verbatim; falls back to the normalized OperationId when
// the spec didn't supply one.
func (o *OperationDefinition) MiddlewareKey() string {
	if o.SpecOperationId != "" {
		return o.SpecOperationId
	}
	return o.OperationId
}

// SourceName returns WebhookName when IsWebhook, CallbackName when
// IsCallback, or empty otherwise. Templates use this to label the
// emitted handler uniformly without branching on which kind of source
// the operation came from.
//
// The templates write it in line comments, so it is returned as text for
// one (see goCommentText).
func (o OperationDefinition) SourceName() string {
	if o.IsWebhook {
		return goCommentText(o.WebhookName)
	}
	if o.IsCallback {
		return goCommentText(o.CallbackName)
	}
	return ""
}

// ReceiverTemplateData is the input to the per-framework webhook /
// callback receiver template. Prefix selects between "Webhook" and
// "Callback" (and the lowercase form for prose), so a single template
// per framework handles both kinds.
type ReceiverTemplateData struct {
	Prefix      string // "Webhook" or "Callback"
	PrefixLower string // lowercase form of Prefix, for prose
	// CtxType is the framework context type as it appears in the handler
	// signature: "echo.Context" vs "*echo.Context" for echo v4/v5, and
	// "*fiber.Ctx" vs "fiber.Ctx" for fiber v2/v3. Only the echo and fiber
	// receiver templates read it; the other frameworks' templates embed
	// their fixed context type directly and leave this empty.
	CtxType    string
	Operations []OperationDefinition
}

// NewReceiverTemplateData builds the template input for the given
// prefix ("Webhook" or "Callback") and operation list.
func NewReceiverTemplateData(prefix string, ops []OperationDefinition) ReceiverTemplateData {
	return ReceiverTemplateData{
		Prefix:      prefix,
		PrefixLower: strings.ToLower(prefix),
		Operations:  ops,
	}
}

// InitiatorTemplateData is the input to the shared webhook / callback
// initiator template. Prefix selects between "Webhook" and "Callback"
// (and the lowercase form for prose), so a single template handles both
// the OpenAPI 3.1 webhook and OpenAPI callback client-side initiators.
type InitiatorTemplateData struct {
	Prefix      string // "Webhook" or "Callback"
	PrefixLower string // lowercase form of Prefix, for prose
	Operations  []OperationDefinition
}

// NewInitiatorTemplateData builds the template input for the given
// prefix ("Webhook" or "Callback") and operation list.
//
// Initiator operations must not carry path parameters: the initiator
// takes an opaque targetURL per call, so there is no route template to
// substitute into, and the generated request builders accept no path
// arguments while the initiator methods would forward them (producing
// uncompilable code). Webhook/CallbackOperationDefinitions reject
// in:path parameters at extraction time; this check is defense in depth
// for direct callers of the exported API.
func NewInitiatorTemplateData(prefix string, ops []OperationDefinition) (InitiatorTemplateData, error) {
	for _, op := range ops {
		if len(op.PathParams) > 0 {
			return InitiatorTemplateData{}, fmt.Errorf("%s operation %s has path parameters, which are not supported for %s initiators",
				strings.ToLower(prefix), op.OperationId, strings.ToLower(prefix))
		}
	}
	return InitiatorTemplateData{
		Prefix:      prefix,
		PrefixLower: strings.ToLower(prefix),
		Operations:  ops,
	}, nil
}

// EchoRegisterTemplateData is the input to the shared echo route-
// registration template. RouteReturnType selects between echo v4's
// "*echo.Route" and echo v5's "echo.RouteInfo" in the EchoRouter
// interface method signatures -- the only difference between the two
// echo versions' registration code.
type EchoRegisterTemplateData struct {
	RouteReturnType string
	Operations      []OperationDefinition
}

// Params returns the list of all parameters except Path parameters. Path parameters
// are handled differently from the rest, since they're mandatory.
func (o *OperationDefinition) Params() []ParameterDefinition {
	result := append(o.QueryParams, o.HeaderParams...)
	result = append(result, o.CookieParams...)
	return result
}

// AllParams returns all parameters
func (o *OperationDefinition) AllParams() []ParameterDefinition {
	result := append(o.QueryParams, o.HeaderParams...)
	result = append(result, o.CookieParams...)
	result = append(result, o.PathParams...)
	return result
}

// If we have parameters other than path parameters, they're bundled into an
// object. Returns true if we have any of those. This is used from the template
// engine.
func (o *OperationDefinition) RequiresParamObject() bool {
	return len(o.Params()) > 0
}

// HasStyledQueryParams reports whether any query parameter is described by a
// schema and a style, so that the query string has to be parsed to bind it.
// Parameters described by content are read from the request by name.
func (o *OperationDefinition) HasStyledQueryParams() bool {
	return slices.ContainsFunc(o.QueryParams, func(p ParameterDefinition) bool {
		return p.IsStyled()
	})
}

// HasBody is called by the template engine to determine whether to generate body
// marshaling code on the client. This is true for all body types, whether
// we generate types for them.
func (o *OperationDefinition) HasBody() bool {
	return o.Spec.RequestBody != nil
}

// SummaryAsComment returns the Operations summary as a Godoc-style multi line comment
func (o *OperationDefinition) SummaryAsComment(prefix string) string {
	if o.Summary == "" {
		return ""
	}
	parts := strings.Split(normalizeWhitespace(o.Summary), "\n")
	for i, p := range parts {
		if i == 0 && prefix != "" {
			parts[i] = "// " + prefix + " " + p
		} else {
			parts[i] = "// " + p
		}
	}
	return strings.Join(parts, "\n")
}

// prepareDescriptionLines normalises description for inclusion in a Godoc comment, and:
//
//  1. Returns nil when the description is the same as the summary
//  1. Ensures a single-line description includes a trailing `.`, which prevents
//     gofmt from promoting this to an "old-style" header
func prepareDescriptionLines(summary, description string) []string {
	description = normalizeWhitespace(description)
	if description == "" {
		return nil
	}
	if description == normalizeWhitespace(summary) {
		return nil
	}
	lines := strings.Split(description, "\n")
	if len(lines) == 1 && !strings.ContainsAny(lines[0], ".,;:!?") {
		lines[0] += "."
	}
	return lines
}

// GenerateFunctionComment returns a full Godoc-style multi-line comment with:
// - the Summary, if present, as the first line of the comment
// - if not present, an indication of the HTTP call this corresponds with
// - the Description, if present
// - whether this function takes a body and a content type
//
// Takes originalFunctionName (the OperationId or the function name being generated for this Operation), a suffix (if necessary) and whether this is being generated for ClientInterface or ClientWithResponsesInterface
func (o OperationDefinition) GenerateFunctionComment(originalFunctionName string, functionSuffix string, isFunctionWithResponses bool) string {
	functionName := originalFunctionName + functionSuffix
	descriptionLines := prepareDescriptionLines(o.Summary, o.Spec.Description)

	var parts []string
	if summary := o.SummaryAsComment(functionName); summary != "" {
		parts = append(parts, strings.Split(summary, "\n")...)
		parts = append(parts, "//")
		if len(descriptionLines) > 0 {
			for _, line := range descriptionLines {
				parts = append(parts, "// "+line)
			}
			parts = append(parts, "//")
		}
		if o.HasBody() {
			if isFunctionWithResponses {
				parts = append(parts, "// Takes any type of body and a specified content type, and returns a wrapper object for the known response body format(s).")
				parts = append(parts, "//")
			} else {
				parts = append(parts, "// Takes any type of body and a specified content type.")
				parts = append(parts, "//")
			}
		} else {
			if isFunctionWithResponses {
				parts = append(parts, "// Returns a wrapper object for the known response body format(s).")
				parts = append(parts, "//")
			}
		}
		parts = append(parts, "// Corresponds with "+o.Method+" "+o.Path+" (the `"+o.OperationId+"` operationId).")
	} else {
		if o.HasBody() {
			parts = append(parts, "// "+functionName+" performs a "+o.Method+" "+o.Path+" (the `"+o.OperationId+"` operationId) request,")
			parts = append(parts, "// with any type of body and a specified content type.")
		} else {
			parts = append(parts, "// "+functionName+" performs a "+o.Method+" "+o.Path+" (the `"+o.OperationId+"` operationId) request.")
		}
		if len(descriptionLines) > 0 {
			parts = append(parts, "//")
			for _, line := range descriptionLines {
				parts = append(parts, "// "+line)
			}
		}
		if isFunctionWithResponses {
			parts = append(parts, "//")
			parts = append(parts, "// Returns a wrapper object for the known response body format(s).")
		}
	}

	// make sure that each line is sanitised
	for i, part := range parts {
		parts[i] = stripNewLines(part)
	}

	return strings.Join(parts, "\n")
}

// DeprecationComment returns a Go-style deprecation comment if the operation is deprecated, otherwise returns an empty string.
func (o *OperationDefinition) DeprecationComment() string {
	if o.Spec == nil || !o.Spec.Deprecated {
		return ""
	}
	reason := "this operation has been marked as deprecated upstream, but no `x-deprecated-reason` was set"
	if extension, ok := o.Spec.Extensions[extDeprecationReason]; ok {
		if r, err := extParseDeprecationReason(extension); err == nil {
			reason = r
		}
	}
	return DeprecationComment(reason)
}

// responseMediaTypeSuffix returns the media-type discriminator suffix (e.g.
// "ApplicationJSON") that must be appended to the Go type name generated for a
// single content entry of a response, or "" when the base name is used as-is.
//
// A suffix is required only when one response carries more than one
// JSON-compatible content type, and only the JSON entries receive one: non-JSON
// media types (XML, YAML, ...) never get a dedicated generated type, so they
// reuse the base name. Both the type declaration (GenerateTypesForResponses) and
// the client response-wrapper field types (GetResponseTypeDefinitions) must make
// this identical decision — otherwise the wrapper references per-content-type
// type names that were never declared (see issue #2389).
func responseMediaTypeSuffix(content openapi3.Content, mediaType string) string {
	if !isJSONMediaType(mediaType) {
		return ""
	}
	jsonCount := 0
	for mt := range content {
		if isJSONMediaType(mt) {
			jsonCount++
		}
	}
	if jsonCount <= 1 {
		return ""
	}
	return mediaTypeToCamelCase(mediaType)
}

// GetResponseTypeDefinitions produces a list of type definitions for a given Operation for the response
// types which we know how to parse. These will be turned into fields on a
// response object for automatic deserialization of responses in the generated
// Client code. See "client-with-responses.tmpl".
func (o *OperationDefinition) GetResponseTypeDefinitions() ([]ResponseTypeDefinition, error) {
	var tds []ResponseTypeDefinition

	if o.Spec == nil || o.Spec.Responses == nil {
		return tds, nil
	}

	sortedResponsesKeys := SortedMapKeys(o.Spec.Responses.Map())
	for _, responseName := range sortedResponsesKeys {
		responseRef := o.Spec.Responses.Value(responseName)

		// We can only generate a type if we have a value:
		if responseRef.Value != nil {
			sortedContentKeys := SortedMapKeys(responseRef.Value.Content)
			for _, contentTypeName := range sortedContentKeys {
				contentType := responseRef.Value.Content[contentTypeName]
				// We can only generate a type if we have a schema:
				if contentType.Schema != nil {
					// The content-types mapping (defaults merged with
					// output-options.content-types) is consulted first; media
					// types it doesn't cover fall through to the cases below.
					mappedTag, err := activeContentTypeNameTags().TagFor(contentTypeName)
					if err != nil {
						return nil, fmt.Errorf("resolving content-types short name for %s.%s: %w", o.OperationId, responseName, err)
					}

					var typeName, tag string
					switch {

					// Mapped media types only get a typed response field when
					// we know how to deserialize them; anything else is
					// skipped (the raw body remains available).
					case mappedTag != "":
						if !isJSONMediaType(contentTypeName) &&
							!slices.Contains(contentTypesJSON, contentTypeName) &&
							!slices.Contains(contentTypesHalJSON, contentTypeName) &&
							!slices.Contains(contentTypesYAML, contentTypeName) &&
							!slices.Contains(contentTypesXML, contentTypeName) {
							continue
						}
						typeName = fmt.Sprintf("%s%s", mappedTag, nameNormalizer(responseName))
						tag = mappedTag

					// HAL+JSON:
					case slices.Contains(contentTypesHalJSON, contentTypeName):
						typeName = fmt.Sprintf("HALJSON%s", nameNormalizer(responseName))
						tag = "HALJSON"
					// Vendored JSON
					case slices.Contains(contentTypesJSON, contentTypeName) || isJSONMediaType(contentTypeName):
						baseTypeName := fmt.Sprintf("%s%s", nameNormalizer(contentTypeName), nameNormalizer(responseName))

						typeName = strings.ReplaceAll(baseTypeName, "Json", "JSON")
						tag = mediaTypeToCamelCase(contentTypeName)
					// YAML:
					case slices.Contains(contentTypesYAML, contentTypeName):
						typeName = fmt.Sprintf("YAML%s", nameNormalizer(responseName))
						tag = "YAML"
					// XML:
					case slices.Contains(contentTypesXML, contentTypeName):
						typeName = fmt.Sprintf("XML%s", nameNormalizer(responseName))
						tag = "XML"
					default:
						continue
					}
					// Use the same body-type name as the server-side
					// GenerateResponseDefinitions ("Body" suffixed so it
					// doesn't collide with the strict envelope's struct
					// wrapper) as the schema-path root.
					responseBodyTypeName := o.OperationId + responseName + tag + "ResponseBody"
					schemaPath := []string{responseBodyTypeName}
					responseSchema, err := GenerateGoSchema(contentType.Schema, schemaPath)
					if err != nil {
						return nil, fmt.Errorf("unable to determine Go type for %s.%s: %w", o.OperationId, contentTypeName, err)
					}

					// Hoist inline response-root schemas that need
					// method-emitting boilerplate (UnionElements /
					// AdditionalProperties). For external path items,
					// qualify with the imported package — see the
					// equivalent block in GenerateResponseDefinitions for
					// rationale.
					if !IsGoTypeReference(responseRef.Ref) && responseSchema.RefType == "" &&
						(len(responseSchema.UnionElements) != 0 || responseSchema.HasAdditionalProperties ||
							(globalState.options.OutputOptions.GenerateTypesForAnonymousSchemas && len(responseSchema.Properties) > 0)) {
						if externalPkg := externalPackageFor(o.PathItemRef); externalPkg != "" {
							responseSchema.RefType = fmt.Sprintf("%s.%s", externalPkg, responseBodyTypeName)
						} else {
							// The server side declares the root of a JSON
							// response under this same name. For XML, YAML
							// and HAL+JSON its name is another one, or it
							// declares nothing, so the root is handed on
							// with the types nested in it, and
							// operationTypeDefs declares whichever of them
							// the operation doesn't have yet (issue #2774).
							responseSchema.AdditionalTypes = append(responseSchema.AdditionalTypes, TypeDefinition{
								TypeName: responseBodyTypeName,
								JsonName: responseBodyTypeName,
								Schema:   responseSchema,
							})
							responseSchema.RefType = responseBodyTypeName
						}
					}
					// An inline response of an externally-ref'd path item was
					// generated in the external document's context, so the
					// types it names live in the imported package.
					if !IsGoTypeReference(responseRef.Ref) {
						ensureExternalRefsInSchema(&responseSchema, o.PathItemRef)
					}

					td := ResponseTypeDefinition{
						TypeDefinition: TypeDefinition{
							TypeName: typeName,
							Schema:   responseSchema,
						},
						ResponseName:              responseName,
						ContentTypeName:           contentTypeName,
						AdditionalTypeDefinitions: responseSchema.GetAdditionalTypeDefs(),
					}
					// A component response only declares a Go type for its JSON
					// content (GenerateTypesForResponses skips non-JSON media).
					// Point the wrapper field at that declared component type for
					// JSON content only; non-JSON content keeps the type derived
					// from its own schema above, so it neither references an
					// undeclared base type (e.g. an XML-only component response)
					// nor silently decodes into the JSON type when the JSON and
					// non-JSON schemas differ.
					if IsGoTypeReference(responseRef.Ref) && isJSONMediaType(contentTypeName) {
						// Determine the imported package for an external response.
						// Either the operation came from an externally-ref'd path
						// item and the response ref is relative to that file
						// (issue #2308), or the response ref targets an external
						// file directly (issue #2422).
						externalPkg := ""
						if pkg := externalPackageFor(o.PathItemRef); pkg != "" && strings.HasPrefix(responseRef.Ref, "#") {
							externalPkg = pkg
						} else if pkg := externalPackageFor(responseRef.Ref); pkg != "" {
							externalPkg = pkg
						}

						if externalPkg != "" {
							// The client wrapper points at the imported package's
							// response *model* type. Resolve its name in the
							// external document's context rather than via
							// RefPathToGoType / resolvedNameForRefPath, which key
							// off the root spec; in particular honour x-go-name on
							// the response component the same way the external
							// package generated it.
							refParts := strings.Split(responseRef.Ref, "/")
							refType := SchemaNameToTypeName(refParts[len(refParts)-1])
							if ext, ok := responseRef.Value.Extensions[extGoName]; ok {
								if name, err := extTypeName(ext); err == nil {
									refType = name
								}
							}
							refType += responseMediaTypeSuffix(responseRef.Value.Content, contentTypeName)
							td.Schema.RefType = fmt.Sprintf("%s.%s", externalPkg, refType)
						} else {
							// Resolve a local components/responses entry through
							// `$ref` aliases the same way the model pass named
							// the declared type; otherwise an alias points at a
							// type nothing declares.
							if componentTypeName, err := componentResponseRefTypeName(responseRef.Ref, contentTypeName); err != nil {
								return nil, err
							} else if componentTypeName != "" {
								td.Schema.RefType = componentTypeName
							} else {
								refType, err := RefPathToGoType(responseRef.Ref)
								if err != nil {
									return nil, fmt.Errorf("error dereferencing response Ref: %w", err)
								}
								if suffix := responseMediaTypeSuffix(responseRef.Value.Content, contentTypeName); suffix != "" {
									if resolved := resolvedNameForRefPath(responseRef.Ref, contentTypeName); resolved != "" {
										refType = resolved + suffix
									} else {
										refType += suffix
									}
								}
								td.Schema.RefType = refType
							}
						}
					}
					tds = append(tds, td)
				}
			}
		}
	}
	return tds, nil
}

func (o *OperationDefinition) HasMaskedRequestContentTypes() bool {
	return slices.ContainsFunc(o.Bodies, func(body RequestBodyDefinition) bool {
		return !body.IsFixedContentType()
	}) || len(o.RequestObjectBodies()) < len(o.Bodies)
}

// RequestObjectBodies returns the bodies that the strict server's request
// object declares a field for, one per field name. A body the server does not
// decode is passed on as an io.Reader in the Body field, so several such media
// types, such as image/jpeg and image/png, share that field, as several
// multipart ones share MultipartBody. The handler sets the field from the one
// the request was sent with, and ContentType tells which it was.
func (o *OperationDefinition) RequestObjectBodies() []RequestBodyDefinition {
	var bodies []RequestBodyDefinition
	fields := make(map[string]struct{}, len(o.Bodies))
	for _, body := range o.Bodies {
		field := o.requestObjectBodyField(body)
		if _, declared := fields[field]; declared {
			continue
		}
		fields[field] = struct{}{}
		bodies = append(bodies, body)
	}
	return bodies
}

// requestObjectBodyField returns the name of the request object's field for a
// body, which has the name tag of the body only if there are several of them.
func (o *OperationDefinition) requestObjectBodyField(body RequestBodyDefinition) string {
	if len(o.Bodies) > 1 {
		return body.NameTag + "Body"
	}
	return "Body"
}

// RequestObjectField returns the name of the strict server's request object
// field for a path parameter. It is the Go name of the parameter, with a "P"
// before it if the request object already has a field with that name for the
// other parameters, the content type or a body.
func (o *OperationDefinition) RequestObjectField(param ParameterDefinition) string {
	name := param.GoName()
	taken := name == "Params" && o.RequiresParamObject() ||
		name == "ContentType" && o.HasMaskedRequestContentTypes() ||
		slices.ContainsFunc(o.Bodies, func(body RequestBodyDefinition) bool {
			return name == o.requestObjectBodyField(body)
		})
	if taken {
		return "P" + name
	}
	return name
}

// A strict server hands its handler the request body which the operation
// declares for the media type of the request. It parses the Content-Type
// header once, into the two variables named here, and tries the declared
// bodies as the cases of one switch: RequestBodiesByMediaType gives their
// order, and RequestMediaTypeCase the condition of each.
const (
	requestMediaTypeVar       = "mediaType"
	requestMediaTypeParamsVar = "mediaTypeParams"
)

// RequestMediaTypeVars returns the variables a strict server assigns the
// result of mime.ParseMediaType to, for the Content-Type of the request. The
// parameters have a variable only if a declared media type has parameters to
// compare them with. The error has none: a parameter which cannot be parsed
// still leaves the media type, and a header which cannot be parsed at all
// leaves it empty, which no declared media type is.
func (o *OperationDefinition) RequestMediaTypeVars() string {
	params := "_"
	if slices.ContainsFunc(o.Bodies, func(body RequestBodyDefinition) bool {
		_, declared := body.mediaType()
		return len(declared) > 0
	}) {
		params = requestMediaTypeParamsVar
	}
	return requestMediaTypeVar + ", " + params + ", _"
}

// RequestBodiesByMediaType returns the bodies in the order in which a strict
// server tries them for a request, which gets the first whose media type it
// names. That is the order of Bodies, but for a media type declared with
// parameters, such as application/json; profile="a": it comes before the
// same media type declared with fewer or none, which would otherwise take
// its requests.
func (o *OperationDefinition) RequestBodiesByMediaType() []RequestBodyDefinition {
	bodies := slices.Clone(o.Bodies)
	slices.SortStableFunc(bodies, func(a, b RequestBodyDefinition) int {
		_, paramsA := a.mediaType()
		_, paramsB := b.mediaType()
		return cmp.Compare(len(paramsB), len(paramsA))
	})
	return bodies
}

// RequestBodyDefinition describes a request body
type RequestBodyDefinition struct {
	// Is this body required, or optional?
	Required bool

	// This is the schema describing this body
	Schema Schema

	// When we generate type names, we need a Tag for it, such as JSON, in
	// which case we will produce "JSONBody".
	NameTag string

	// This is the content type corresponding to the body, eg, application/json
	ContentType string

	// Whether this is the default body type. For an operation named OpFoo, we
	// will not add suffixes like OpFooJSONBody for this one.
	Default bool

	// Contains encoding options for formdata
	Encoding map[string]RequestBodyEncoding

	// ExplodedFormArrays lists, sorted, the properties of a form-urlencoded
	// body which the client serializes with repeated keys (name=a&name=b)
	// rather than indexed ones (name[0]=a&name[1]=b). See
	// explodedFormArrays.
	ExplodedFormArrays []string

	// Deprecated indicates the parent operation is deprecated, so this body
	// type alias should be marked deprecated too.
	Deprecated bool

	// DeprecationReason is propagated from the parent operation's x-deprecated-reason.
	DeprecationReason string
}

// GenerateFunctionComment returns a full Godoc-style multi-line comment with:
// - the Summary, if present, as the first line of the comment
// - if not present, an indication of the HTTP call this corresponds with
// - whether this function takes a body and a content type
//
// Takes originalFunctionName (the OperationId or the function name being generated for this Operation), a suffix (if necessary) and whether this is being generated for ClientInterface or ClientWithResponsesInterface
func (r RequestBodyDefinition) GenerateFunctionComment(originalFunctionName string, parent OperationDefinition, functionSuffix string, isFunctionWithResponses bool) string {
	functionName := originalFunctionName + functionSuffix
	descriptionLines := prepareDescriptionLines(parent.Summary, parent.Spec.Description)

	var parts []string
	if summary := parent.SummaryAsComment(functionName); summary != "" {
		parts = append(parts, strings.Split(summary, "\n")...)
		parts = append(parts, "//")
		if len(descriptionLines) > 0 {
			for _, line := range descriptionLines {
				parts = append(parts, "// "+line)
			}
			parts = append(parts, "//")
		}
		if isFunctionWithResponses {
			parts = append(parts, "// Takes a body of the `"+r.ContentType+"` content type, and returns a wrapper object for the known response body format(s).")
		} else {
			parts = append(parts, "// Takes a body of the `"+r.ContentType+"` content type.")
		}
		parts = append(parts, "//")
		parts = append(parts, "// Corresponds with "+parent.Method+" "+parent.Path+" (the `"+parent.OperationId+"` operationId).")
	} else {
		parts = append(parts, "// "+functionName+" performs a "+parent.Method+" "+parent.Path+" (the `"+parent.OperationId+"` operationId) request.")
		if isFunctionWithResponses {
			parts = append(parts, "// Takes a body of the `"+r.ContentType+"` content type, and returns a wrapper object for the known response body format(s).")
		} else {
			parts = append(parts, "// Takes a body of the `"+r.ContentType+"` content type.")
		}
		if len(descriptionLines) > 0 {
			parts = append(parts, "//")
			for _, line := range descriptionLines {
				parts = append(parts, "// "+line)
			}
		}
	}

	// make sure that each line is sanitised
	for i, part := range parts {
		parts[i] = stripNewLines(part)
	}

	return strings.Join(parts, "\n")
}

// TypeDef returns the Go type definition for a request body
func (r RequestBodyDefinition) TypeDef(opID string) *TypeDefinition {
	return &TypeDefinition{
		TypeName:          fmt.Sprintf("%s%sRequestBody", opID, r.NameTag),
		Schema:            r.Schema,
		Deprecated:        r.Deprecated,
		DeprecationReason: r.DeprecationReason,
	}
}

// CustomType returns whether the body is a custom inline type, or pre-defined. This is
// poorly named, but it's here for compatibility reasons post-refactoring
// TODO: clean up the templates code, it can be simpler.
func (r RequestBodyDefinition) CustomType() bool {
	return r.Schema.RefType == ""
}

// When we're generating multiple functions which relate to request bodies,
// this generates the suffix. Such as Operation DoFoo would be suffixed with
// DoFooWithXMLBody.
func (r RequestBodyDefinition) Suffix() string {
	// The default response is never suffixed.
	if r.Default {
		return ""
	}
	return "With" + r.NameTag + "Body"
}

// IsSupportedByClient returns true if we support this content type for client. Otherwise only generic method will ge generated
func (r RequestBodyDefinition) IsSupportedByClient() bool {
	return r.IsJSON() || r.IsFormdata() || r.IsText()
}

// IsJSON returns whether this is a JSON media type, for instance:
// - application/json
// - application/vnd.api+json
// - application/*+json
func (r RequestBodyDefinition) IsJSON() bool {
	return isJSONMediaType(r.ContentType)
}

// DecodedByEchoBinder reports whether Echo's own binder decodes a request
// body of this media type. Its BindBody decodes application/json, and
// answers anything it does not know with 415. That includes the media types
// with a +json suffix, which this generator types as JSON all the same.
//
// The strict Echo server leaves the body to the binder either way, since
// which binder an application runs is its own choice. It uses this to say
// why a request was refused.
func (r RequestBodyDefinition) DecodedByEchoBinder() bool {
	mediaType, _, err := mime.ParseMediaType(r.ContentType)
	return err == nil && mediaType == "application/json"
}

// DecodedByFiberBinder reports whether Fiber's own body binder decodes a
// request body of this media type as JSON. BodyParser in Fiber v2 and
// Bind().Body() in Fiber v3 both take application/json and the application
// media types with a +json suffix. A media type which is JSON only because
// output-options.content-types declares it so is unknown to them, and they
// refuse it.
//
// As with Echo, the strict Fiber server leaves the body to the binder, and
// uses this to say why a request was refused.
func (r RequestBodyDefinition) DecodedByFiberBinder() bool {
	mediaType, _, err := mime.ParseMediaType(r.ContentType)
	if err != nil {
		return false
	}
	return mediaType == "application/json" ||
		(strings.HasPrefix(mediaType, "application/") && strings.HasSuffix(mediaType, "+json"))
}

// mediaType returns the media type this body is declared for, as
// mime.ParseMediaType gives that of a request: in lower case, and apart from
// its parameters, whose names are in lower case too.
//
// A key which is no media type is compared as it is written. No request
// names it, since its Content-Type cannot be parsed either.
func (r RequestBodyDefinition) mediaType() (string, map[string]string) {
	mediaType, params, err := mime.ParseMediaType(r.ContentType)
	if mediaType == "" {
		return strings.ToLower(strings.TrimSpace(r.ContentType)), nil
	}
	if err != nil {
		// The parameters could not be parsed, and the media type could.
		return mediaType, nil
	}
	return mediaType, params
}

// RequestMediaTypeCase returns the Go expression by which a strict server
// tells that a request is for this body: the request names its media type,
// whatever the case, and has every parameter the media type is declared
// with. Parameters the request has besides, such as a charset, are not
// compared. So a request for application/json-patch+json is not one for
// application/json, and one for application/json; charset=utf-8 is.
func (r RequestBodyDefinition) RequestMediaTypeCase() string {
	mediaType, params := r.mediaType()
	var expr strings.Builder
	expr.WriteString(requestMediaTypeVar + " == " + StringToGoString(mediaType))
	for _, name := range SortedMapKeys(params) {
		expr.WriteString(" && " + requestMediaTypeParamsVar + "[" + StringToGoString(name) + "] == " + StringToGoString(params[name]))
	}
	return expr.String()
}

// IsFormdata returns whether this body is form-urlencoded
func (r RequestBodyDefinition) IsFormdata() bool {
	return r.ContentType == "application/x-www-form-urlencoded"
}

// IsMultipart returns whether this body is a multipart media type
func (r RequestBodyDefinition) IsMultipart() bool {
	return strings.HasPrefix(r.ContentType, "multipart/")
}

// IsText returns whether this body is plain text
func (r RequestBodyDefinition) IsText() bool {
	return r.ContentType == "text/plain"
}

// IsSupported returns true if we support this content type for server. Otherwise io.Reader will be generated.
// Wire-level support is derived from the media type, not from NameTag, so
// user-configured short names (output-options.content-types) don't change
// how a body is bound, except for the media types under a key with the +json
// marker, which are JSON (see isJSONMediaType).
func (r RequestBodyDefinition) IsSupported() bool {
	return r.IsJSON() || r.IsFormdata() || r.IsMultipart() || r.IsText()
}

// HasModel returns true when a Go model type is generated for this body —
// either a built-in supported media type or one matched by
// output-options.content-types.
func (r RequestBodyDefinition) HasModel() bool {
	return r.NameTag != ""
}

// IsFixedContentType returns true if content type has fixed content type, i.e. contains no "*" symbol
func (r RequestBodyDefinition) IsFixedContentType() bool {
	return !strings.Contains(r.ContentType, "*")
}

// explodedFormArrays returns, sorted, the names of the properties of a
// form-urlencoded body whose encoding asks for repeated keys: an array of
// primitives which declares style form, explode true, or both, and nothing to
// the contrary (form is the default style, and it explodes by default).
//
// This is deliberately the one encoding the client honors. Generated servers
// bind form bodies without looking at the encoding, and repeated keys are the
// only styled serialization they read back the same as the indexed keys the
// client writes otherwise. Every other declared encoding is ignored, as it
// always has been: https://github.com/oapi-codegen/oapi-codegen/issues/2676
func explodedFormArrays(schema *openapi3.SchemaRef, encodings map[string]*openapi3.Encoding) []string {
	var names []string
	if schema == nil {
		return nil
	}
	for name, encoding := range encodings {
		if encoding == nil || encoding.ContentType != "" {
			continue
		}
		if encoding.Style == "" && encoding.Explode == nil {
			continue
		}
		if encoding.Style != "" && encoding.Style != "form" {
			continue
		}
		if encoding.Explode != nil && !*encoding.Explode {
			continue
		}
		if isArrayOfPrimitives(findProperty(schema.Value, name, 0)) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// isArrayOfPrimitives reports whether a schema is plainly an array of strings,
// numbers or booleans, whose Go type is a slice of values that each serialize
// to a single form value.
func isArrayOfPrimitives(array *openapi3.Schema) bool {
	if array == nil {
		return false
	}
	if !array.Type.Is("array") || array.Nullable || array.Extensions[extPropGoType] != nil {
		return false
	}
	if array.Items == nil || array.Items.Value == nil {
		return false
	}
	item := array.Items.Value
	if item.Nullable || item.Extensions[extPropGoType] != nil {
		return false
	}
	if len(item.OneOf) != 0 || len(item.AnyOf) != 0 || len(item.AllOf) != 0 {
		return false
	}
	switch {
	case item.Type.Is("string"):
		// Binary and base64 strings are files and byte slices, not single
		// values.
		return item.Format != "binary" && item.Format != "byte"
	case item.Type.Is("integer"), item.Type.Is("number"), item.Type.Is("boolean"):
		return true
	}
	return false
}

type RequestBodyEncoding struct {
	ContentType string
	Style       string
	Explode     *bool
}

type ResponseDefinition struct {
	StatusCode  string
	Description string
	Contents    []ResponseContentDefinition
	Headers     []ResponseHeaderDefinition
	Ref         string
}

func (r ResponseDefinition) HasFixedStatusCode() bool {
	_, err := strconv.Atoi(r.StatusCode)
	return err == nil
}

func (r ResponseDefinition) GoName() string {
	return SchemaNameToTypeName(r.StatusCode)
}

func (r ResponseDefinition) IsRef() bool {
	return r.Ref != ""
}

func (r ResponseDefinition) IsExternalRef() bool {
	if !r.IsRef() {
		return false
	}
	return strings.Contains(r.Ref, ".")
}

type ResponseContentDefinition struct {
	// This is the schema describing this content
	Schema Schema

	// This is the content type corresponding to the body, eg, application/json
	ContentType string

	// When we generate type names, we need a Tag for it, such as JSON, in
	// which case we will produce "Response200JSONContent".
	NameTag string

	// NeedsBodyWrapper is true when a schema-backed strict response cannot use
	// its generated Go type directly: as a method receiver, or, for a reusable
	// response envelope, as an embedded field.
	NeedsBodyWrapper bool
}

// responseSchemaNeedsBodyWrapper reports whether the strict response for a
// schema must carry its body in a Body field. embedded is true when the
// generated type is a reusable response envelope that operations embed in a
// struct, rather than a type that operations use as a method receiver.
func responseSchemaNeedsBodyWrapper(sref *openapi3.SchemaRef, schema Schema, path []string, embedded bool) (bool, error) {
	return responseSchemaNeedsBodyWrapperSeen(sref, schema, path, embedded, map[string]struct{}{})
}

func responseSchemaNeedsBodyWrapperSeen(sref *openapi3.SchemaRef, schema Schema, path []string, embedded bool, seenRefs map[string]struct{}) (bool, error) {
	if goTypeNeedsBodyWrapper(schema.TypeDecl(), embedded) {
		return true, nil
	}
	// x-go-type-name uses a named type that is declared alongside the schema.
	if td, ok := schema.namedTypeDef(); ok && goTypeNeedsBodyWrapper(td.Schema.TypeDecl(), embedded) {
		return true, nil
	}
	if sref == nil || sref.Value == nil {
		return false, nil
	}

	if IsGoTypeReference(sref.Ref) {
		if _, seen := seenRefs[sref.Ref]; seen {
			return false, nil
		}
		seenRefs[sref.Ref] = struct{}{}

		resolved := *sref.Value
		resolved.Extensions = combinedSchemaExtensions(sref)
		resolvedRef := openapi3.NewSchemaRef("", &resolved)
		resolvedSchema, err := GenerateGoSchema(resolvedRef, path)
		if err != nil {
			return false, fmt.Errorf("generating referenced response schema: %w", err)
		}
		return responseSchemaNeedsBodyWrapperSeen(resolvedRef, resolvedSchema, path, embedded, seenRefs)
	}

	// An explicit named x-go-type may be declared by user code in the current
	// package or an imported package. Its underlying type is unavailable here,
	// so preserve the existing direct response API.
	if _, ok := combinedSchemaExtensions(sref)[extPropGoType]; ok {
		return false, nil
	}

	// A composition lowered to a referenced member's type is classified by
	// that member.
	member, memberSchema, err := loweredToMember(sref.Value, schema.TypeDecl(), func(member *openapi3.SchemaRef) (Schema, error) {
		return GenerateGoSchema(member, path)
	})
	if err != nil {
		return false, fmt.Errorf("generating composed response schema: %w", err)
	}
	if member != nil {
		return responseSchemaNeedsBodyWrapperSeen(member, memberSchema, path, embedded, seenRefs)
	}

	return false, nil
}

// goTypeNeedsBodyWrapper reports whether typeDecl cannot carry a strict
// response directly. A method receiver cannot be a pointer or an interface
// type. An embedded field can be an interface, but not a pointer.
func goTypeNeedsBodyWrapper(typeDecl string, embedded bool) bool {
	expr, _, ok := parseGoType(typeDecl)
	if !ok {
		return false
	}
	switch expr := unparen(expr).(type) {
	case *ast.StarExpr:
		return true
	case *ast.InterfaceType:
		return !embedded
	case *ast.Ident:
		return !embedded && (expr.Name == "any" || expr.Name == "error")
	default:
		return false
	}
}

// TypeDef returns the Go type definition for a request body
func (r ResponseContentDefinition) TypeDef(opID string, statusCode int) *TypeDefinition {
	return &TypeDefinition{
		TypeName: fmt.Sprintf("%s%v%sResponse", opID, statusCode, r.NameTagOrContentType()),
		Schema:   r.Schema,
	}
}

// IsSupported returns true if we know how to serialize this content type.
// Otherwise io.Reader will be generated. Wire-level support is derived from
// the media type, not from NameTag, so user-configured short names
// (output-options.content-types) don't change how a response is written,
// except for the media types under a key with the +json marker, which are
// JSON (see isJSONMediaType).
func (r ResponseContentDefinition) IsSupported() bool {
	return r.IsJSON() || r.IsFormdata() || r.IsMultipart() || r.IsText()
}

// usesSchemaReceiver reports whether a strict response derives its receiver
// from the response schema rather than a fixed callback or reader type.
func (r ResponseContentDefinition) usesSchemaReceiver() bool {
	return r.IsJSON() || r.IsText() || r.IsFormdata()
}

// CanUseDirectResponseType reports whether the strict response can use its
// wire type directly instead of exposing a Body field.
// Multipart wildcards such as multipart/* need a ContentType field, so they
// cannot use the callback type directly.
func (r ResponseContentDefinition) CanUseDirectResponseType() bool {
	if !r.IsSupported() || r.NeedsBodyWrapper {
		return false
	}
	if r.IsMultipart() && !r.HasFixedContentType() {
		return false
	}
	return true
}

// ConvertsJSONEnvelope reports whether a strict-server visitor that encodes
// this JSON content from its envelope type (the operation's direct response
// type, or the embedded components/responses envelope when isRef) should
// convert the envelope back to the schema's Go type before encoding it.
// isRef and isExternalRef describe the response the content belongs to.
//
// The envelope is declared as a defined type over the schema's type (`type
// X time.Time`), so it has none of that type's methods, and encoding it drops
// a MarshalJSON or MarshalText the type has
// (https://github.com/oapi-codegen/oapi-codegen/issues/2705). Converting is
// only worthwhile, and only emitted, when it can recover something:
//
//   - The schema's Go type is a named type that can carry methods; and
//   - The envelope is not an alias of that type, which shares its methods already; and
//   - The envelope doesn't have a generated MarshalJSON delegating to the
//     type (see HasCustomMarshalJSON), which already encodes it.
//
// An envelope that lives in another package was declared there over that
// package's view of the schema, so the conversion is only emitted when the
// type means the same thing in this package: when every type it names is
// qualified with a package or predeclared.
//
// The visitor still encodes the envelope itself when the envelope has a
// MarshalJSON or MarshalText of its own, so one a user has declared on it is
// honored; that check is made by the generated code, at run time.
func (r ResponseContentDefinition) ConvertsJSONEnvelope(isRef, isExternalRef bool) bool {
	if !r.IsJSON() {
		return false
	}
	// strict-interface.tmpl aliases a direct envelope over a local $ref;
	// strict-responses.tmpl aliases a reusable envelope over any $ref.
	if r.Schema.IsRef() && (isRef || !r.Schema.IsExternalRef()) {
		return false
	}
	decl := r.Schema.TypeDecl()
	if !goTypeIsNamed(decl) {
		return false
	}
	if isExternalRef && !goTypeIsPackageQualified(decl) {
		return false
	}
	return !r.Schema.HasCustomMarshalJSON()
}

// HasFixedContentType returns true if content type has fixed content type, i.e. contains no "*" symbol
func (r ResponseContentDefinition) HasFixedContentType() bool {
	return !strings.Contains(r.ContentType, "*")
}

// IsApplicationJSON reports whether the content type is application/json
// itself. That is the type a framework's own JSON writer sends, so a response
// declared with it needs nothing from the generated code to arrive as declared.
func (r ResponseContentDefinition) IsApplicationJSON() bool {
	return r.ContentType == "application/json"
}

func (r ResponseContentDefinition) NameTagOrContentType() string {
	if r.NameTag != "" {
		return r.NameTag
	}
	return SchemaNameToTypeName(r.ContentType)
}

// IsJSON returns whether this is a JSON media type, for instance:
// - application/json
// - application/vnd.api+json
// - application/*+json
func (r ResponseContentDefinition) IsJSON() bool {
	return isJSONMediaType(r.ContentType)
}

// IsFormdata returns whether this content is form-urlencoded
func (r ResponseContentDefinition) IsFormdata() bool {
	return r.ContentType == "application/x-www-form-urlencoded"
}

// IsMultipart returns whether this content is a multipart media type
func (r ResponseContentDefinition) IsMultipart() bool {
	return strings.HasPrefix(r.ContentType, "multipart/")
}

// IsText returns whether this content is plain text
func (r ResponseContentDefinition) IsText() bool {
	return r.ContentType == "text/plain"
}

// IsStreamingContentType reports whether this response's media type matches
// any configured streaming-content-types pattern (defaults merged with
// OutputOptions.StreamingContentTypes). Templates use this to emit a
// flush-per-chunk streaming path instead of a buffered io.Copy.
func (r ResponseContentDefinition) IsStreamingContentType() bool {
	for _, re := range globalState.streamingContentTypeRegexes {
		if re.MatchString(r.ContentType) {
			return true
		}
	}
	return false
}

type ResponseHeaderDefinition struct {
	// SpecName is the header's name as the spec has it. Templates read Name
	// instead.
	SpecName string
	GoName   string
	Schema   Schema
	// SpecStyle and Explode mirror the serialization controls on the OpenAPI header
	// object. A response header is always serialized as if it were `in: header`,
	// so these default to "simple" / false when the spec omits them. Templates
	// read Style instead of SpecStyle.
	SpecStyle         string
	Explode           bool
	Required          bool
	Nullable          bool
	Deprecated        bool
	DeprecationReason string
}

// DeprecationComment returns a Go-style deprecation comment if the header is deprecated, otherwise returns an empty string.
// Name returns the header's name for the templates, which write it between
// the double quotes of a string literal: it is the contents of a string
// literal whose value is the name (see goStringContent). Go code that needs
// the name itself reads SpecName.
func (h ResponseHeaderDefinition) Name() string {
	return goStringContent(h.SpecName)
}

// Style returns the header's serialization style for the templates, as the
// contents of a string literal (see goStringContent).
func (h ResponseHeaderDefinition) Style() string {
	return goStringContent(h.SpecStyle)
}

func (h ResponseHeaderDefinition) DeprecationComment() string {
	if !h.Deprecated {
		return ""
	}
	reason := h.DeprecationReason
	if reason == "" {
		reason = "this header has been marked as deprecated upstream, but no `x-deprecated-reason` was set"
	}
	return DeprecationComment(reason)
}

// GoTypeDef returns the Go type string for this header, applying pointer or
// nullable wrapping based on the Required/Nullable fields and global config.
func (h ResponseHeaderDefinition) GoTypeDef() string {
	typeDef := h.Schema.TypeDecl()
	if globalState.options.OutputOptions.NullableType && h.Nullable {
		return "nullable.Nullable[" + typeDef + "]"
	}
	if !h.Schema.SkipOptionalPointer && (!h.Required || h.Nullable) {
		typeDef = "*" + typeDef
	}
	return typeDef
}

// IsOptional returns true if this header's Go type is indirect (pointer or
// nullable wrapper), meaning the template should guard before calling
// w.Header().Set(). This must stay in sync with GoTypeDef().
func (h ResponseHeaderDefinition) IsOptional() bool {
	if h.IsNullable() {
		return true
	}
	if h.Schema.SkipOptionalPointer {
		return false
	}
	return !h.Required || h.Nullable
}

// IsNullable returns true if the header type uses nullable.Nullable[T]
// rather than a pointer for optionality.
func (h ResponseHeaderDefinition) IsNullable() bool {
	return globalState.options.OutputOptions.NullableType && h.Nullable
}

// SchemaType returns the single OpenAPI type of this header's schema
// (e.g. "string", "integer") with the OpenAPI 3.1 "null" nullability marker
// stripped, or empty string when the schema declares no type or a
// multi-type union (unions are carried by SchemaTypes instead). Like
// SchemaFormat, it is for the templates, which write it between the double
// quotes of a string literal (see goStringContent).
func (h ResponseHeaderDefinition) SchemaType() string {
	if h.Schema.OAPISchema != nil && h.Schema.OAPISchema.Type != nil {
		t := schemaPrimaryType(h.Schema.OAPISchema.Type)
		if s := t.Slice(); len(s) == 1 {
			return goStringContent(s[0])
		}
	}
	return ""
}

// IsRepeatableHeader reports whether this header may arrive on several header
// lines: one whose schema is an array. The generated client joins the lines
// before it binds them. See ParameterDefinition.IsRepeatableHeader.
func (h ResponseHeaderDefinition) IsRepeatableHeader() bool {
	return h.SchemaType() == "array"
}

// SchemaTypes returns the members of this header's OpenAPI 3.1 multi-type
// union with the "null" nullability marker stripped, or nil when the schema
// declares at most one non-null type. See ParameterDefinition.SchemaTypes.
func (h ResponseHeaderDefinition) SchemaTypes() []string {
	if h.Schema.OAPISchema == nil {
		return nil
	}
	return schemaUnionTypes(h.Schema.OAPISchema.Type)
}

// SchemaFormat returns the OpenAPI format string for this header's schema
// (e.g. "date-time", "duration"), or empty string if unavailable.
func (h ResponseHeaderDefinition) SchemaFormat() string {
	if h.Schema.OAPISchema != nil {
		return goStringContent(h.Schema.OAPISchema.Format)
	}
	return ""
}

// FilterParameterDefinitionByType returns the subset of the specified parameters which are of the
// specified type.
func FilterParameterDefinitionByType(params []ParameterDefinition, in string) []ParameterDefinition {
	var out []ParameterDefinition
	for _, p := range params {
		if p.In == in {
			out = append(out, p)
		}
	}
	return out
}

// OperationDefinitions returns all operations for a swagger definition.
// pathItemSourceLine returns the 1-based source line on which a path item's
// key is declared, when the spec was loaded with origin tracking enabled
// (see LoadSwagger). Returns 0 when the location is unavailable — e.g. a
// spec built in memory or one whose loader did not record origins.
func pathItemSourceLine(pathItem *openapi3.PathItem) int {
	if pathItem == nil || pathItem.Origin == nil || pathItem.Origin.Key == nil {
		return 0
	}
	// kin-openapi >= v0.143.0 calls attachOriginToResolved for $ref-resolved
	// path items, giving them an Origin from the *external* file rather than
	// the base spec. Those line numbers are meaningless for base-spec
	// declaration order, so treat them as unavailable (return 0), which lets
	// the stable SortedMapKeys alphabetical order take over — matching the
	// pre-v0.143.0 behaviour.
	if pathItem.Ref != "" && !strings.HasPrefix(pathItem.Ref, "#") {
		return 0
	}
	return pathItem.Origin.Key.Line
}

func OperationDefinitions(swagger *openapi3.T) ([]OperationDefinition, error) {
	var operations []OperationDefinition

	if swagger == nil || swagger.Paths == nil {
		return operations, nil
	}

	// Collect the names of security schemes actually defined under
	// components/securitySchemes. Requirements that reference an undefined
	// scheme are filtered out below so generated code stays compilable.
	definedSecuritySchemes := map[string]struct{}{}
	if swagger.Components != nil {
		for name := range swagger.Components.SecuritySchemes {
			definedSecuritySchemes[name] = struct{}{}
		}
	}

	// Track alias counters for generating unique client method names
	// when multiple paths $ref the same path item.
	aliasCounters := map[string]int{}

	// Resolve path-item-level (shared) parameters once for the whole spec, so
	// their helper types are declared once per path item and colliding names
	// across paths are disambiguated (issue #2090).
	sharedParams, err := resolveSharedParameters(swagger)
	if err != nil {
		return nil, err
	}

	for _, requestPath := range SortedMapKeys(swagger.Paths.Map()) {
		// The path is written into line comments as it is.
		if err := checkNoControlCharacters(requestPath, "OpenAPI path"); err != nil {
			return nil, err
		}
		pathItem := swagger.Paths.Value(requestPath)
		// Source line of this path's key, so route registration can follow
		// spec declaration order (issue #1887). Zero when unavailable.
		pathSpecOrder := pathItemSourceLine(pathItem)
		// Parameters defined for all methods on this path, resolved by the
		// pre-pass. Their helper types are emitted once for the path item (on
		// its first operation) rather than once per operation (issue #2090).
		globalParams := sharedParams[pathItem]
		sharedParamTypeDefs := sharedParameterTypeDefs(globalParams)
		sharedTypeDefsEmitted := false

		// Each path can have a number of operations, POST, GET, OPTIONS, etc.
		pathOps := pathItem.Operations()
		for _, opName := range SortedMapKeys(pathOps) {
			// The method is written into line comments as it is too.
			if err := checkHTTPMethod(opName, fmt.Sprintf("HTTP method in path %q", requestPath)); err != nil {
				return nil, err
			}
			// NOTE that this is a reference to the existing copy of the Operation, so any modifications will modify our shared copy of the spec
			op := pathOps[opName]

			if pathItem.Servers != nil {
				op.Servers = &pathItem.Servers
			}
			// take a copy of operationId, so we don't modify the underlying spec
			operationId := op.OperationID
			// Preserve the raw spec value (pre-normalization, pre-prefix, pre-alias-suffix)
			// so templates that need to mirror the OpenAPI spec verbatim — e.g. echo's
			// per-operation middleware map key — can do so without seeing the
			// Go-identifier-friendly transformations applied below.
			specOperationId := op.OperationID
			// We rely on OperationID to generate function names, it's required
			if operationId == "" {
				operationId, err = generateDefaultOperationID(opName, requestPath)
				if err != nil {
					return nil, fmt.Errorf("error generating default OperationID for %s/%s: %s",
						opName, requestPath, err)
				}
			} else {
				operationId = nameNormalizer(operationId)
			}
			operationId = typeNamePrefix(operationId) + operationId

			// Detect path aliases: when a path item has an internal $ref
			// pointing to another path in the same document (e.g.
			// "#/paths/~1test"), it's a duplicate that would produce
			// identical server methods. External $refs (pointing to other
			// files) are not aliases — they're the sole definition of
			// that path, just stored externally.
			isAlias := strings.HasPrefix(pathItem.Ref, "#/paths/")
			var aliasTarget string
			if isAlias {
				aliasTarget = nameNormalizer(operationId)
				n := aliasCounters[operationId]
				aliasCounters[operationId] = n + 1
				operationId = operationId + fmt.Sprintf("Alias%d", n)
			}

			if !globalState.options.Compatibility.PreserveOriginalOperationIdCasingInEmbeddedSpec && !isAlias {
				// update the existing, shared, copy of the spec if we're not wanting to preserve it.
				// Skip for aliases: they share the same *Operation as the canonical path,
				// and writing the suffixed name back would corrupt the original.
				op.OperationID = operationId
			}

			// These are parameters defined for the specific path method that
			// we're iterating over.
			localParams, err := DescribeParameters(op.Parameters, []string{operationId + "Params"})
			if err != nil {
				return nil, fmt.Errorf("error describing global parameters for %s/%s: %s",
					opName, requestPath, err)
			}
			// All the parameters required by a handler are the union of the
			// global parameters and the local parameters.
			allParams, err := CombineOperationParameters(globalParams, localParams)
			if err != nil {
				return nil, err
			}

			ensureExternalRefsInParameterDefinitions(&allParams, pathItem.Ref)

			// Order the path parameters to match the order as specified in
			// the path, not in the swagger spec, and validate that the parameter
			// names match, as downstream code depends on that.
			pathParams := FilterParameterDefinitionByType(allParams, "path")
			pathParams, err = SortParamsByPath(requestPath, pathParams)
			if err != nil {
				return nil, err
			}

			bodyDefinitions, typeDefinitions, err := GenerateBodyDefinitions(operationId, op.RequestBody, pathItem.Ref)
			if err != nil {
				return nil, fmt.Errorf("error generating body definitions: %w", err)
			}

			ensureExternalRefsInRequestBodyDefinitions(&bodyDefinitions, pathItem.Ref)

			responseDefinitions, err := GenerateResponseDefinitions(operationId, op.Responses.Map(), pathItem.Ref)
			if err != nil {
				return nil, fmt.Errorf("error generating response definitions: %w", err)
			}

			ensureExternalRefsInResponseDefinitions(&responseDefinitions, pathItem.Ref)

			opDef := OperationDefinition{
				PathParams:      pathParams,
				HeaderParams:    FilterParameterDefinitionByType(allParams, "header"),
				QueryParams:     FilterParameterDefinitionByType(allParams, "query"),
				CookieParams:    FilterParameterDefinitionByType(allParams, "cookie"),
				OperationId:     nameNormalizer(operationId),
				SpecOperationId: specOperationId,
				// Replace newlines in summary.
				Summary:         op.Summary,
				Method:          opName,
				Path:            requestPath,
				SpecOrder:       pathSpecOrder,
				Spec:            op,
				Bodies:          bodyDefinitions,
				Responses:       responseDefinitions,
				TypeDefinitions: typeDefinitions,
				IsAlias:         isAlias,
				AliasTarget:     aliasTarget,
				PathItemRef:     pathItem.Ref,
			}

			// check for overrides of SecurityDefinitions.
			// See: "Step 2. Applying security:" from the spec:
			// https://swagger.io/docs/specification/authentication/
			if op.Security != nil {
				opDef.SecurityDefinitions = DescribeSecurityDefinition(*op.Security)
			} else {
				// use global securityDefinitions
				// globalSecurityDefinitions contains the top-level securityDefinitions.
				// They are the default securityPermissions which are injected into each
				// path, except for the case where a path explicitly overrides them.
				opDef.SecurityDefinitions = DescribeSecurityDefinition(swagger.Security)

			}
			opDef.SecurityDefinitions = filterOutUndefinedSecuritySchemes(opDef.SecurityDefinitions, definedSecuritySchemes)

			if op.RequestBody != nil {
				opDef.BodyRequired = op.RequestBody.Value.Required
			}

			if op.Deprecated {
				reason := ""
				if extension, ok := op.Extensions[extDeprecationReason]; ok {
					if r, err := extParseDeprecationReason(extension); err == nil {
						reason = r
					}
				}
				for i := range opDef.Bodies {
					opDef.Bodies[i].Deprecated = true
					opDef.Bodies[i].DeprecationReason = reason
				}
			}

			// Generate all the type definitions needed for this operation
			opTypeDefs, err := operationTypeDefs(&opDef)
			if err != nil {
				return nil, fmt.Errorf("error generating type definitions for %s: %w", opDef.OperationId, err)
			}
			opDef.TypeDefinitions = append(opDef.TypeDefinitions, opTypeDefs...)

			// Declare the shared (path-item-level) parameter helper types once,
			// on the first operation of the path item (issue #2090).
			if !sharedTypeDefsEmitted {
				opDef.TypeDefinitions = append(opDef.TypeDefinitions, sharedParamTypeDefs...)
				sharedTypeDefsEmitted = true
			}

			operations = append(operations, opDef)
		}
	}
	return operations, nil
}

// WebhookOperationDefinitions extracts OpenAPI 3.1+ webhook operations
// from swagger.Webhooks into the same OperationDefinition shape used for
// path operations, so they flow through the same downstream pipeline
// (body / response generation, type definitions, etc.) but are routed
// to webhook-specific templates.
//
// kin-openapi only populates the Webhooks field for OpenAPI 3.1+
// documents, so a missing/empty map naturally short-circuits this for
// 3.0 specs without an explicit version check.
//
// The result mirrors OperationDefinitions in structure, minus the
// path-alias logic (webhooks have no path template) and the path-
// parameter extraction (webhooks have no path params).
func WebhookOperationDefinitions(swagger *openapi3.T) ([]OperationDefinition, error) {
	var operations []OperationDefinition
	if swagger == nil || len(swagger.Webhooks) == 0 {
		return operations, nil
	}

	sharedParams, err := resolveSharedParameters(swagger)
	if err != nil {
		return nil, err
	}

	for _, webhookName := range SortedMapKeys(swagger.Webhooks) {
		pathItem := swagger.Webhooks[webhookName]
		if pathItem == nil {
			continue
		}

		// Path-item-level parameters apply to every method on the webhook
		// (rare for webhooks, but honored defensively). Their helper types are
		// declared once for the path item (issue #2090).
		globalParams := sharedParams[pathItem]
		sharedParamTypeDefs := sharedParameterTypeDefs(globalParams)
		sharedTypeDefsEmitted := false

		pathOps := pathItem.Operations()
		for _, opName := range SortedMapKeys(pathOps) {
			if err := checkHTTPMethod(opName, fmt.Sprintf("HTTP method in webhook %q", webhookName)); err != nil {
				return nil, err
			}
			op := pathOps[opName]

			// Prefer an explicit operationId on the webhook operation;
			// otherwise derive from the webhook map key. Either way,
			// run through the configured name normalizer.
			operationId := op.OperationID
			if operationId == "" {
				operationId = webhookName
			}
			operationId = nameNormalizer(operationId)
			operationId = typeNamePrefix(operationId) + operationId

			localParams, err := DescribeParameters(op.Parameters, []string{operationId + "Params"})
			if err != nil {
				return nil, fmt.Errorf("error describing webhook %q operation params: %w", webhookName, err)
			}
			allParams, err := CombineOperationParameters(globalParams, localParams)
			if err != nil {
				return nil, err
			}

			// The initiator sends to an opaque caller-supplied target URL, so
			// there is no route template to substitute a path parameter into.
			// Rejecting it here beats silently dropping it, which would send
			// requests to a URL that still contains the placeholder.
			if pathParams := FilterParameterDefinitionByType(allParams, "path"); len(pathParams) > 0 {
				return nil, fmt.Errorf("webhook %q operation %s declares path parameter %q: path parameters are not supported for webhooks",
					webhookName, opName, pathParams[0].SpecName)
			}

			bodyDefinitions, typeDefinitions, err := GenerateBodyDefinitions(operationId, op.RequestBody, pathItem.Ref)
			if err != nil {
				return nil, fmt.Errorf("error generating body definitions for webhook %q: %w", webhookName, err)
			}

			responseDefinitions, err := GenerateResponseDefinitions(operationId, op.Responses.Map(), pathItem.Ref)
			if err != nil {
				return nil, fmt.Errorf("error generating response definitions for webhook %q: %w", webhookName, err)
			}

			opDef := OperationDefinition{
				HeaderParams:    FilterParameterDefinitionByType(allParams, "header"),
				QueryParams:     FilterParameterDefinitionByType(allParams, "query"),
				CookieParams:    FilterParameterDefinitionByType(allParams, "cookie"),
				OperationId:     nameNormalizer(operationId),
				Summary:         op.Summary,
				Method:          opName,
				Path:            "",
				Spec:            op,
				Bodies:          bodyDefinitions,
				Responses:       responseDefinitions,
				TypeDefinitions: typeDefinitions,
				IsWebhook:       true,
				WebhookName:     webhookName,
			}

			if op.Security != nil {
				opDef.SecurityDefinitions = DescribeSecurityDefinition(*op.Security)
			} else {
				opDef.SecurityDefinitions = DescribeSecurityDefinition(swagger.Security)
			}

			if op.RequestBody != nil {
				opDef.BodyRequired = op.RequestBody.Value.Required
			}

			opTypeDefs, err := operationTypeDefs(&opDef)
			if err != nil {
				return nil, fmt.Errorf("error generating type definitions for %s: %w", opDef.OperationId, err)
			}
			opDef.TypeDefinitions = append(opDef.TypeDefinitions, opTypeDefs...)
			if !sharedTypeDefsEmitted {
				opDef.TypeDefinitions = append(opDef.TypeDefinitions, sharedParamTypeDefs...)
				sharedTypeDefsEmitted = true
			}
			operations = append(operations, opDef)
		}
	}
	return operations, nil
}

// CallbackOperationDefinitions extracts OpenAPI callback operations
// from spec.Paths.<path>.<method>.Callbacks into the same
// OperationDefinition shape used for path operations, so they flow
// through the same downstream pipeline (body / response generation,
// type definitions, etc.) but are routed to callback-specific
// templates.
//
// Callbacks have been part of the OpenAPI spec since 3.0, so this is
// not gated on version: any spec that declares callbacks gets them
// generated. The spec shape:
//
//	paths:
//	  /api/plant_tree:
//	    post:
//	      operationId: PlantTree
//	      callbacks:
//	        treePlanted:                 # the callback map key
//	          '{$request.body#/url}':    # the runtime URL expression
//	            post:
//	              operationId: TreePlanted
//
// Each leaf operation (the inner `post:` above) becomes one
// OperationDefinition with IsCallback=true and CallbackName set to the
// outer map key ("treePlanted"). The codegen does not interpret the URL
// expression itself -- the caller of the generated CallbackInitiator
// supplies the resolved target URL at runtime (the same way it would
// for a webhook).
func CallbackOperationDefinitions(swagger *openapi3.T) ([]OperationDefinition, error) {
	var operations []OperationDefinition
	if swagger == nil || swagger.Paths == nil {
		return operations, nil
	}

	sharedParams, err := resolveSharedParameters(swagger)
	if err != nil {
		return nil, err
	}

	for _, requestPath := range SortedMapKeys(swagger.Paths.Map()) {
		pathItem := swagger.Paths.Value(requestPath)
		if pathItem == nil {
			continue
		}
		// Iterate path-item operations in sorted method order for
		// deterministic output across runs (Operations() returns a
		// map; range order is randomized).
		parentOps := pathItem.Operations()
		for _, parentMethod := range SortedMapKeys(parentOps) {
			parentOp := parentOps[parentMethod]
			if len(parentOp.Callbacks) == 0 {
				continue
			}
			for _, callbackName := range SortedMapKeys(parentOp.Callbacks) {
				cbRef := parentOp.Callbacks[callbackName]
				if cbRef == nil || cbRef.Value == nil {
					continue
				}
				cb := cbRef.Value
				// A Callback maps URL-expression to PathItem; iterate
				// in sorted key order for deterministic output. The
				// internal map is private so use the accessor pair.
				cbKeys := append([]string(nil), cb.Keys()...)
				slices.Sort(cbKeys)
				for _, urlExpr := range cbKeys {
					cbPathItem := cb.Value(urlExpr)
					if cbPathItem == nil {
						continue
					}
					// Path-item-level parameters shared by every method on
					// the callback path item; helper types declared once
					// (issue #2090).
					globalParams := sharedParams[cbPathItem]
					sharedParamTypeDefs := sharedParameterTypeDefs(globalParams)
					sharedTypeDefsEmitted := false

					cbOps := cbPathItem.Operations()
					for _, opName := range SortedMapKeys(cbOps) {
						if err := checkHTTPMethod(opName, fmt.Sprintf("HTTP method in callback %q", callbackName)); err != nil {
							return nil, err
						}
						op := cbOps[opName]

						operationId := op.OperationID
						if operationId == "" {
							operationId = callbackName
						}
						operationId = nameNormalizer(operationId)
						operationId = typeNamePrefix(operationId) + operationId

						localParams, err := DescribeParameters(op.Parameters, []string{operationId + "Params"})
						if err != nil {
							return nil, fmt.Errorf("error describing callback %q operation params: %w", callbackName, err)
						}
						allParams, err := CombineOperationParameters(globalParams, localParams)
						if err != nil {
							return nil, err
						}

						// See the matching check in WebhookOperationDefinitions:
						// the initiator's target URL is opaque, so a path
						// parameter has nowhere to go and must not be dropped
						// silently.
						if pathParams := FilterParameterDefinitionByType(allParams, "path"); len(pathParams) > 0 {
							return nil, fmt.Errorf("callback %q operation %s declares path parameter %q: path parameters are not supported for callbacks",
								callbackName, opName, pathParams[0].SpecName)
						}

						bodyDefinitions, typeDefinitions, err := GenerateBodyDefinitions(operationId, op.RequestBody, cbPathItem.Ref)
						if err != nil {
							return nil, fmt.Errorf("error generating body definitions for callback %q: %w", callbackName, err)
						}

						responseDefinitions, err := GenerateResponseDefinitions(operationId, op.Responses.Map(), cbPathItem.Ref)
						if err != nil {
							return nil, fmt.Errorf("error generating response definitions for callback %q: %w", callbackName, err)
						}

						opDef := OperationDefinition{
							HeaderParams:    FilterParameterDefinitionByType(allParams, "header"),
							QueryParams:     FilterParameterDefinitionByType(allParams, "query"),
							CookieParams:    FilterParameterDefinitionByType(allParams, "cookie"),
							OperationId:     nameNormalizer(operationId),
							Summary:         op.Summary,
							Method:          opName,
							Path:            "",
							Spec:            op,
							Bodies:          bodyDefinitions,
							Responses:       responseDefinitions,
							TypeDefinitions: typeDefinitions,
							IsCallback:      true,
							CallbackName:    callbackName,
						}

						if op.Security != nil {
							opDef.SecurityDefinitions = DescribeSecurityDefinition(*op.Security)
						} else {
							opDef.SecurityDefinitions = DescribeSecurityDefinition(swagger.Security)
						}

						if op.RequestBody != nil {
							opDef.BodyRequired = op.RequestBody.Value.Required
						}

						opTypeDefs, err := operationTypeDefs(&opDef)
						if err != nil {
							return nil, fmt.Errorf("error generating type definitions for %s: %w", opDef.OperationId, err)
						}
						opDef.TypeDefinitions = append(opDef.TypeDefinitions, opTypeDefs...)
						if !sharedTypeDefsEmitted {
							opDef.TypeDefinitions = append(opDef.TypeDefinitions, sharedParamTypeDefs...)
							sharedTypeDefsEmitted = true
						}
						operations = append(operations, opDef)
					}
				}
			}
		}
	}
	return operations, nil
}

func generateDefaultOperationID(opName string, requestPath string) (string, error) {
	if opName == "" {
		return "", fmt.Errorf("operation name cannot be an empty string")
	}
	if requestPath == "" {
		return "", fmt.Errorf("request path cannot be an empty string")
	}

	operationID := strings.ToLower(opName)
	for part := range strings.SplitSeq(requestPath, "/") {
		if part != "" {
			operationID = operationID + "-" + part
		}
	}

	return nameNormalizer(operationID), nil
}

// jsonShortNames holds the short names of the JSON media types of one request
// body or one response, to find two of them under one short name.
//
// The short name is what tells their generated types, fields and methods
// apart, so two JSON media types which share it would be declared twice. That
// comes about when output-options.content-types lists both under one short
// name. A media type declared as JSON under `JSON+json` shares that name with
// application/json. To be used next to it, it needs a short name of its own.
type jsonShortNames map[string]string

// add records the short name of a JSON media type. where says which request
// body or response it belongs to, for the error.
func (n jsonShortNames) add(shortName, mediaType, where string) error {
	if other, found := n[shortName]; found && other != mediaType {
		return fmt.Errorf("%s: the JSON media types %q and %q both have the short name %q, so their generated code would have the same names; give each a short name of its own in output-options.content-types, where a key ending in %q keeps its media types JSON",
			where, other, mediaType, shortName, jsonContentTypeMarker)
	}
	n[shortName] = mediaType
	return nil
}

// checkClientResponseShortNames reports a response of ops in which two JSON
// media types have the same short name. A client declares a field of the
// response struct, such as JSON200, for every media type of a response that
// it can decode, named by the short name.
func checkClientResponseShortNames(ops []OperationDefinition) error {
	for _, op := range ops {
		responseTypes, err := op.GetResponseTypeDefinitions()
		if err != nil {
			return err
		}
		names := map[string]jsonShortNames{}
		for _, responseType := range responseTypes {
			if !isJSONMediaType(responseType.ContentTypeName) {
				continue
			}
			shortName, err := activeContentTypeNameTags().TagFor(responseType.ContentTypeName)
			if err != nil {
				return err
			}
			if shortName == "" {
				// Named after its own media type.
				continue
			}
			if names[responseType.ResponseName] == nil {
				names[responseType.ResponseName] = jsonShortNames{}
			}
			if err := names[responseType.ResponseName].add(shortName, responseType.ContentTypeName, fmt.Sprintf("response %s of %s", responseType.ResponseName, op.OperationId)); err != nil {
				return err
			}
		}
	}
	return nil
}

// checkStrictResponseShortNames reports a response of ops in which two JSON
// media types have the same short name. A strict server declares a response
// type for every media type of every response, named by the short name.
func checkStrictResponseShortNames(ops []OperationDefinition) error {
	for _, op := range ops {
		for _, response := range op.Responses {
			names := jsonShortNames{}
			for _, content := range response.Contents {
				if !content.IsJSON() {
					continue
				}
				if err := names.add(content.NameTag, content.ContentType, fmt.Sprintf("response %s of %s", response.StatusCode, op.OperationId)); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// GenerateBodyDefinitions turns the Swagger body definitions into a list of our body
// definitions which will be used for code generation.
//
// pathItemRef is the path item's $ref (if any). When non-empty and pointing at
// an external file, the body type that would otherwise be hoisted locally is
// replaced by a reference to the imported package's same-named type — the
// imported package already declares it (with any As/From/Merge methods), so
// redeclaring locally would just produce an awkward duplicate with
// package-qualified union elements.
func GenerateBodyDefinitions(operationID string, bodyOrRef *openapi3.RequestBodyRef, pathItemRef string) ([]RequestBodyDefinition, []TypeDefinition, error) {
	if bodyOrRef == nil {
		return nil, nil, nil
	}
	body := bodyOrRef.Value

	var bodyDefinitions []RequestBodyDefinition
	var typeDefinitions []TypeDefinition
	jsonNames := jsonShortNames{}

	for _, contentType := range SortedMapKeys(body.Content) {
		// The content type is written into line comments as it is.
		if err := checkNoControlCharacters(contentType, "content type of the request body of "+operationID); err != nil {
			return nil, nil, err
		}
		content := body.Content[contentType]

		// application/json stays the unsuffixed default body even when
		// renamed via output-options.content-types.
		defaultBody := contentType == "application/json"

		// The content-types mapping (defaults merged with
		// output-options.content-types) names the body type; vendored JSON
		// media types it doesn't cover get a name derived from the media
		// type, and anything else is passed through untyped.
		tag, err := activeContentTypeNameTags().TagFor(contentType)
		if err != nil {
			return nil, nil, fmt.Errorf("resolving content-types short name for %s: %w", operationID, err)
		}
		if tag == "" {
			if isJSONMediaType(contentType) {
				tag = mediaTypeToCamelCase(contentType)
			} else {
				bd := RequestBodyDefinition{
					Required:    body.Required,
					ContentType: contentType,
				}
				bodyDefinitions = append(bodyDefinitions, bd)
				continue
			}
		}
		if isJSONMediaType(contentType) {
			// Each declares a ...RequestBody type named by its short name.
			if err := jsonNames.add(tag, contentType, "request body of "+operationID); err != nil {
				return nil, nil, err
			}
		}

		bodyTypeName := operationID + tag + "Body"
		bodySchema, err := GenerateGoSchema(content.Schema, []string{bodyTypeName})
		if err != nil {
			return nil, nil, fmt.Errorf("error generating request body definition for %s (%s): %w", operationID, contentType, err)
		}

		// If the body is a pre-defined type
		if content.Schema != nil && IsGoTypeReference(content.Schema.Ref) {
			// Convert the reference path to Go type
			refType, err := RefPathToGoType(content.Schema.Ref)
			if err != nil {
				return nil, nil, fmt.Errorf("error turning reference (%s) into a Go type: %w", content.Schema.Ref, err)
			}
			bodySchema.RefType = refType
		}

		// If the request has a body, but it's not a user defined
		// type under #/components, we'll define a type for it, so
		// that we have an easy to use type for marshaling.
		if bodySchema.RefType == "" {
			if externalPkg := externalPackageFor(pathItemRef); externalPkg != "" {
				// The operation's path item came from an external file; the
				// imported package already declares this body type with the
				// matching name. Reference it instead of redeclaring.
				bodySchema.RefType = fmt.Sprintf("%s.%s", externalPkg, bodyTypeName)
			} else {
				if contentType == "application/x-www-form-urlencoded" {
					// Apply the appropriate structure tag if the request
					// schema was defined under the operations' section.
					for i := range bodySchema.Properties {
						bodySchema.Properties[i].NeedsFormTag = true
					}

					// Regenerate the Golang struct adding the new form tag.
					bodySchema.GoType = GenStructFromSchema(bodySchema)
				}

				td := TypeDefinition{
					TypeName: bodyTypeName,
					Schema:   bodySchema,
					Comment:  fmt.Sprintf("// %s defines body for %s for %s ContentType.", bodyTypeName, operationID, contentType),
				}
				typeDefinitions = append(typeDefinitions, td)
				// The body schema now is a reference to a type
				bodySchema.RefType = bodyTypeName
			}
		}

		bd := RequestBodyDefinition{
			Required:    body.Required,
			Schema:      bodySchema,
			NameTag:     tag,
			ContentType: contentType,
			Default:     defaultBody,
		}

		if len(content.Encoding) != 0 {
			bd.Encoding = make(map[string]RequestBodyEncoding, len(content.Encoding))
			for k, v := range content.Encoding {
				encoding := RequestBodyEncoding{ContentType: v.ContentType, Style: v.Style, Explode: v.Explode}
				bd.Encoding[k] = encoding
			}
			if bd.IsFormdata() {
				bd.ExplodedFormArrays = explodedFormArrays(content.Schema, content.Encoding)
			}
		}

		bodyDefinitions = append(bodyDefinitions, bd)
	}
	slices.SortFunc(bodyDefinitions, func(a, b RequestBodyDefinition) int {
		return cmp.Compare(a.ContentType, b.ContentType)
	})
	return bodyDefinitions, typeDefinitions, nil
}

func GenerateResponseDefinitions(operationID string, responses map[string]*openapi3.ResponseRef, pathItemRef string) ([]ResponseDefinition, error) {
	externalPkg := externalPackageFor(pathItemRef)

	var responseDefinitions []ResponseDefinition
	// do not let multiple status codes ref to same response, it will break the type switch
	refSet := make(map[string]struct{})

	for _, statusCode := range SortedMapKeys(responses) {
		responseOrRef := responses[statusCode]
		if responseOrRef == nil {
			continue
		}
		response := responseOrRef.Value

		// Reusable components.responses are generated with no operation
		// (see the GenerateResponseDefinitions("", ...) call in Generate),
		// and the map key is then a response component name rather than a
		// status code. Name it alone instead of qualifying it with an empty
		// operation, which would read as a leading ".".
		responseLabel := statusCode
		if operationID != "" {
			// The key is written as code: it is the right-hand side of the
			// client's status comparison, and part of type names.
			if err := checkResponseKey(statusCode, "response key in "+operationID); err != nil {
				return nil, err
			}
			responseLabel = operationID + "." + statusCode
		}

		var responseContentDefinitions []ResponseContentDefinition

		for _, contentType := range SortedMapKeys(response.Content) {
			// The content type is written into line comments as it is.
			if err := checkNoControlCharacters(contentType, fmt.Sprintf("content type of response %q", responseLabel)); err != nil {
				return nil, err
			}
			content := response.Content[contentType]

			// The content-types mapping (defaults merged with
			// output-options.content-types) names the response content;
			// vendored JSON media types it doesn't cover get a name derived
			// from the media type, and anything else is passed through
			// untyped. Wire-level handling always follows from the media
			// type itself, not the name.
			tag, err := activeContentTypeNameTags().TagFor(contentType)
			if err != nil {
				return nil, fmt.Errorf("resolving content-types short name for %s.%s: %w", operationID, statusCode, err)
			}
			if tag == "" && isJSONMediaType(contentType) {
				tag = mediaTypeToCamelCase(contentType)
			}
			if tag == "" {
				rcd := ResponseContentDefinition{
					ContentType: contentType,
				}
				responseContentDefinitions = append(responseContentDefinitions, rcd)
				continue
			}

			responseTypeName := operationID + statusCode + tag + "Response"
			// The strict-server envelope keeps the bare ...Response name
			// (e.g. "GetPing200JSONResponse"); the hoisted body type is
			// suffixed so the envelope can reference it without colliding
			// (the strict envelope is sometimes a struct that wraps the
			// body in a Body field, which would self-reference if the
			// names matched).
			responseBodyTypeName := responseTypeName + "Body"
			schemaPath := []string{responseBodyTypeName}
			if operationID == "" && isJSONMediaType(contentType) {
				// The model pass declares the types nested in a component's
				// JSON content, such as inline enums, so name them as it does.
				schemaPath = componentResponseSchemaPath(statusCode, response.Content, contentType)
			}
			contentSchema, err := GenerateGoSchema(content.Schema, schemaPath)
			if err != nil {
				return nil, fmt.Errorf("error generating response body definition for %s (%s): %w", responseLabel, contentType, err)
			}

			// Hoist inline response-root schemas that need method-emitting
			// boilerplate (UnionElements / AdditionalProperties) to a
			// synthetic top-level TypeDefinition. The hoisted typedef flows
			// via op.TypeDefinitions (collected in
			// GenerateTypeDefsForOperation) and gets declared once via
			// typedef.tmpl with full union/additionalProperties methods.
			// The strict-server template references it as the body type
			// from the envelope.
			//
			// When the operation came from an externally-ref'd path item,
			// the imported package generated the same hoisted name, so we
			// reference it instead of redeclaring locally.
			//
			// A response that lives in components/responses is named once,
			// by the model pass (GenerateTypesForResponses), and everything
			// else must point at that name rather than hoist a second copy
			// (issue #2539). That applies both when we are generating the
			// component envelopes themselves (operationID is empty and
			// statusCode is the component name) and when an operation
			// reaches the response through `$ref`. The model pass only
			// declares JSON content, so only JSON media types can be
			// redirected this way.
			componentTypeName := ""
			if externalPkg == "" && isJSONMediaType(contentType) {
				switch {
				case responseOrRef.Ref != "":
					// An operation (or another component) reaching a
					// components/responses entry through `$ref`. Resolve the
					// entry so we pick up exactly the name the model pass
					// gave it (x-go-name, resolve-type-name-collisions, ...).
					componentTypeName, err = componentResponseRefTypeName(responseOrRef.Ref, contentType)
				case operationID == "":
					// Generating the component's own envelope.
					componentTypeName, err = componentResponseTypeName(statusCode, responseOrRef, contentType)
				}
				if err != nil {
					return nil, err
				}
			}

			if contentSchema.RefType == "" && (componentTypeName != "" || !IsGoTypeReference(responseOrRef.Ref)) &&
				(len(contentSchema.UnionElements) != 0 || contentSchema.HasAdditionalProperties ||
					(globalState.options.OutputOptions.GenerateTypesForAnonymousSchemas && len(contentSchema.Properties) > 0)) {
				switch {
				case externalPkg != "":
					contentSchema.RefType = fmt.Sprintf("%s.%s", externalPkg, responseBodyTypeName)
				case componentTypeName != "":
					contentSchema.RefType = componentTypeName
				default:
					contentSchema.AdditionalTypes = append(contentSchema.AdditionalTypes, TypeDefinition{
						TypeName: responseBodyTypeName,
						JsonName: responseBodyTypeName,
						Schema:   contentSchema,
						Comment:  fmt.Sprintf("// %s defines the %s response body for %s for %s ContentType.", responseBodyTypeName, goCommentText(statusCode), operationID, contentType),
					})
					contentSchema.RefType = responseBodyTypeName
				}
			}

			rcd := ResponseContentDefinition{
				ContentType: contentType,
				NameTag:     tag,
				Schema:      contentSchema,
			}
			if rcd.usesSchemaReceiver() {
				// A components/responses envelope is embedded in the response
				// struct of each operation that reaches it through $ref, so it
				// is never a method receiver itself. A text envelope is the
				// exception: the operation redeclares it as its receiver type.
				embedded := (operationID == "" || responseOrRef.Ref != "") && !rcd.IsText()
				rcd.NeedsBodyWrapper, err = responseSchemaNeedsBodyWrapper(content.Schema, contentSchema, schemaPath, embedded)
				if err != nil {
					return nil, fmt.Errorf("determining response body representation: %w", err)
				}
			}

			responseContentDefinitions = append(responseContentDefinitions, rcd)
		}

		var responseHeaderDefinitions []ResponseHeaderDefinition
		for _, headerName := range SortedMapKeys(response.Headers) {
			header := response.Headers[headerName]
			contentSchema, err := GenerateGoSchema(header.Value.Schema, []string{})
			if err != nil {
				return nil, fmt.Errorf("error generating response header definition for %s header %q: %w", responseLabel, headerName, err)
			}
			// When the header component itself is an external `$ref` (it lives
			// in another file) and its schema references a named type, that
			// type is generated into the imported package, not this one. The
			// schema `$ref` is written relative to the external file (e.g.
			// "#/components/schemas/ETagSchema"), so GenerateGoSchema resolved
			// it as a bare local name; qualify it with the header's external
			// package so we emit "externalRef0.ETagSchema" instead of an
			// undefined local "ETagSchema" (issue #2060). Guard on the schema
			// being a reference so an external header with an inline primitive
			// schema (e.g. `type: string`) is not turned into
			// "externalRef0.string".
			if header.Value.Schema != nil && header.Value.Schema.Ref != "" {
				ensureExternalRefsInSchema(&contentSchema, header.Ref)
			}
			var nullable bool
			if header.Value.Schema != nil {
				nullable = schemaIsNullable(header.Value.Schema.Value)
			}
			// A header object carries the same style/explode controls as a
			// parameter, but has no `in` field: it is implicitly `in: header`,
			// which defaults to "simple" and explode=false.
			style := header.Value.Style
			if style == "" {
				style = "simple"
			}
			var explode bool
			if header.Value.Explode != nil {
				explode = *header.Value.Explode
			}
			headerDefinition := ResponseHeaderDefinition{
				SpecName:  headerName,
				GoName:    SchemaNameToTypeName(headerName),
				Schema:    contentSchema,
				SpecStyle: style,
				Explode:   explode,
				Required:  header.Value.Required || globalState.options.Compatibility.HeadersImplicitlyRequired,
				Nullable:  nullable,
			}
			if header.Value.Deprecated {
				headerDefinition.Deprecated = true
				if extension, ok := header.Value.Extensions[extDeprecationReason]; ok {
					if r, err := extParseDeprecationReason(extension); err == nil {
						headerDefinition.DeprecationReason = r
					}
				}
			}
			responseHeaderDefinitions = append(responseHeaderDefinitions, headerDefinition)
		}

		rd := ResponseDefinition{
			StatusCode: statusCode,
			Contents:   responseContentDefinitions,
			Headers:    responseHeaderDefinitions,
		}
		if response.Description != nil {
			rd.Description = *response.Description
		}
		if IsGoTypeReference(responseOrRef.Ref) {
			// The strict-server templates embed the reusable envelope of a
			// $ref'd response as <Ref><Tag>Response. strict-responses.tmpl
			// declares that envelope under the component's own name, in whichever
			// package generates the document the component is in. So a ref which
			// is relative to the operation's own document is named after its
			// component, and not by RefPathToGoType: that returns the name of the
			// response's model type, which follows x-go-name and the collision
			// resolver of the root spec, and is a name no envelope is declared
			// under (issues #2746 and #2747).
			refParts := strings.Split(responseOrRef.Ref, "/")
			componentName := SchemaNameToTypeName(refParts[len(refParts)-1])

			var refType string
			switch {
			case !strings.HasPrefix(responseOrRef.Ref, "#"):
				// The ref names another file, and RefPathToGoType qualifies the
				// name with that file's package.
				var err error
				refType, err = RefPathToGoType(responseOrRef.Ref)
				if err != nil {
					return nil, fmt.Errorf("error turning reference (%s) into a Go type: %w", responseOrRef.Ref, err)
				}
			case externalPkg != "":
				// The operation came from an externally-ref'd path item, so its
				// own document is the external file, and the response lives in
				// the imported package (issue #2308).
				refType = fmt.Sprintf("%s.%s", externalPkg, componentName)
			default:
				// Only a whole component has an envelope. RefPathToGoType is
				// called for its check of that, not for the name it returns.
				if _, err := RefPathToGoType(responseOrRef.Ref); err != nil {
					return nil, fmt.Errorf("error turning reference (%s) into a Go type: %w", responseOrRef.Ref, err)
				}
				refType = componentName
			}
			// Check if this ref is already used by another response definition. If not use the ref
			// If we let multiple response definitions alias to same response it will break the type switch
			// so only the first response will use the ref, other will generate new structs
			if _, ok := refSet[refType]; !ok {
				rd.Ref = refType
				refSet[refType] = struct{}{}
			}
			// Ensure content schemas get the external ref qualifier so that
			// non-fixed status code paths (e.g. "default") emit the qualified type.
			for i, rcd := range rd.Contents {
				ensureExternalRefsInSchema(&rcd.Schema, responseOrRef.Ref)
				rd.Contents[i] = rcd
			}
		}
		responseDefinitions = append(responseDefinitions, rd)
	}

	return responseDefinitions, nil
}

func GenerateTypeDefsForOperation(op OperationDefinition) []TypeDefinition {
	var typeDefs []TypeDefinition
	// Start with the params object itself
	if len(op.Params()) != 0 {
		typeDefs = append(typeDefs, GenerateParamsTypes(op)...)
	}

	// Now, go through all the additional types we need to declare. Skip
	// parameters shared at the path-item level: their helper types are
	// declared once for the path item (see sharedParameterTypeDefs), not once
	// per operation, which would redeclare them (issue #2090).
	for _, param := range op.AllParams() {
		if param.Shared {
			continue
		}
		typeDefs = append(typeDefs, param.Schema.AdditionalTypes...)
	}

	// Types hoisted out of bodies (inline union members, nested objects, ...)
	// are rendered by the same template as the parameter types, whose default
	// comment says "defines parameters for"; describe them as models instead.
	for _, body := range op.Bodies {
		typeDefs = append(typeDefs, withModelComments(body.Schema.AdditionalTypes)...)
	}

	for _, resp := range op.Responses {
		for _, content := range resp.Contents {
			typeDefs = append(typeDefs, withModelComments(content.Schema.AdditionalTypes)...)
		}
	}
	return typeDefs
}

// operationTypeDefs returns the types to declare for op: those which
// GenerateTypeDefsForOperation finds, and the types nested in the schema of a
// response which the client decodes into its own type, such as an inline enum
// in an XML, YAML or HAL+JSON response. No server names those the way the
// client does, yet their enum constants and methods are generated, so they have
// to be declared as well (issue #2750). A type which is declared already under
// the same name is not repeated.
func operationTypeDefs(op *OperationDefinition) ([]TypeDefinition, error) {
	typeDefs := GenerateTypeDefsForOperation(*op)

	declared := make(map[string]bool, len(op.TypeDefinitions)+len(typeDefs))
	for _, td := range op.TypeDefinitions {
		declared[td.TypeName] = true
	}
	for _, td := range typeDefs {
		declared[td.TypeName] = true
	}

	responseTypes, err := op.GetResponseTypeDefinitions()
	if err != nil {
		return nil, err
	}
	for _, rd := range responseTypes {
		for _, td := range withModelComments(rd.AdditionalTypeDefinitions) {
			if declared[td.TypeName] {
				continue
			}
			declared[td.TypeName] = true
			typeDefs = append(typeDefs, td)
		}
	}
	return typeDefs, nil
}

// withModelComments returns copies of typeDefs in which every type without a
// Comment gets the doc comment component schemas get, "X defines model for Y.".
func withModelComments(typeDefs []TypeDefinition) []TypeDefinition {
	out := make([]TypeDefinition, len(typeDefs))
	for i, td := range typeDefs {
		if td.Comment == "" {
			td.Comment = fmt.Sprintf("// %s defines model for %s.", td.TypeName, goCommentText(td.JsonName))
		}
		out[i] = td
	}
	return out
}

// GenerateParamsTypes defines the schema for a parameters definition object
// which encapsulates all the query, header and cookie parameters for an operation.
func GenerateParamsTypes(op OperationDefinition) []TypeDefinition {
	var typeDefs []TypeDefinition

	objectParams := op.QueryParams
	objectParams = append(objectParams, op.HeaderParams...)
	objectParams = append(objectParams, op.CookieParams...)

	typeName := op.OperationId + "Params"

	s := Schema{}
	for _, param := range objectParams {
		pSchema := param.Schema
		param.Style()
		if pSchema.HasAdditionalProperties {
			propRefName := strings.Join([]string{typeName, param.GoName()}, "_")
			pSchema.RefType = propRefName
			typeDefs = append(typeDefs, TypeDefinition{
				TypeName: propRefName,
				Schema:   param.Schema,
			})
		}
		// Merge extensions, in order of increasing precedence:
		//   1. extensions on the referenced schema (param.Spec.Schema.Value)
		//   2. extensions placed as siblings of a $ref inside the
		//      parameter's schema (param.Spec.Schema.Extensions)
		//   3. extensions on the Parameter object itself
		extensions := make(map[string]any)
		if param.Spec.Schema != nil {
			maps.Copy(extensions, combinedSchemaExtensions(param.Spec.Schema))
		}
		maps.Copy(extensions, param.Spec.Extensions)
		prop := Property{
			Description:  param.Spec.Description,
			SpecName:     param.SpecName,
			Required:     param.Required,
			Schema:       pSchema,
			NeedsFormTag: param.Style() == "form",
			Extensions:   extensions,
			Deprecated:   param.Spec.Deprecated,
			// The field is read as params.<GoName> by the client and the
			// servers, so that is its name. Deriving it again from the
			// property would not always give the same one: the extensions
			// above include those of the parameter's schema, whose x-go-name
			// names the schema's type and not this field.
			resolvedGoFieldName: param.GoName(),
		}
		s.Properties = append(s.Properties, prop)
	}

	s.GoType = GenStructFromSchema(s)

	td := TypeDefinition{
		TypeName: typeName,
		Schema:   s,
	}
	return append(typeDefs, td)
}

// GenerateTypesForOperations generates code for all types produced within operations
func GenerateTypesForOperations(t *template.Template, ops []OperationDefinition) (string, error) {
	var buf bytes.Buffer
	w := bufio.NewWriter(&buf)

	addTypes, err := GenerateTemplates([]string{"param-types.tmpl", "request-bodies.tmpl"}, t, ops)
	if err != nil {
		return "", fmt.Errorf("error generating type boilerplate for operations: %w", err)
	}
	if _, err := w.WriteString(addTypes); err != nil {
		return "", fmt.Errorf("error writing boilerplate to buffer: %w", err)
	}

	if err = w.Flush(); err != nil {
		return "", fmt.Errorf("error flushing output buffer for server interface: %w", err)
	}

	return buf.String(), nil
}

// sortOperationsBySpecOrder returns a copy of ops reordered to follow the
// order paths are declared in the spec (by source line, OperationDefinition
// .SpecOrder), with a stable fallback to the incoming order when source
// locations are unavailable (e.g. an in-memory spec) or shared by several
// operations (the methods of one path). This is used only for route
// registration (issue #1887); the rest of the pipeline keeps the sorted
// order so name-collision resolution and type emission are unaffected.
func sortOperationsBySpecOrder(ops []OperationDefinition) []OperationDefinition {
	out := make([]OperationDefinition, len(ops))
	copy(out, ops)
	slices.SortStableFunc(out, func(a, b OperationDefinition) int {
		return a.SpecOrder - b.SpecOrder
	})
	return out
}

// sortOperationsLexicographically returns a copy of ops sorted by path then
// method, reproducing the historical (pre-#1887) route-registration order in
// which OperationDefinitions gathers paths. It is a stable no-op on an
// already-gathered slice, but re-sorts explicitly so the ordering does not
// depend on the caller's input.
func sortOperationsLexicographically(ops []OperationDefinition) []OperationDefinition {
	out := make([]OperationDefinition, len(ops))
	copy(out, ops)
	slices.SortStableFunc(out, func(a, b OperationDefinition) int {
		if c := cmp.Compare(a.Path, b.Path); c != 0 {
			return c
		}
		return cmp.Compare(a.Method, b.Method)
	})
	return out
}

// operationsInRegistrationOrder returns ops in the order route handlers should
// be registered. By default this follows spec-declaration order (issue #1887);
// when the sort-handler-registrations compatibility flag is set it restores the
// historical lexicographic order.
func operationsInRegistrationOrder(ops []OperationDefinition) []OperationDefinition {
	if globalState.options.Compatibility.SortHandlerRegistrations {
		return sortOperationsLexicographically(ops)
	}
	return sortOperationsBySpecOrder(ops)
}

// GenerateIrisServer generates all the go code for the ServerInterface as well as
// all the wrapper functions around our handlers.
func GenerateIrisServer(t *template.Template, operations []OperationDefinition) (string, error) {
	var buf bytes.Buffer
	if err := GenerateTemplatesIntoBuffer(&buf, []string{"server-interface.tmpl", "iris/iris-middleware.tmpl"}, t, operations); err != nil {
		return "", err
	}
	// Route registration follows spec-declaration order (issue #1887).
	if err := GenerateTemplatesIntoBuffer(&buf, []string{"iris/iris-handler.tmpl"}, t, operationsInRegistrationOrder(operations)); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// GenerateChiServer generates all the go code for the ServerInterface as well as
// all the wrapper functions around our handlers.
func GenerateChiServer(t *template.Template, operations []OperationDefinition) (string, error) {
	var buf bytes.Buffer
	if err := GenerateTemplatesIntoBuffer(&buf, []string{"server-interface.tmpl", "server-middleware.tmpl"}, t, operations); err != nil {
		return "", err
	}
	// Route registration follows spec-declaration order (issue #1887).
	if err := GenerateTemplatesIntoBuffer(&buf, []string{"server-handler.tmpl"}, t, operationsInRegistrationOrder(operations)); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// GenerateFiberServer generates all the go code for the ServerInterface as well as
// all the wrapper functions around our handlers.
func GenerateFiberServer(t *template.Template, operations []OperationDefinition) (string, error) {
	var buf bytes.Buffer
	if err := GenerateTemplatesIntoBuffer(&buf, []string{"server-interface.tmpl", "fiber/fiber-middleware.tmpl"}, t, operations); err != nil {
		return "", err
	}
	// Route registration follows spec-declaration order (issue #1887).
	if err := GenerateTemplatesIntoBuffer(&buf, []string{"fiber-handler.tmpl"}, t, operationsInRegistrationOrder(operations)); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// GenerateFiberV3Server generates all the go code for the ServerInterface as well as
// all the wrapper functions around our handlers.
func GenerateFiberV3Server(t *template.Template, operations []OperationDefinition) (string, error) {
	var buf bytes.Buffer
	if err := GenerateTemplatesIntoBuffer(&buf, []string{"server-interface.tmpl", "fiber/fiber-middleware.tmpl"}, t, operations); err != nil {
		return "", err
	}
	// Route registration follows spec-declaration order (issue #1887).
	if err := GenerateTemplatesIntoBuffer(&buf, []string{"fiber-handler.tmpl"}, t, operationsInRegistrationOrder(operations)); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// GenerateEchoServer generates all the go code for the ServerInterface as well as
// all the wrapper functions around our handlers.
func GenerateEchoServer(t *template.Template, operations []OperationDefinition) (string, error) {
	var buf bytes.Buffer
	if err := GenerateTemplatesIntoBuffer(&buf, []string{"server-interface.tmpl", "echo/echo-wrappers.tmpl"}, t, operations); err != nil {
		return "", err
	}
	// Route registration follows spec-declaration order (issue #1887).
	registerData := EchoRegisterTemplateData{RouteReturnType: "*echo.Route", Operations: operationsInRegistrationOrder(operations)}
	if err := GenerateTemplatesIntoBuffer(&buf, []string{"echo/echo-register.tmpl"}, t, registerData); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// GenerateEcho5Server generates all the go code for the ServerInterface as well as
// all the wrapper functions around our handlers.
func GenerateEcho5Server(t *template.Template, operations []OperationDefinition) (string, error) {
	var buf bytes.Buffer
	if err := GenerateTemplatesIntoBuffer(&buf, []string{"server-interface.tmpl", "echo/echo-wrappers.tmpl"}, t, operations); err != nil {
		return "", err
	}
	// Route registration follows spec-declaration order (issue #1887).
	// Echo v5's EchoRouter methods return echo.RouteInfo instead of v4's
	// *echo.Route; the shared echo/echo-register.tmpl is parameterized on
	// that return type.
	registerData := EchoRegisterTemplateData{RouteReturnType: "echo.RouteInfo", Operations: operationsInRegistrationOrder(operations)}
	if err := GenerateTemplatesIntoBuffer(&buf, []string{"echo/echo-register.tmpl"}, t, registerData); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// GenerateGinServer generates all the go code for the ServerInterface as well as
// all the wrapper functions around our handlers.
func GenerateGinServer(t *template.Template, operations []OperationDefinition) (string, error) {
	var buf bytes.Buffer
	if err := GenerateTemplatesIntoBuffer(&buf, []string{"server-interface.tmpl", "gin/gin-wrappers.tmpl"}, t, operations); err != nil {
		return "", err
	}
	// Route registration follows spec-declaration order (issue #1887).
	if err := GenerateTemplatesIntoBuffer(&buf, []string{"gin/gin-register.tmpl"}, t, operationsInRegistrationOrder(operations)); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// GenerateGorillaServer generates all the go code for the ServerInterface as well as
// all the wrapper functions around our handlers.
func GenerateGorillaServer(t *template.Template, operations []OperationDefinition) (string, error) {
	var buf bytes.Buffer
	if err := GenerateTemplatesIntoBuffer(&buf, []string{"server-interface.tmpl", "server-middleware.tmpl"}, t, operations); err != nil {
		return "", err
	}
	// Route registration follows spec-declaration order (issue #1887).
	if err := GenerateTemplatesIntoBuffer(&buf, []string{"server-handler.tmpl"}, t, operationsInRegistrationOrder(operations)); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// GenerateStdHTTPServer generates all the go code for the ServerInterface as well as
// all the wrapper functions around our handlers.
func GenerateStdHTTPServer(t *template.Template, operations []OperationDefinition) (string, error) {
	var buf bytes.Buffer
	if err := GenerateTemplatesIntoBuffer(&buf, []string{"server-interface.tmpl", "server-middleware.tmpl"}, t, operations); err != nil {
		return "", err
	}
	// Route registration follows spec-declaration order (issue #1887).
	if err := GenerateTemplatesIntoBuffer(&buf, []string{"server-handler.tmpl"}, t, operationsInRegistrationOrder(operations)); err != nil {
		return "", err
	}
	return buf.String(), nil
}

func GenerateStrictServer(t *template.Template, serverTemplates map[string]*template.Template, operations []OperationDefinition, opts Configuration) (string, error) {

	// Each strict framework renders its interface + glue templates against a
	// specific template tree: the base tree for frameworks that use the
	// skeleton/base defaults, or a per-framework clone (from serverTemplates)
	// for those that override strict hooks -- fiber v3 swaps the fiber context
	// type from *fiber.Ctx to fiber.Ctx via the fiber.ctxType hook, so its
	// interface template must render against the fiber v3 clone.
	type strictTarget struct {
		enabled       bool
		tree          *template.Template
		interfaceTmpl string
		glueTmpl      string
	}

	targets := []strictTarget{
		{opts.Generate.ChiServer || opts.Generate.GorillaServer || opts.Generate.StdHTTPServer, t, "strict/strict-interface.tmpl", "strict/strict-http.tmpl"},
		{opts.Generate.EchoServer, t, "strict/strict-interface.tmpl", "strict/strict-echo.tmpl"},
		{opts.Generate.GinServer, t, "strict/strict-interface.tmpl", "strict/strict-gin.tmpl"},
		{opts.Generate.FiberServer, t, "strict/strict-fiber-interface.tmpl", "strict/strict-fiber.tmpl"},
		{opts.Generate.FiberV3Server, serverTemplates["fiberv3"], "strict/strict-fiber-interface.tmpl", "strict/strict-fiber.tmpl"},
		{opts.Generate.IrisServer, t, "strict/strict-iris-interface.tmpl", "strict/strict-iris.tmpl"},
		{opts.Generate.Echo5Server, serverTemplates["echo5"], "strict/strict-interface.tmpl", "strict/strict-echo.tmpl"},
	}

	// Configuration.Validate() enforces that at most one server type is
	// enabled, so at most one target can be enabled here. Enforce the same
	// invariant for direct callers of this exported function: every interface
	// template declares the same package-level names (StrictServerInterface,
	// <Op>RequestObject, <Op>ResponseObject), with visitor signatures that
	// differ per framework, so emitting more than one target can never
	// compile. (chi/gorilla/stdhttp form a single target: they share both
	// templates, so any one of them yields identical output.)
	var chosen *strictTarget
	for i := range targets {
		if !targets[i].enabled {
			continue
		}
		if chosen != nil {
			return "", fmt.Errorf("only one server type is supported at a time for strict server generation")
		}
		chosen = &targets[i]
	}
	if chosen == nil {
		return "", nil
	}
	return GenerateTemplates([]string{chosen.interfaceTmpl, chosen.glueTmpl}, chosen.tree, operations)
}

func GenerateStrictResponses(t *template.Template, responses []ResponseDefinition) (string, error) {
	return GenerateTemplates([]string{"strict/strict-responses.tmpl"}, t, responses)
}

// GenerateClient uses the template engine to generate the function which registers our wrappers
// as Echo path handlers.
func GenerateClient(t *template.Template, ops []OperationDefinition) (string, error) {
	return GenerateTemplates([]string{"client.tmpl"}, t, ops)
}

// GenerateClientWithResponses generates a client which extends the basic client which does response
// unmarshaling.
func GenerateClientWithResponses(t *template.Template, ops []OperationDefinition) (string, error) {
	return GenerateTemplates([]string{"client-with-responses.tmpl"}, t, ops)
}

// GenerateWebhookInitiator generates the WebhookInitiator -- the
// client-side analog for OpenAPI 3.1 webhooks. It mirrors the path
// Client (struct + options + per-method calls + request builders) but
// takes the target URL per-call instead of from a stored Server field.
// The caller passes only the webhook OperationDefinitions (gathered via
// WebhookOperationDefinitions); path operations are emitted by the
// regular Client templates.
func GenerateWebhookInitiator(t *template.Template, webhookOps []OperationDefinition) (string, error) {
	data, err := NewInitiatorTemplateData("Webhook", webhookOps)
	if err != nil {
		return "", err
	}
	return GenerateTemplates([]string{"initiator.tmpl"}, t, data)
}

// GenerateCallbackInitiator generates the CallbackInitiator -- the
// client-side analog for OpenAPI callbacks. Structurally identical to
// GenerateWebhookInitiator but takes the callback OperationDefinitions
// gathered via CallbackOperationDefinitions, which walk paths/operations/
// callbacks rather than spec.Webhooks.
func GenerateCallbackInitiator(t *template.Template, callbackOps []OperationDefinition) (string, error) {
	data, err := NewInitiatorTemplateData("Callback", callbackOps)
	if err != nil {
		return "", err
	}
	return GenerateTemplates([]string{"initiator.tmpl"}, t, data)
}

// GenerateStdHTTPReceiver renders the merged stdhttp receiver template
// (used for both webhook and callback receivers). The caller selects
// between them by passing prefix "Webhook" or "Callback" along with the
// matching OperationDefinitions. The template emits a {Prefix}Receiver
// interface plus per-operation {Op}{Prefix}Handler factories with
// query/header parameter binding inline (matching the param-binding
// machinery used by the path-server middleware).
func GenerateStdHTTPReceiver(t *template.Template, prefix string, ops []OperationDefinition) (string, error) {
	return GenerateTemplates([]string{"receiver-stdlib.tmpl"}, t, NewReceiverTemplateData(prefix, ops))
}

// GenerateChiReceiver renders the chi receiver template. Chi shares
// stdhttp's (w, r) handler signature, so it renders the same shared
// receiver-stdlib.tmpl template.
func GenerateChiReceiver(t *template.Template, prefix string, ops []OperationDefinition) (string, error) {
	return GenerateTemplates([]string{"receiver-stdlib.tmpl"}, t, NewReceiverTemplateData(prefix, ops))
}

// GenerateGorillaReceiver renders the gorilla/mux receiver template.
// Gorilla shares stdhttp's (w, r) handler signature, so it renders the
// same shared receiver-stdlib.tmpl template.
func GenerateGorillaReceiver(t *template.Template, prefix string, ops []OperationDefinition) (string, error) {
	return GenerateTemplates([]string{"receiver-stdlib.tmpl"}, t, NewReceiverTemplateData(prefix, ops))
}

// GenerateEchoReceiver renders the echo (v4) receiver template. Echo's
// handler shape is `(ctx echo.Context) error`, and binding errors are
// returned via echo.NewHTTPError so echo's framework error chain
// reports them as 400 -- there's no errHandler argument like the
// stdhttp receiver factory has.
func GenerateEchoReceiver(t *template.Template, prefix string, ops []OperationDefinition) (string, error) {
	data := NewReceiverTemplateData(prefix, ops)
	data.CtxType = "echo.Context"
	return GenerateTemplates([]string{"echo/echo-receiver.tmpl"}, t, data)
}

// GenerateEcho5Receiver renders the shared echo receiver template with
// echo v5's `*echo.Context` (pointer) context type -- the only API
// difference between echo v4 and v5 that affects the receiver.
func GenerateEcho5Receiver(t *template.Template, prefix string, ops []OperationDefinition) (string, error) {
	data := NewReceiverTemplateData(prefix, ops)
	data.CtxType = "*echo.Context"
	return GenerateTemplates([]string{"echo/echo-receiver.tmpl"}, t, data)
}

// GenerateGinReceiver renders the gin receiver template. Gin's handler
// shape is `(c *gin.Context)` (no error return); binding errors abort
// with c.JSON(400, gin.H{"error": ...}). Per-handler middleware is not
// generated here -- gin's idiom prefers engine .Use() composition.
func GenerateGinReceiver(t *template.Template, prefix string, ops []OperationDefinition) (string, error) {
	return GenerateTemplates([]string{"gin/gin-receiver.tmpl"}, t, NewReceiverTemplateData(prefix, ops))
}

// GenerateFiberReceiver renders the fiber (v2) receiver template.
// Fiber's handler shape is `(c *fiber.Ctx) error`; binding errors are
// returned via fiber.NewError so fiber's error chain reports them as
// 400. Per-handler middleware is not generated; use fiber.App.Use().
func GenerateFiberReceiver(t *template.Template, prefix string, ops []OperationDefinition) (string, error) {
	data := NewReceiverTemplateData(prefix, ops)
	data.CtxType = "*fiber.Ctx"
	return GenerateTemplates([]string{"fiber/fiber-receiver.tmpl"}, t, data)
}

// GenerateFiberV3Receiver renders the shared fiber receiver template with
// fiber v3's `fiber.Ctx` (interface, by value) context type -- the only
// API difference between fiber v2 and v3 that affects the receiver.
func GenerateFiberV3Receiver(t *template.Template, prefix string, ops []OperationDefinition) (string, error) {
	data := NewReceiverTemplateData(prefix, ops)
	data.CtxType = "fiber.Ctx"
	return GenerateTemplates([]string{"fiber/fiber-receiver.tmpl"}, t, data)
}

// GenerateIrisReceiver renders the iris receiver template. Iris's
// handler shape is `(ctx iris.Context)` (no error return); binding
// errors set ctx.StatusCode(400) plus ctx.WriteString and return.
// Per-handler middleware is not generated; use app.Use() at the
// engine or Party level.
func GenerateIrisReceiver(t *template.Template, prefix string, ops []OperationDefinition) (string, error) {
	return GenerateTemplates([]string{"iris/iris-receiver.tmpl"}, t, NewReceiverTemplateData(prefix, ops))
}

// GenerateTemplatesIntoBuffer executes the named templates against ops and
// writes the results to buf, separating consecutive templates with a newline.
// Rendering into a caller-owned buffer lets a caller compose several passes —
// e.g. feeding spec-ordered operations to the registration template while the
// rest of a server uses the pipeline's default order (issue #1887).
func GenerateTemplatesIntoBuffer(buf *bytes.Buffer, templates []string, t *template.Template, ops any) error {
	for i, tmpl := range templates {
		if i > 0 {
			buf.WriteString("\n")
		}
		if err := t.ExecuteTemplate(buf, tmpl, ops); err != nil {
			return fmt.Errorf("error generating %s: %s", tmpl, err)
		}
	}
	return nil
}

// GenerateTemplates used to generate templates
func GenerateTemplates(templates []string, t *template.Template, ops any) (string, error) {
	var buf bytes.Buffer
	if err := GenerateTemplatesIntoBuffer(&buf, templates, t, ops); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// CombineOperationParameters combines the Parameters defined at a global level (Parameters defined for all methods on a given path) with the Parameters defined at a local level (Parameters defined for a specific path), preferring the locally defined parameter over the global one
func CombineOperationParameters(globalParams []ParameterDefinition, localParams []ParameterDefinition) ([]ParameterDefinition, error) {
	allParams := make([]ParameterDefinition, 0, len(globalParams)+len(localParams))
	dupCheck := make(map[string]map[string]string)
	for _, p := range localParams {
		if dupCheck[p.In] == nil {
			dupCheck[p.In] = make(map[string]string)
		}
		if _, exist := dupCheck[p.In][p.SpecName]; !exist {
			dupCheck[p.In][p.SpecName] = "local"
			allParams = append(allParams, p)
		} else {
			return nil, fmt.Errorf("duplicate local parameter %s/%s", p.In, p.SpecName)
		}
	}
	for _, p := range globalParams {
		if dupCheck[p.In] == nil {
			dupCheck[p.In] = make(map[string]string)
		}
		if t, exist := dupCheck[p.In][p.SpecName]; !exist {
			dupCheck[p.In][p.SpecName] = "global"
			allParams = append(allParams, p)
		} else if t == "global" {
			return nil, fmt.Errorf("duplicate global parameter %s/%s", p.In, p.SpecName)
		}
	}

	return allParams, nil
}
