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
	"bytes"
	"errors"
	"cmp"
	"fmt"
	"go/token"
	"maps"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/getkin/kin-openapi/openapi3"
)

var (
	pathParamRE    *regexp.Regexp
	predeclaredSet map[string]struct{}
	separatorSet   map[rune]struct{}
	nameNormalizer NameNormalizer = ToCamelCase
)

type NameNormalizerFunction string

const (
	// NameNormalizerFunctionUnset is the default case, where the `name-normalizer` option hasn't been set. This will use the `ToCamelCase` function.
	//
	// See the docs for `NameNormalizerFunctionToCamelCase` for more details.
	NameNormalizerFunctionUnset NameNormalizerFunction = ""
	// NameNormalizerFunctionToCamelCase will use the `ToCamelCase` function.
	//
	// For instance:
	//
	// - `getHttpPet`   => `GetHttpPet`
	// - `OneOf2things` => `OneOf2things`
	NameNormalizerFunctionToCamelCase NameNormalizerFunction = "ToCamelCase"
	// NameNormalizerFunctionToCamelCaseWithDigits will use the `NameNormalizerFunctionToCamelCaseWithDigits` function.
	//
	// For instance:
	//
	// - `getHttpPet`   => `GetHttpPet`
	// - `OneOf2things` => `OneOf2Things`
	NameNormalizerFunctionToCamelCaseWithDigits NameNormalizerFunction = "ToCamelCaseWithDigits"
	// NameNormalizerFunctionToCamelCaseWithInitialisms will use the `NameNormalizerFunctionToCamelCaseWithInitialisms` function.
	//
	// For instance:
	//
	// - `getHttpPet`   => `GetHTTPPet`
	// - `OneOf2things` => `OneOf2things`
	NameNormalizerFunctionToCamelCaseWithInitialisms NameNormalizerFunction = "ToCamelCaseWithInitialisms"
)

// NameNormalizer is a function that takes a type name, and returns that type name converted into a different format.
//
// This may be an Operation ID i.e. `retrieveUserRequests` or a Schema name i.e. `BigBlockOfCheese`
//
// NOTE: this must return a string that can be used as a valid Go type name
type NameNormalizer func(string) string

type NameNormalizerMap map[NameNormalizerFunction]NameNormalizer

func (m NameNormalizerMap) Options() []string {
	options := make([]string, 0, len(m))

	for key := range NameNormalizers {
		options = append(options, string(key))
	}

	slices.Sort(options)

	return options
}

// NameNormalizers contains the valid options for `NameNormalizerFunction`s that `oapi-codegen` supports.
//
// If you are calling `oapi-codegen` as a library, this allows you to specify your own normalisation types before generating code.
var NameNormalizers = NameNormalizerMap{
	NameNormalizerFunctionUnset:                      ToCamelCase,
	NameNormalizerFunctionToCamelCase:                ToCamelCase,
	NameNormalizerFunctionToCamelCaseWithDigits:      ToCamelCaseWithDigits,
	NameNormalizerFunctionToCamelCaseWithInitialisms: ToCamelCaseWithInitialisms,
}

func init() {
	pathParamRE = regexp.MustCompile(`{[.;?]?([^{}*]+)\*?}`)

	predeclaredIdentifiers := []string{
		// Types
		"bool",
		"byte",
		"complex64",
		"complex128",
		"error",
		"float32",
		"float64",
		"int",
		"int8",
		"int16",
		"int32",
		"int64",
		"rune",
		"string",
		"uint",
		"uint8",
		"uint16",
		"uint32",
		"uint64",
		"uintptr",
		// Constants
		"true",
		"false",
		"iota",
		// Zero value
		"nil",
		// Functions
		"append",
		"cap",
		"close",
		"complex",
		"copy",
		"delete",
		"imag",
		"len",
		"make",
		"new",
		"panic",
		"print",
		"println",
		"real",
		"recover",
	}
	predeclaredSet = map[string]struct{}{}
	for _, id := range predeclaredIdentifiers {
		predeclaredSet[id] = struct{}{}
	}

	separators := "-#@!$&=.+:;_~ (){}[]"
	separatorSet = map[rune]struct{}{}
	for _, r := range separators {
		separatorSet[r] = struct{}{}
	}
}

// UppercaseFirstCharacter Uppercases the first character in a string. This assumes UTF-8, so we have
// to be careful with unicode, don't treat it as a byte array.
func UppercaseFirstCharacter(str string) string {
	if str == "" {
		return ""
	}
	runes := []rune(str)
	runes[0] = unicode.ToUpper(runes[0])
	return string(runes)
}

// Uppercase the first character in a identifier with pkg name. This assumes UTF-8, so we have
// to be careful with unicode, don't treat it as a byte array.
func UppercaseFirstCharacterWithPkgName(str string) string {
	if str == "" {
		return ""
	}

	segs := strings.Split(str, ".")
	var prefix string
	if len(segs) == 2 {
		prefix = segs[0] + "."
		str = segs[1]
	}
	runes := []rune(str)
	runes[0] = unicode.ToUpper(runes[0])
	return prefix + string(runes)
}

// LowercaseFirstCharacter Lowercases the first character in a string. This assumes UTF-8, so we have
// to be careful with unicode, don't treat it as a byte array.
func LowercaseFirstCharacter(str string) string {
	if str == "" {
		return ""
	}
	runes := []rune(str)
	runes[0] = unicode.ToLower(runes[0])
	return string(runes)
}

// Lowercase the first upper characters in a string for case of abbreviation.
// This assumes UTF-8, so we have to be careful with unicode, don't treat it as a byte array.
func LowercaseFirstCharacters(str string) string {
	if str == "" {
		return ""
	}

	runes := []rune(str)

	for i := range runes {
		next := i + 1
		if i != 0 && next < len(runes) && unicode.IsLower(runes[next]) {
			break
		}

		runes[i] = unicode.ToLower(runes[i])
	}

	return string(runes)
}

// ToCamelCase will convert query-arg style strings to CamelCase. We will
// use `., -, +, :, ;, _, ~, ' ', (, ), {, }, [, ]` as valid delimiters for words.
// So, "word.word-word+word:word;word_word~word word(word)word{word}[word]"
// would be converted to WordWordWordWordWordWordWordWordWordWordWordWordWord
func ToCamelCase(str string) string {
	s := strings.Trim(str, " ")

	var n strings.Builder
	capNext := true
	for _, v := range s {
		if unicode.IsUpper(v) {
			n.WriteString(string(v))
		}
		if unicode.IsDigit(v) {
			n.WriteString(string(v))
		}
		if unicode.IsLower(v) {
			if capNext {
				n.WriteString(strings.ToUpper(string(v)))
			} else {
				n.WriteString(string(v))
			}
		}
		_, capNext = separatorSet[v]
	}
	return n.String()
}

// ToCamelCaseWithDigits function will convert query-arg style strings to CamelCase. We will
// use `., -, +, :, ;, _, ~, ' ', (, ), {, }, [, ]` as valid delimiters for words.
// The difference of ToCamelCase that letter after a number becomes capitalized.
// So, "word.word-word+word:word;word_word~word word(word)word{word}[word]3word"
// would be converted to WordWordWordWordWordWordWordWordWordWordWordWordWord3Word
func ToCamelCaseWithDigits(s string) string {
	res := bytes.NewBuffer(nil)
	capNext := true
	for _, v := range s {
		if unicode.IsUpper(v) {
			res.WriteRune(v)
			capNext = false
			continue
		}
		if unicode.IsDigit(v) {
			res.WriteRune(v)
			capNext = true
			continue
		}
		if unicode.IsLower(v) {
			if capNext {
				res.WriteRune(unicode.ToUpper(v))
			} else {
				res.WriteRune(v)
			}
			capNext = false
			continue
		}
		capNext = true
	}
	return res.String()
}

// ToCamelCaseWithInitialisms function will convert query-arg style strings to CamelCase with initialisms in uppercase.
// So, httpOperationId would be converted to HTTPOperationID
func ToCamelCaseWithInitialisms(s string) string {
	parts := camelCaseMatchParts.FindAllString(ToCamelCaseWithDigits(s), -1)
	for i := range parts {
		if v, ok := globalState.initialismsMap[strings.ToLower(parts[i])]; ok {
			parts[i] = v
		}
	}
	return strings.Join(parts, "")
}

var camelCaseMatchParts = regexp.MustCompile(`[\p{Lu}\d]+([\p{Ll}\d]+|$)`)

var initialismsList = []string{
	"ACL", "API", "ASCII", "CPU", "CSS", "DNS", "EOF", "GUID", "HTML", "HTTP", "HTTPS", "ID", "IP", "JSON",
	"QPS", "RAM", "RPC", "SLA", "SMTP", "SQL", "SSH", "TCP", "TLS", "TTL", "UDP", "UI", "GID", "UID", "UUID",
	"URI", "URL", "UTF8", "VM", "XML", "XMPP", "XSRF", "XSS", "SIP", "RTP", "AMQP", "DB", "TS",
}

// targetWordRegex is a regex that matches all initialisms.
var targetWordRegex *regexp.Regexp

func makeInitialismsMap(additionalInitialisms []string) map[string]string {
	l := append(initialismsList, additionalInitialisms...)

	m := make(map[string]string, len(l))
	for i := range l {
		m[strings.ToLower(l[i])] = l[i]
	}

	// Create a regex to match the initialisms
	targetWordRegex = regexp.MustCompile(`(?i)(` + strings.Join(l, "|") + `)`)

	return m
}

func ToCamelCaseWithInitialism(str string) string {
	return replaceInitialism(ToCamelCase(str))
}

func replaceInitialism(s string) string {
	// These strings do not apply CamelCase
	// Do not do CamelCase when these characters match when the preceding character is lowercase
	return targetWordRegex.ReplaceAllStringFunc(s, func(s string) string {
		// If the preceding character is lowercase, do not do CamelCase
		if unicode.IsLower(rune(s[0])) {
			return s
		}
		return strings.ToUpper(s)
	})
}

// mediaTypeToCamelCase converts a media type to a PascalCase representation
func mediaTypeToCamelCase(s string) string {
	// ToCamelCase doesn't - and won't - add `/` to the characters it'll allow word boundary
	s = strings.Replace(s, "/", "_", 1)
	// including a _ to make sure that these are treated as word boundaries by `ToCamelCase`
	s = strings.Replace(s, "*", "Wildcard_", 1)
	s = strings.Replace(s, "+", "Plus_", 1)

	return ToCamelCaseWithInitialism(s)
}

// SortedMapKeys takes a map with keys of type string and returns a slice of those
// keys sorted lexicographically.
func SortedMapKeys[T any](m map[string]T) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// SortedSchemaKeys returns the keys of the given SchemaRef dictionary in sorted
// order, since Golang scrambles dictionary keys. This isn't a generic key sort, because
// we support an extension to grant specific orders to schemas to help control output
// ordering.
func SortedSchemaKeys(dict map[string]*openapi3.SchemaRef) []string {
	keys := make([]string, len(dict))
	orders := make(map[string]int64, len(dict))
	i := 0

	for key, v := range dict {
		keys[i], orders[key] = key, int64(len(dict))
		i++

		if order, ok := schemaXOrder(v); ok {
			orders[key] = order
		}
	}

	slices.SortFunc(keys, func(a, b string) int {
		return cmp.Or(
			cmp.Compare(orders[a], orders[b]),
			cmp.Compare(a, b),
		)
	})
	return keys
}

func schemaXOrder(v *openapi3.SchemaRef) (int64, bool) {
	if v == nil {
		return 0, false
	}

	// YAML parsing picks up the x-order as a float64
	if order, ok := v.Extensions[extOrder].(float64); ok {
		return int64(order), true
	}

	if v.Value == nil {
		return 0, false
	}

	// if v.Value is set, then this is actually a `$ref`, and we should check if there's an x-order set on that

	// YAML parsing picks up the x-order as a float64
	if order, ok := v.Value.Extensions[extOrder].(float64); ok {
		return int64(order), true
	}

	return 0, false
}

// SortedSecuritySchemeKeys returns sorted keys for a SecuritySchemeRef dict
func SortedSecuritySchemeKeys(dict map[string]*openapi3.SecuritySchemeRef) []string {
	keys := slices.Collect(maps.Keys(dict))
	slices.Sort(keys)
	return keys
}

// RefPathToObjName returns the name of referenced object without changes.
//
//	#/components/schemas/Foo -> Foo
//	#/components/parameters/Bar -> Bar
//	#/components/responses/baz_baz -> baz_baz
//	document.json#/Foo -> Foo
//	http://deepmap.com/schemas/document.json#/objObj -> objObj
//
// Does not check refPath correctness.
func RefPathToObjName(refPath string) string {
	parts := strings.Split(refPath, "/")
	if len(parts) > 0 {
		return parts[len(parts)-1]
	}
	return ""
}

// RefPathToGoType takes a $ref value and converts it to a Go typename.
// #/components/schemas/Foo -> Foo
// #/components/parameters/Bar -> Bar
// #/components/responses/Baz -> Baz
// Remote components (document.json#/Foo) are supported if they present in --import-mapping
// URL components (http://deepmap.com/schemas/document.json#/Foo) are supported if they present in --import-mapping
// Remote and URL also support standard local paths even though the spec doesn't mention them.
func RefPathToGoType(refPath string) (string, error) {
	return refPathToGoType(refPath, true)
}

// refPathToGoType returns the Go typename for refPath given its
func refPathToGoType(refPath string, local bool) (string, error) {
	if refPath[0] == '#' {
		return refPathToGoTypeSelf(refPath, local)
	}
	pathParts := strings.Split(refPath, "#")
	if len(pathParts) != 2 {
		return "", fmt.Errorf("unsupported reference: %s", refPath)
	}
	remoteComponent, flatComponent := pathParts[0], pathParts[1]
	goPkg, ok := globalState.importMapping[remoteComponent]

	if !ok {
		return "", fmt.Errorf("unrecognized external reference '%s'; please provide the known import for this reference using option --import-mapping", remoteComponent)
	}

	if goPkg.Path == importMappingCurrentPackage {
		return refPathToGoTypeSelf(fmt.Sprintf("#%s", pathParts[1]), local)
	}

	return refPathToGoTypeRemote(flatComponent, goPkg)

}

func refPathToGoTypeSelf(refPath string, local bool) (string, error) {
	pathParts := strings.Split(refPath, "/")
	depth := len(pathParts)
	if depth != 4 && (local || depth != 2) {
		return "", unsupportedRefError(refPath, local)
	}

	// When multi-pass name resolution is active, the resolved name takes
	// precedence over the spec-given name. For a $ref like
	// #/components/schemas/Thing, we pass the section ("schemas") and
	// name ("Thing") to resolvedNameForComponent, which looks up the
	// final Go type name assigned by the collision resolver.
	// Note: the resolver prioritizes component schemas — if a schema and
	// a response both claim "Thing", the component schema keeps the original
	// name and the response becomes "ThingResponse".
	if depth == 4 && pathParts[0] == "#" && pathParts[1] == "components" {
		if resolved := resolvedNameForComponent(pathParts[2], pathParts[3]); resolved != "" {
			return resolved, nil
		}
	}

	// Schemas may have been renamed locally, so look up the actual name in
	// the spec.
	name, err := findSchemaNameByRefPath(refPath, globalState.spec)
	if err != nil {
		return "", fmt.Errorf("error finding ref: %s in spec: %v", refPath, err)
	}
	if name != "" {
		return name, nil
	}
	// lastPart now stores the final element of the type path. This is what
	// we use as the base for a type name.
	lastPart := pathParts[len(pathParts)-1]
	return SchemaNameToTypeName(lastPart), nil
}

// unsupportedRefError says why refPath can't be turned into the name of a Go
// type, and what to change in the document.
//
// Only a whole component has a Go type. Go has no way to name the type of a
// part of one, such as a property of a schema, so a reference to such a part
// has nothing to refer to in the generated code.
func unsupportedRefError(refPath string, local bool) error {
	insideComponent := strings.HasPrefix(refPath, "#/components/") && strings.Count(refPath, "/") > 3
	if insideComponent || strings.HasPrefix(refPath, "#/paths/") {
		return fmt.Errorf("reference %q points inside a component or inside the paths, and only a whole component has a Go type: "+
			"define what it points to as a component of its own, such as #/components/schemas/<Name>, "+
			"and use a reference to that component in both places", refPath)
	}

	form := "#/components/<section>/<name>"
	if !local {
		form += ", or #/<name> in another file"
	}
	return fmt.Errorf("reference %q does not point to a component, and only a component has a Go type: "+
		"a reference has to look like %s", refPath, form)
}

func refPathToGoTypeRemote(flatComponent string, goPkg goImport) (string, error) {
	goType, err := refPathToGoType("#"+flatComponent, false)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s.%s", goPkg.Name, goType), nil
}

// IsGoTypeReference takes a $ref value and checks if it has link to go type.
// #/components/schemas/Foo                     -> true
// ./local/file.yml#/components/parameters/Bar  -> true
// ./local/file.yml                             -> false
// IsGoTypeReference can be used to check whether RefPathToGoType($ref) is possible.
func IsGoTypeReference(ref string) bool {
	return ref != "" && !IsWholeDocumentReference(ref)
}

// IsWholeDocumentReference takes a $ref value and checks if it is whole document reference.
// #/components/schemas/Foo                             -> false
// ./local/file.yml#/components/parameters/Bar          -> false
// ./local/file.yml                                     -> true
// http://deepmap.com/schemas/document.json             -> true
// http://deepmap.com/schemas/document.json#/Foo        -> false
func IsWholeDocumentReference(ref string) bool {
	return ref != "" && !strings.ContainsAny(ref, "#")
}

// SwaggerUriToIrisUri converts a OpenAPI style path URI with parameters to an
// Iris compatible path URI. We need to replace all of OpenAPI parameters with
//
//	{param}
//	{param*}
//	{.param}
//	{.param*}
//	{;param}
//	{;param*}
//	{?param}
//	{?param*}
func SwaggerUriToIrisUri(uri string) string {
	return pathParamRE.ReplaceAllString(uri, ":$1")
}

// escapeLiteralPathColons escapes literal ':' characters in an OpenAPI path so
// that routers which use ':' to introduce a path parameter (Echo, Gin, Fiber)
// treat them as literals rather than parameter delimiters. Without this, a path
// like "/pets:validate" registers a parameter named "validate", so multiple
// such paths collide on the same prefix (issue #1726).
//
// The escaped form is a single backslash before the colon (`\:`). The register
// templates render the result through toGoString (strconv.Quote), which turns
// the backslash into `\\` in the emitted Go source, so the value the router
// sees at runtime is exactly `\:` — the escape those routers understand.
//
// It must run before parameter substitution, which introduces its own ':'
// delimiters that must stay unescaped.
func escapeLiteralPathColons(uri string) string {
	return strings.ReplaceAll(uri, ":", `\:`)
}

// SwaggerUriToEchoUri converts a OpenAPI style path URI with parameters to an
// Echo compatible path URI. We need to replace all of OpenAPI parameters with
// ":param". Valid input parameters are:
//
//	{param}
//	{param*}
//	{.param}
//	{.param*}
//	{;param}
//	{;param*}
//	{?param}
//	{?param*}
func SwaggerUriToEchoUri(uri string) string {
	uri = escapeLiteralPathColons(uri)
	return pathParamRE.ReplaceAllString(uri, ":$1")
}

// SwaggerUriToFiberUri converts a OpenAPI style path URI with parameters to a
// Fiber compatible path URI. We need to replace all of OpenAPI parameters with
// ":param". Valid input parameters are:
//
//	{param}
//	{param*}
//	{.param}
//	{.param*}
//	{;param}
//	{;param*}
//	{?param}
//	{?param*}
func SwaggerUriToFiberUri(uri string) string {
	uri = escapeLiteralPathColons(uri)
	return pathParamRE.ReplaceAllString(uri, ":$1")
}

// SwaggerUriToChiUri converts a swagger style path URI with parameters to a
// Chi compatible path URI. We need to replace all Swagger parameters with
// "{param}". Valid input parameters are:
//
//	{param}
//	{param*}
//	{.param}
//	{.param*}
//	{;param}
//	{;param*}
//	{?param}
//	{?param*}
func SwaggerUriToChiUri(uri string) string {
	return pathParamRE.ReplaceAllString(uri, "{$1}")
}

// SwaggerUriToGinUri converts a swagger style path URI with parameters to a
// Gin compatible path URI. We need to replace all Swagger parameters with
// ":param". Valid input parameters are:
//
//	{param}
//	{param*}
//	{.param}
//	{.param*}
//	{;param}
//	{;param*}
//	{?param}
//	{?param*}
func SwaggerUriToGinUri(uri string) string {
	uri = escapeLiteralPathColons(uri)
	return pathParamRE.ReplaceAllString(uri, ":$1")
}

// SwaggerUriToGorillaUri converts a swagger style path URI with parameters to a
// Gorilla compatible path URI. We need to replace all Swagger parameters with
// ":param". Valid input parameters are:
//
//	{param}
//	{param*}
//	{.param}
//	{.param*}
//	{;param}
//	{;param*}
//	{?param}
//	{?param*}
func SwaggerUriToGorillaUri(uri string) string {
	return pathParamRE.ReplaceAllString(uri, "{$1}")
}

// SwaggerUriToStdHttpUri converts a swagger style path URI with parameters to a
// net/http ServeMux compatible path URI. Parameter names are sanitized to be
// valid Go identifiers, as required by ServeMux wildcard segments. Valid input
// parameters are:
//
//	{param}
//	{param*}
//	{.param}
//	{.param*}
//	{;param}
//	{;param*}
//	{?param}
//	{?param*}
func SwaggerUriToStdHttpUri(uri string) string {
	uri = pathParamRE.ReplaceAllStringFunc(uri, func(match string) string {
		sub := pathParamRE.FindStringSubmatch(match)
		return "{" + SanitizeGoIdentifier(sub[1]) + "}"
	})

	// https://pkg.go.dev/net/http#hdr-Patterns-ServeMux
	// A ServeMux pattern ending in '/' matches the whole subtree below it,
	// while an OpenAPI path ending in '/' means exactly that path. The
	// special wildcard {$} anchors the pattern to the end of the URL:
	// "/foo/{$}" matches only "/foo/", whereas "/foo/" matches every path
	// under it. Anchoring also prevents registration panics when subtree
	// patterns from independent spec paths overlap ambiguously (#2065).
	// Appended after parameter sanitization so the '$' is not treated as a
	// parameter name.
	if strings.HasSuffix(uri, "/") {
		uri += "{$}"
	}

	return uri
}

// ValidateStdHTTPPath reports whether an OpenAPI path can be registered with
// net/http ServeMux. ServeMux wildcards must occupy an entire path segment, so
// mixed segments such as "{resourceId}:apply" are rejected at codegen time
// instead of panicking at server startup (see #2488).
func ValidateStdHTTPPath(path string) error {
	for _, seg := range strings.Split(path, "/") {
		if seg == "" || seg == "{$}" {
			continue
		}
		loc := pathParamRE.FindStringIndex(seg)
		if loc == nil {
			// pure literal segment
			continue
		}
		// Wildcard must be the entire segment.
		if loc[0] != 0 || loc[1] != len(seg) {
			return fmt.Errorf("path %q: segment %q mixes a path parameter with literal text; net/http ServeMux requires wildcards to occupy an entire path segment (std-http-server)", path, seg)
		}
	}
	return nil
}

// ValidateStdHTTPPaths validates every path in the document for ServeMux.
// Paths whose operations have all been removed (e.g. by tag or operation-id
// filtering) emit no routes, so they are skipped.
func ValidateStdHTTPPaths(spec *openapi3.T) error {
	if spec == nil || spec.Paths == nil {
		return nil
	}
	var errs []error
	pathMap := spec.Paths.Map()
	for _, path := range SortedMapKeys(pathMap) {
		pathItem := pathMap[path]
		if pathItem == nil || len(pathItem.Operations()) == 0 {
			continue
		}
		if err := ValidateStdHTTPPath(path); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// OrderedParamsFromUri returns the argument names, in order, in a given URI string, so for
// /path/{param1}/{.param2*}/{?param3}, it would return param1, param2, param3
func OrderedParamsFromUri(uri string) []string {
	matches := pathParamRE.FindAllStringSubmatch(uri, -1)
	result := make([]string, len(matches))
	for i, m := range matches {
		result[i] = m[1]
	}
	return result
}

// GenPathString constructs a Go expression that builds the given URI by concatenating
// its literal segments with the path-parameter variables named <paramVarName>0 through
// <paramVarName>N. Literal segments are quoted with strconv.Quote so that characters
// which are significant in Go source, such as quotes, backslashes and percent signs,
// survive into the generated code unchanged.
func GenPathString(uri, paramVarName string) string {
	matches := pathParamRE.FindAllStringSubmatchIndex(uri, -1)
	if len(matches) == 0 {
		return strconv.Quote(uri)
	}

	// A path parameter may appear more than once in the same path. SortParamsByPath
	// deduplicates them and preserves first-occurrence order, and the client template
	// declares one variable per deduplicated parameter, so every repeat has to refer
	// back to the variable assigned to its first occurrence.
	varIndexByName := make(map[string]int, len(matches))

	parts := make([]string, 0, 2*len(matches)+1)
	pos := 0
	for _, match := range matches {
		if literal := uri[pos:match[0]]; literal != "" {
			parts = append(parts, strconv.Quote(literal))
		}

		name := uri[match[2]:match[3]]
		idx, seen := varIndexByName[name]
		if !seen {
			idx = len(varIndexByName)
			varIndexByName[name] = idx
		}

		parts = append(parts, fmt.Sprintf("%s%d", paramVarName, idx))
		pos = match[1]
	}
	if literal := uri[pos:]; literal != "" {
		parts = append(parts, strconv.Quote(literal))
	}

	return strings.Join(parts, " + ")
}

// SortParamsByPath reorders the given parameter definitions to match those in the path URI.
// If a parameter appears more than once in the path (e.g. Keycloak's
// /clients/{client-uuid}/roles/{role-name}/composites/clients/{client-uuid}),
// duplicates are removed and only the first occurrence determines the order.
func SortParamsByPath(path string, in []ParameterDefinition) ([]ParameterDefinition, error) {
	pathParams := OrderedParamsFromUri(path)

	// Deduplicate, preserving first-occurrence order.
	seen := make(map[string]struct{}, len(pathParams))
	uniqueParams := make([]string, 0, len(pathParams))
	for _, name := range pathParams {
		if _, exists := seen[name]; !exists {
			seen[name] = struct{}{}
			uniqueParams = append(uniqueParams, name)
		}
	}

	n := len(in)
	if len(uniqueParams) != n {
		return nil, fmt.Errorf("path '%s' has %d positional parameters, but spec has %d declared",
			path, len(uniqueParams), n)
	}
	out := make([]ParameterDefinition, n)
	for i, name := range uniqueParams {
		p := ParameterDefinitions(in).FindByName(name)
		if p == nil {
			return nil, fmt.Errorf("path '%s' refers to parameter '%s', which doesn't exist in specification",
				path, name)
		}
		out[i] = *p
	}
	return out, nil
}

// IsGoKeyword returns whether the given string is a go keyword
func IsGoKeyword(str string) bool {
	return token.IsKeyword(str)
}

// IsPredeclaredGoIdentifier returns whether the given string
// is a predefined go identifier.
//
// See https://golang.org/ref/spec#Predeclared_identifiers
func IsPredeclaredGoIdentifier(str string) bool {
	_, exists := predeclaredSet[str]
	return exists
}

// IsGoIdentity checks if the given string can be used as an identity
// in the generated code like a type name or constant name: it is not empty,
// is made of valid identifier runes and is not a keyword.
//
// See https://golang.org/ref/spec#Identifiers
func IsGoIdentity(str string) bool {
	if str == "" {
		return false
	}

	for i, c := range str {
		if !isValidRuneForGoID(i, c) {
			return false
		}
	}

	return !IsGoKeyword(str)
}

// isValidRuneForGoID follows the spec: identifiers are made of letters, '_'
// and decimal digits (unicode.IsDigit, category Nd), which may not come
// first. unicode.IsNumber would also accept runes such as '²' that Go rejects.
func isValidRuneForGoID(index int, char rune) bool {
	if index == 0 && unicode.IsDigit(char) {
		return false
	}

	return unicode.IsLetter(char) || char == '_' || unicode.IsDigit(char)
}

// IsValidGoIdentity checks if the given string can be used as a
// name of variable, constant, or type.
func IsValidGoIdentity(str string) bool {
	return IsGoIdentity(str) && !IsPredeclaredGoIdentifier(str)
}

// SanitizeGoIdentifier replaces illegal runes in the given string so that
// it is a valid Go identifier. Unlike SanitizeGoIdentity, it does not
// prefix reserved keywords or predeclared identifiers. This is useful for
// contexts where the name must be a valid identifier but is not used as a
// Go symbol (e.g. net/http ServeMux wildcard names).
func SanitizeGoIdentifier(str string) string {
	sanitized := []rune(str)

	for i, c := range sanitized {
		if !isValidRuneForGoID(i, c) {
			sanitized[i] = '_'
		} else {
			sanitized[i] = c
		}
	}

	return string(sanitized)
}

// SanitizeGoIdentity deletes and replaces the illegal runes in the given
// string to use the string as a valid identity. It also prefixes reserved
// keywords and predeclared identifiers with an underscore.
func SanitizeGoIdentity(str string) string {
	str = SanitizeGoIdentifier(str)

	if IsGoKeyword(str) || IsPredeclaredGoIdentifier(str) {
		str = "_" + str
	}

	// An empty name (for example an enum value that derives no Go name) has
	// always been passed through unchanged.
	if str != "" && !IsValidGoIdentity(str) {
		panic("here is a bug")
	}

	return str
}

// SanitizeEnumNames fixes illegal chars in the enum names
// and removes duplicates
func SanitizeEnumNames(enumNames, enumValues []string) map[string]string {
	names, values := sanitizeEnumNamesInOrder(enumNames, enumValues)
	return enumValueMap(names, values)
}

// sanitizeEnumNamesInOrder keeps names and values in declaration order so a
// caller applying another naming transformation can resolve any new collisions.
func sanitizeEnumNamesInOrder(enumNames, enumValues []string) (names, values []string) {
	names, values, _ = sanitizeEnumNamesKeeping(enumNames, enumValues, nil)
	return names, values
}

// sanitizeEnumNamesKeeping is sanitizeEnumNamesInOrder for an enum some of
// whose names are emitted as written: verbatim[i] marks enumNames[i] as one.
// Such a name is neither converted nor renamed, and the names derived for the
// other values are kept clear of it. The returned kept marks the same names in
// the result, which is shorter than the input when duplicates were dropped.
func sanitizeEnumNamesKeeping(enumNames, enumValues []string, verbatim []bool) (names, values []string, kept []bool) {
	names = make([]string, 0, len(enumValues))
	values = make([]string, 0, len(enumValues))
	kept = make([]bool, 0, len(enumValues))
	seen := make(map[string]struct{}, len(enumValues))
	for i, value := range enumValues {
		name := value
		if i < len(enumNames) {
			name = enumNames[i]
		}
		keep := i < len(verbatim) && verbatim[i]
		if !keep {
			if _, duplicate := seen[name]; duplicate {
				continue
			}
			seen[name] = struct{}{}
			name = SanitizeGoIdentity(enumValueNameToGoName(name))
		}
		names = append(names, name)
		values = append(values, value)
		kept = append(kept, keep)
	}
	disambiguateEnumNamesKeeping(names, kept)
	return names, values, kept
}

// disambiguateEnumNames assigns numeric suffixes without using names that
// another declaration already has, including declarations later in the list.
func disambiguateEnumNames(names []string) {
	disambiguateEnumNamesKeeping(names, nil)
}

// disambiguateEnumNamesKeeping is disambiguateEnumNames for a list in which
// keep[i] marks names[i] as one that may not change. Every other name that
// matches a kept one gets a suffix, wherever in the list it comes.
func disambiguateEnumNamesKeeping(names []string, keep []bool) {
	kept := func(i int) bool { return i < len(keep) && keep[i] }

	used := make(map[string]struct{}, len(names))
	nextSuffix := make(map[string]int, len(names))
	for i, name := range names {
		used[name] = struct{}{}
		if kept(i) {
			nextSuffix[name] = 1
		}
	}
	for i, base := range names {
		if kept(i) {
			continue
		}
		suffix := nextSuffix[base]
		if suffix == 0 {
			nextSuffix[base] = 1
			continue
		}
		for {
			candidate := base + strconv.Itoa(suffix)
			suffix++
			if _, taken := used[candidate]; taken {
				continue
			}
			names[i] = candidate
			used[candidate] = struct{}{}
			nextSuffix[base] = suffix
			break
		}
	}
}

func enumValueMap(names, values []string) map[string]string {
	result := make(map[string]string, len(names))
	for i, name := range names {
		result[name] = values[i]
	}
	return result
}

func typeNamePrefix(name string) (prefix string) {
	if len(name) == 0 {
		return "Empty"
	}
	for _, r := range name {
		switch r {
		case '$':
			if len(name) == 1 {
				return "DollarSign"
			}
		case '-':
			prefix += "Minus"
		case '+':
			prefix += "Plus"
		case '&':
			prefix += "And"
		case '|':
			prefix += "Or"
		case '~':
			prefix += "Tilde"
		case '=':
			prefix += "Equal"
		case '>':
			prefix += "GreaterThan"
		case '<':
			prefix += "LessThan"
		case '#':
			prefix += "Hash"
		case '.':
			prefix += "Dot"
		case '*':
			prefix += "Asterisk"
		case '^':
			prefix += "Caret"
		case '%':
			prefix += "Percent"
		case '_':
			prefix += "Underscore"
		default:
			// Prepend "N" to schemas starting with a number
			if prefix == "" && unicode.IsDigit(r) {
				return "N"
			}

			// break the loop, done parsing prefix
			return
		}
	}

	return
}

// SchemaNameToTypeName converts a Schema name to a valid Go type name. It converts to camel case, and makes sure the name is
// valid in Go
func SchemaNameToTypeName(name string) string {
	return typeNamePrefix(name) + nameNormalizer(name)
}

// According to the spec, additionalProperties may be true, false, or a
// schema. If not present, true is implied. If it's a schema, true is implied.
// If it's false, no additional properties are allowed. We're going to act a little
// differently, in that if you want additionalProperties code to be generated,
// you must specify an additionalProperties type
// If additionalProperties it true/false, this field will be non-nil.
func SchemaHasAdditionalProperties(schema *openapi3.Schema) bool {
	if schema.AdditionalProperties.Has != nil && *schema.AdditionalProperties.Has {
		return true
	}

	if schema.AdditionalProperties.Schema != nil {
		return true
	}
	return false
}

// PathToTypeName converts a path, like Object/field1/nestedField into a go
// type name.
func PathToTypeName(path []string) string {
	for i, p := range path {
		path[i] = nameNormalizer(p)
	}
	name := strings.Join(path, "_")

	// A path can start with a bare numeric segment, e.g. a numeric HTTP
	// response status code ("400") being hoisted as part of a longer path
	// such as ["400", "Errors"]. nameNormalizer does not itself guard
	// against a leading digit (unlike typeNamePrefix, used by
	// SchemaNameToTypeName for a plain, unqualified name), so do the same
	// "prepend N" fix up here, directly on the assembled name, without
	// otherwise changing its casing or separators — callers already
	// wrapping this in SchemaNameToTypeName (which would itself add the
	// same prefix) are unaffected, and callers that use this result
	// as-is (the various anonymous-schema hoist paths) now also get a
	// valid identifier.
	if r, _ := utf8.DecodeRuneInString(name); unicode.IsDigit(r) {
		name = "N" + name
	}

	return name
}

// StringToGoString takes an arbitrary string and converts it to a valid Go string literal,
// including the quotes. For instance, `foo "bar"` would be converted to `"foo \"bar\""`.
//
// strconv.Quote escapes backslashes, newlines and other control characters too,
// so untrusted spec text cannot break out of the generated string literal.
func StringToGoString(in string) string {
	return strconv.Quote(in)
}

// StringToGoComment renders a possible multi-line string as a valid Go-Comment.
// Each line is prefixed as a comment.
func StringToGoComment(in string) string {
	return stringToGoCommentWithPrefix(in, "")
}

// StringWithTypeNameToGoComment renders a possible multi-line string as a
// valid Go-Comment, including the name of the type being referenced. Each line
// is prefixed as a comment.
func StringWithTypeNameToGoComment(in, typeName string) string {
	return stringToGoCommentWithPrefix(in, typeName)
}

func DeprecationComment(reason string) string {
	content := "Deprecated:" // The colon is required at the end even without reason
	if reason != "" {
		content += fmt.Sprintf(" %s", reason)
	} else {
		content += " this property has been marked as deprecated upstream, but no `x-deprecated-reason` was set"
	}

	return stringToGoCommentWithPrefix(content, "")
}

func stringToGoCommentWithPrefix(in, prefix string) string {
	if len(in) == 0 || len(strings.TrimSpace(in)) == 0 { // ignore empty comment
		return ""
	}

	// Normalize newlines from Windows/Mac to Linux
	in = strings.ReplaceAll(in, "\r\n", "\n")
	in = strings.ReplaceAll(in, "\r", "\n")

	// Add comment to each line
	var lines []string
	for i, line := range strings.Split(in, "\n") {
		s := "//"
		if i == 0 && len(prefix) > 0 {
			s += " " + prefix
		}
		lines = append(lines, fmt.Sprintf("%s %s", s, line))
	}
	in = strings.Join(lines, "\n")

	// in case we have a multiline string which ends with \n, we would generate
	// empty-line-comments, like `// `. Therefore remove this line comment.
	in = strings.TrimSuffix(in, "\n// ")
	return in
}

// EscapePathElements breaks apart a path, and looks at each element. If it's
// not a path parameter, eg, {param}, it will URL-escape the element.
func EscapePathElements(path string) string {
	elems := strings.Split(path, "/")
	for i, e := range elems {
		if strings.HasPrefix(e, "{") && strings.HasSuffix(e, "}") {
			// This is a path parameter, we don't want to mess with its value
			continue
		}
		elems[i] = url.QueryEscape(e)
	}
	return strings.Join(elems, "/")
}

// renameSchema takes as input the name of a schema as provided in the spec,
// and the definition of the schema. If the schema overrides the name via
// x-go-name, the new name is returned, otherwise, the original name is
// returned.
func renameSchema(schemaName string, schemaRef *openapi3.SchemaRef) (string, error) {
	// References will not change type names.
	if schemaRef.Ref != "" {
		return SchemaNameToTypeName(schemaName), nil
	}
	schema := schemaRef.Value

	if extension, ok := schema.Extensions[extGoName]; ok {
		typeName, err := extTypeName(extension)
		if err != nil {
			return "", fmt.Errorf("invalid value for %q: %w", extPropGoType, err)
		}
		return typeName, nil
	}
	return SchemaNameToTypeName(schemaName), nil
}

// renameParameter generates the name for a parameter, taking x-go-name into
// account
func renameParameter(parameterName string, parameterRef *openapi3.ParameterRef) (string, error) {
	if parameterRef.Ref != "" {
		return SchemaNameToTypeName(parameterName), nil
	}
	parameter := parameterRef.Value

	if extension, ok := parameter.Extensions[extGoName]; ok {
		typeName, err := extTypeName(extension)
		if err != nil {
			return "", fmt.Errorf("invalid value for %q: %w", extPropGoType, err)
		}
		return typeName, nil
	}
	return SchemaNameToTypeName(parameterName), nil
}

// renameResponse generates the name for a parameter, taking x-go-name into
// account
func renameResponse(responseName string, responseRef *openapi3.ResponseRef) (string, error) {
	if responseRef.Ref != "" {
		return SchemaNameToTypeName(responseName), nil
	}
	response := responseRef.Value

	if extension, ok := response.Extensions[extGoName]; ok {
		typeName, err := extTypeName(extension)
		if err != nil {
			return "", fmt.Errorf("invalid value for %q: %w", extPropGoType, err)
		}
		return typeName, nil
	}
	return SchemaNameToTypeName(responseName), nil
}

// renameRequestBody generates the name for a parameter, taking x-go-name into
// account
func renameRequestBody(requestBodyName string, requestBodyRef *openapi3.RequestBodyRef) (string, error) {
	if requestBodyRef.Ref != "" {
		return SchemaNameToTypeName(requestBodyName), nil
	}
	requestBody := requestBodyRef.Value

	if extension, ok := requestBody.Extensions[extGoName]; ok {
		typeName, err := extTypeName(extension)
		if err != nil {
			return "", fmt.Errorf("invalid value for %q: %w", extPropGoType, err)
		}
		return typeName, nil
	}
	return SchemaNameToTypeName(requestBodyName), nil
}

// findSchemaByRefPath turns a $ref path into a schema. This will return ""
// if the schema wasn't found, and it'll only work successfully for schemas
// defined within the spec that we parsed.
func findSchemaNameByRefPath(refPath string, spec *openapi3.T) (string, error) {
	if spec.Components == nil {
		return "", nil
	}
	pathElements := strings.Split(refPath, "/")
	// All local references will have 4 path elements.
	if len(pathElements) != 4 {
		return "", nil
	}

	// We only support local references
	if pathElements[0] != "#" {
		return "", nil
	}
	// Only components are supported
	if pathElements[1] != "components" {
		return "", nil
	}
	propertyName := pathElements[3]
	switch pathElements[2] {
	case "schemas":
		if schema, found := spec.Components.Schemas[propertyName]; found {
			return renameSchema(propertyName, schema)
		}
	case "parameters":
		if parameter, found := spec.Components.Parameters[propertyName]; found {
			return renameParameter(propertyName, parameter)
		}
	case "responses":
		if response, found := spec.Components.Responses[propertyName]; found {
			return renameResponse(propertyName, response)
		}
	case "requestBodies":
		if requestBody, found := spec.Components.RequestBodies[propertyName]; found {
			return renameRequestBody(propertyName, requestBody)
		}
	}
	return "", nil
}

func ParseGoImportExtension(v *openapi3.SchemaRef) (*goImport, error) {
	// An x-go-type-import is only meaningful in concert with an x-go-type
	// override. Without one, the imported package is never referenced in
	// the generated code, producing an "imported and not used" compile
	// error. Require at least one x-go-type to be in scope (either next to
	// the $ref or on the referenced schema) before collecting an import.
	hasGoType := v.Extensions[extPropGoType] != nil ||
		(v.Value != nil && v.Value.Extensions[extPropGoType] != nil)
	if !hasGoType {
		return nil, nil
	}

	var goTypeImportExt any

	// check extensions next to the $ref before checking the schema itself
	// values next to $ref will be used before those in the actual schema
	if v.Extensions[extPropGoImport] != nil {
		goTypeImportExt = v.Extensions[extPropGoImport]
	} else if v.Value != nil && v.Value.Extensions[extPropGoImport] != nil {
		goTypeImportExt = v.Value.Extensions[extPropGoImport]
	} else {
		return nil, nil
	}

	importI, ok := goTypeImportExt.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("failed to convert type: %T", goTypeImportExt)
	}

	gi := goImport{}
	// replicate the case-insensitive field mapping json.Unmarshal would do
	for k, v := range importI {
		if strings.EqualFold(k, "name") {
			if vs, ok := v.(string); ok {
				// The name is written into the import block as it is.
				if err := checkGoImportName(vs, "the name of the import"); err != nil {
					return nil, err
				}
				gi.Name = vs
			} else {
				return nil, fmt.Errorf("failed to convert type: %T", v)
			}
		} else if strings.EqualFold(k, "path") {
			if vs, ok := v.(string); ok {
				gi.Path = vs
			} else {
				return nil, fmt.Errorf("failed to convert type: %T", v)
			}
		}
	}

	return &gi, nil
}

// TypeDefinitionsEquivalent checks for equality between two type definitions, but
// not every field is considered. We only want to know if they are fundamentally
// the same type.
//
// The schemas are compared like reflect.DeepEqual, except that kin-openapi's
// source locations (*openapi3.Origin) are ignored, so the same schema declared
// on two different lines is still the same type. Comparing the JSON encodings
// instead would not work: a $ref encodes as its string alone, so two schemas
// whose $refs resolve to different targets would look equal.
func TypeDefinitionsEquivalent(t1, t2 TypeDefinition) bool {
	if t1.TypeName != t2.TypeName {
		return false
	}
	return deepEqualIgnoringOrigin(
		reflect.ValueOf(t1.Schema.OAPISchema),
		reflect.ValueOf(t2.Schema.OAPISchema),
		map[visitedPair]bool{},
	)
}

var originPtrType = reflect.TypeFor[*openapi3.Origin]()

// visitedPair identifies two references that deepEqualIgnoringOrigin has
// started comparing. Like the visit type in reflect.DeepEqual, it lets the
// comparison of recursive schemas terminate. sliceLen is only set for slices,
// because slices of different lengths can share a first element.
type visitedPair struct {
	addr1, addr2 uintptr
	typ          reflect.Type
	sliceLen     int
}

// deepEqualIgnoringOrigin reports whether v1 and v2 are deeply equal, treating
// any two *openapi3.Origin values as equal.
//
// It follows deepValueEqual in the standard library's reflect/deepequal.go,
// which isn't exported, so that reviewers can compare the two. It differs in
// the following ways:
//   - It skips *openapi3.Origin values.
//   - It records visits only for pointers, maps and slices, not interfaces.
//     Any cycle passes through one of these kinds.
//   - It compares channels and unsafe pointers by address, because the
//     standard library's fallback relies on an unexported function.
//   - It has no fast path for []byte.
func deepEqualIgnoringOrigin(v1, v2 reflect.Value, visited map[visitedPair]bool) bool {
	if !v1.IsValid() || !v2.IsValid() {
		return v1.IsValid() == v2.IsValid()
	}
	if v1.Type() != v2.Type() {
		return false
	}
	if v1.Type() == originPtrType {
		return true
	}

	switch v1.Kind() {
	case reflect.Pointer, reflect.Map, reflect.Slice:
		if !v1.IsNil() && !v2.IsNil() {
			addr1, addr2 := uintptr(v1.UnsafePointer()), uintptr(v2.UnsafePointer())
			if addr1 > addr2 {
				addr1, addr2 = addr2, addr1
			}
			pair := visitedPair{addr1: addr1, addr2: addr2, typ: v1.Type()}
			if v1.Kind() == reflect.Slice {
				pair.sliceLen = v1.Len()
			}
			if visited[pair] {
				return true
			}
			visited[pair] = true
		}
	}

	switch v1.Kind() {
	case reflect.Array:
		for i := range v1.Len() {
			if !deepEqualIgnoringOrigin(v1.Index(i), v2.Index(i), visited) {
				return false
			}
		}
		return true
	case reflect.Slice:
		if v1.IsNil() != v2.IsNil() || v1.Len() != v2.Len() {
			return false
		}
		if v1.UnsafePointer() == v2.UnsafePointer() {
			return true
		}
		for i := range v1.Len() {
			if !deepEqualIgnoringOrigin(v1.Index(i), v2.Index(i), visited) {
				return false
			}
		}
		return true
	case reflect.Interface:
		if v1.IsNil() || v2.IsNil() {
			return v1.IsNil() == v2.IsNil()
		}
		return deepEqualIgnoringOrigin(v1.Elem(), v2.Elem(), visited)
	case reflect.Pointer:
		if v1.UnsafePointer() == v2.UnsafePointer() {
			return true
		}
		return deepEqualIgnoringOrigin(v1.Elem(), v2.Elem(), visited)
	case reflect.Struct:
		for i := range v1.NumField() {
			if !deepEqualIgnoringOrigin(v1.Field(i), v2.Field(i), visited) {
				return false
			}
		}
		return true
	case reflect.Map:
		if v1.IsNil() != v2.IsNil() || v1.Len() != v2.Len() {
			return false
		}
		if v1.UnsafePointer() == v2.UnsafePointer() {
			return true
		}
		iter := v1.MapRange()
		for iter.Next() {
			val2 := v2.MapIndex(iter.Key())
			if !val2.IsValid() || !deepEqualIgnoringOrigin(iter.Value(), val2, visited) {
				return false
			}
		}
		return true
	case reflect.Func:
		// Like reflect.DeepEqual, functions are only equal if both are nil.
		return v1.IsNil() && v2.IsNil()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return v1.Int() == v2.Int()
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return v1.Uint() == v2.Uint()
	case reflect.String:
		return v1.String() == v2.String()
	case reflect.Bool:
		return v1.Bool() == v2.Bool()
	case reflect.Float32, reflect.Float64:
		return v1.Float() == v2.Float()
	case reflect.Complex64, reflect.Complex128:
		return v1.Complex() == v2.Complex()
	case reflect.Chan, reflect.UnsafePointer:
		return v1.UnsafePointer() == v2.UnsafePointer()
	default:
		// Only reflect.Invalid is left, and IsValid excludes it above.
		return false
	}
}

// isAdditionalPropertiesExplicitFalse determines whether an openapi3.Schema is explicitly defined as `additionalProperties: false`
func isAdditionalPropertiesExplicitFalse(s *openapi3.Schema) bool {
	if s.AdditionalProperties.Has == nil {
		return false
	}

	return !*s.AdditionalProperties.Has
}

// normalizeWhitespace converts `\n`, `\r` and `\r\n` to `\n`, and removes any trailing newline(s)
func normalizeWhitespace(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return strings.TrimRight(s, "\n\r")
}

// appendUnique appends v to s unless s already has it.
func appendUnique[S ~[]E, E comparable](s S, v E) S {
	if slices.Contains(s, v) {
		return s
	}
	return append(s, v)
}
