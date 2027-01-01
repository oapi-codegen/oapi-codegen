package codegen

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"unicode"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// awkwardTexts are texts with everything that means something to the Go
// constructs spec text is written into.
var awkwardTexts = []string{
	"",
	"plain",
	"with space",
	"X-Header-Name",
	"application/json; charset=utf-8",
	`quote"d`,
	`back\slash`,
	`trailing\`,
	`\u0041`,
	"back`quote",
	"new\nline",
	"carriage\rreturn",
	"tab\there",
	"nul\x00",
	"*/ comment /*",
	"ünïcödé",
	"emoji 🙂",
	"byte\ufefforder mark",
	"\ufeffleading byte order mark",
	"zero\u200bwidth space",
	"line\u2028separator",
	"delete\x7f",
	"private\ue000use",
	"astral private\U000f0000use",
	"<html> & 'apostrophe'",
	"invalid\xffutf8",
	"`\"\\\n`\"\\",
}

// goSourceProblem reports what in s cannot be in Go source: a character the
// scanner refuses (NUL, or a byte order mark, which SanitizeCode would
// remove, changing the text), or another control character, which the
// encoders write as an escape sequence. It returns "" when there is none.
func goSourceProblem(s string) string {
	for _, r := range s {
		if unicode.IsControl(r) || r == '\uFEFF' {
			return fmt.Sprintf("%q has the character %U", s, r)
		}
	}
	if SanitizeCode(s) != s {
		return fmt.Sprintf("%q is changed by SanitizeCode", s)
	}
	return ""
}

// TestEncodersForEveryKindOfCharacter runs every encoder over text with each
// character of Unicode's lower planes in it, and a sample of the rest: what
// an encoder returns has to be Go source that reads back as the text.
func TestEncodersForEveryKindOfCharacter(t *testing.T) {
	check := func(r rune) {
		text := "a" + string(r) + "b"

		content := goStringContent(text)
		require.Empty(t, goSourceProblem(content), "goStringContent(%U)", r)
		value, err := strconv.Unquote(`"` + content + `"`)
		require.NoError(t, err, "goStringContent(%U) = %s", r, content)
		require.Equal(t, text, value, "goStringContent(%U)", r)

		require.Empty(t, goSourceProblem(goCommentText(text)), "goCommentText(%U)", r)

		tag := structTag(map[string]string{"json": structTagValue(text)})
		require.Empty(t, goSourceProblem(tag), "structTag(%U)", r)
		tagContent, err := strconv.Unquote(tag)
		require.NoError(t, err, "structTag(%U) = %s", r, tag)
		require.Equal(t, text, reflect.StructTag(tagContent).Get("json"), "structTag(%U)", r)

		encoded := jsonString(text)
		require.Empty(t, goSourceProblem(encoded), "jsonString(%U)", r)
		require.NotContains(t, encoded, "`", "jsonString(%U)", r)
		var decoded string
		require.NoError(t, json.Unmarshal([]byte(encoded), &decoded), "jsonString(%U) = %s", r, encoded)
		require.Equal(t, text, decoded, "jsonString(%U)", r)
	}
	for r := rune(0); r <= unicode.MaxRune; r++ {
		if r >= 0xD800 && r <= 0xDFFF {
			// Surrogates are not characters.
			continue
		}
		if r > 0x2FFFF && r%251 != 0 {
			// Above the planes in use, a sample.
			continue
		}
		check(r)
	}
}

func TestGoStringContent(t *testing.T) {
	for _, text := range awkwardTexts {
		content := goStringContent(text)
		value, err := strconv.Unquote(`"` + content + `"`)
		require.NoError(t, err, "%q is not the contents of a string literal", content)
		assert.Equal(t, text, value)
		assert.False(t, strings.ContainsFunc(content, unicode.IsControl), "%q has a control character", content)
	}
	// Ordinary names are written as they are.
	assert.Equal(t, "X-Header-Name", goStringContent("X-Header-Name"))
	assert.Equal(t, "ünïcödé", goStringContent("ünïcödé"))
}

func TestGoCommentText(t *testing.T) {
	for _, text := range awkwardTexts {
		comment := goCommentText(text)
		assert.False(t, strings.ContainsFunc(comment, unicode.IsControl), "%q has a control character", comment)
	}
	assert.Equal(t, `a "quoted" name`, goCommentText(`a "quoted" name`))
	assert.Equal(t, `new\nline`, goCommentText("new\nline"))
}

func TestStructTag(t *testing.T) {
	for _, name := range awkwardTexts {
		tag := structTag(map[string]string{
			"json": structTagValue(name) + ",omitempty",
			"form": structTagValue(name),
		})
		// The tag is a raw string literal...
		content, err := strconv.Unquote(tag)
		require.NoError(t, err, "%s is not a string literal", tag)
		require.True(t, strings.HasPrefix(tag, "`"))
		// ...that reflect reads the name back from.
		form, ok := reflect.StructTag(content).Lookup("form")
		require.True(t, ok, "%s has no form key", tag)
		assert.Equal(t, name, form)
		assert.Equal(t, name+",omitempty", reflect.StructTag(content).Get("json"))
	}
	assert.Equal(t, "`form:\"name\" json:\"name,omitempty\"`", structTag(map[string]string{"json": "name,omitempty", "form": "name"}))
}

func TestStructTagKeepsExtraTagValues(t *testing.T) {
	// The value of an x-oapi-codegen-extra-tags entry is tag text: a
	// backslash in it is the author's escape, and stays one.
	tag := structTag(map[string]string{"validate": `regexp=^\\d+$`})
	assert.Equal(t, "`validate:\"regexp=^\\\\d+$\"`", tag)
	content, err := strconv.Unquote(tag)
	require.NoError(t, err)
	assert.Equal(t, `regexp=^\d+$`, reflect.StructTag(content).Get("validate"))
}

func TestJSONString(t *testing.T) {
	for _, text := range awkwardTexts {
		if text == "invalid\xffutf8" {
			// JSON has no way to write a byte that is not UTF-8.
			continue
		}
		literal := "`" + jsonString(text) + "`"
		content, err := strconv.Unquote(literal)
		require.NoError(t, err, "%s is not a raw string literal", literal)
		var value string
		require.NoError(t, json.Unmarshal([]byte(content), &value))
		assert.Equal(t, text, value)
	}
	assert.Equal(t, `"cat"`, jsonString("cat"))
	assert.Equal(t, `"a<b>&c"`, jsonString("a<b>&c"))
}

func TestCodeChecks(t *testing.T) {
	assert.NoError(t, checkGoIdentifier("Name", "x"))
	assert.Error(t, checkGoIdentifier("Name; func init() {}", "x"))
	assert.Error(t, checkGoIdentifier("func", "x"))

	for _, method := range []string{"GET", "QUERY", "PURGE", "M-SEARCH", "get", "!#$%&'*+-.^_`|~09azAZ"} {
		assert.NoError(t, checkHTTPMethod(method, "x"), method)
	}
	for _, method := range []string{"", "PURGE ITEM", "PURGE\n", "\nPURGE", "PURGE\r", "PURGE/", "PURGE\\", `PURGE"`, "PURGE;", "PURGE(", "PÜRGE", "PURGE\x00", "PURGE\u2028"} {
		assert.Error(t, checkHTTPMethod(method, "x"), "%q", method)
	}

	for _, goType := range []string{
		"string",
		"*pkg.Type",
		"[]byte",
		"[16]byte",
		"[0x10]byte",
		"[+4]byte",
		"[-(-4)]byte",
		"[1e3]byte",
		"[1 << 4]byte",
		"[2 * pkg.Size]byte",
		"[^pkg.Mask & 0xf]byte",
		"[len(pkg.Table)]byte",
		"[unsafe.Sizeof(pkg.Value)]byte",
		"[int64(pkg.Size) + 1]byte",
		"['a']byte",
		"[len([3]int{})]byte",
		"[unsafe.Sizeof(pkg.Value{})]byte",
		"[4][pkg.Size]map[string][2]int",
		"*<-chan int",
		"[]<-chan int",
		"map[string]chan<- int",
		"func() <-chan int",
		"func(func(int) string) func() error",
		"struct{ A, B int; *pkg.Embedded; C struct{ D []int } }",
		"pkg.Generic[struct{ A int }, map[string]*pkg.Type]",
		"map[string]any",
		"map[string][]*pkg.Type",
		"pkg.Generic[int]",
		"pkg.Pair[string, []int]",
		"struct{}",
		"struct{ A int; B int }",
		"struct{ pkg.Embedded; Next *pkg.Node }",
		"interface{}",
		"interface{ Read(p []byte) (n int, err error); io.Closer }",
		"interface{ ~int | ~string }",
		"func(int, ...string) (bool, error)",
		"chan int",
		"<-chan pkg.Event",
		"(pkg.Type)",
	} {
		assert.NoError(t, checkGoTypeExpression(goType, "x"), goType)
	}
	for _, goType := range []string{
		"",
		"string; func init() {}",
		"string }; func init() {}; type T struct { A string",
		"string\nfunc init() {}",
		"string `tag`",
		`string "tag"`,
		"struct{ A int `json:a` }",
		`back\slash`,
		"string // comment",
		"string /* comment */",
		"func() int { return 1 }()",
		"[func() int { return 1 }()]byte",
		"[(func() int { return 1 })()]byte",
		"[len(func() []int { return nil }())]byte",
		"[2]func() int { return 1 }",
		"pkg.New()",
		"1 + 2",
		"string) error { return nil }; func f(a string",
		"a b",
	} {
		assert.Error(t, checkGoTypeExpression(goType, "x"), goType)
	}

	for _, name := range []string{"", ".", "_", "alias"} {
		assert.NoError(t, checkGoImportName(name, "x"), name)
	}
	assert.Error(t, checkGoImportName("alias\n)", "x"))

	assert.NoError(t, checkStructTagKey("validate", "x"))
	for _, key := range []string{"", "a b", "a:b", `a"b`, "a`b", "a\nb"} {
		assert.Error(t, checkStructTagKey(key, "x"), key)
	}

	for _, key := range []string{"200", "2XX", "default"} {
		assert.NoError(t, checkResponseKey(key, "x"), key)
	}
	for _, key := range []string{"200 || true", "2xx", "", "0"} {
		assert.Error(t, checkResponseKey(key, "x"), key)
	}
}

// generatedCalls generates code for a spec and returns, for every call of a
// function with the given name, the values of the string literals among its
// arguments (nil for an argument that is something else).
func generatedCalls(t *testing.T, spec string, generate GenerateOptions, function string) (code string, calls [][]*string) {
	t.Helper()
	swagger, err := openapi3.NewLoader().LoadFromData([]byte(spec))
	require.NoError(t, err)
	code, err = Generate(swagger, Configuration{PackageName: "api", Generate: generate})
	require.NoError(t, err)

	file, err := parser.ParseFile(token.NewFileSet(), "api.go", code, parser.SkipObjectResolution)
	require.NoError(t, err)
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if sel, ok := call.Fun.(*ast.SelectorExpr); !ok || sel.Sel.Name != function {
			return true
		}
		args := make([]*string, len(call.Args))
		for i, arg := range call.Args {
			if lit, ok := arg.(*ast.BasicLit); ok && lit.Kind == token.STRING {
				value, err := strconv.Unquote(lit.Value)
				require.NoError(t, err)
				args[i] = &value
			}
		}
		calls = append(calls, args)
		return true
	})
	return code, calls
}

// A backslash at the end of a value used to escape the quote that closed its
// string literal, so that the literal ran on to the next quote on the line
// and the text of the following value, here the parameter's name, was code.
func TestBackslashDoesNotEndAStringLiteral(t *testing.T) {
	const name = `, true, false, string(rune(97)), nil, new(string), runtime.StyleParamOptions{}); panic(1) //`
	spec := `
openapi: 3.0.0
info: {title: t, version: "1"}
paths:
  /x:
    get:
      operationId: getX
      parameters:
        - name: '` + name + `'
          in: query
          style: '\'
          schema: {type: string}
      responses: {"200": {description: ok}}
`
	for _, tc := range []struct {
		name     string
		generate GenerateOptions
		function string
		nameArg  int
	}{
		{"client", GenerateOptions{Client: true, Models: true}, "StyleParamWithOptions", 2},
		{"server", GenerateOptions{StdHTTPServer: true, Models: true}, "BindQueryParameterWithOptions", 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, calls := generatedCalls(t, spec, tc.generate, tc.function)
			require.Len(t, calls, 1)
			require.NotNil(t, calls[0][0])
			assert.Equal(t, `\`, *calls[0][0], "the style")
			require.NotNil(t, calls[0][tc.nameArg])
			assert.Equal(t, name, *calls[0][tc.nameArg], "the name")
			assert.NotContains(t, code, "\tpanic(1)")
		})
	}
}

// A backslash in a name used to be an escape sequence in the generated
// literals and struct tags, so that the generated code bound a parameter, or
// read a property, of another name than the spec's.
func TestBackslashInANameIsNotAnEscapeSequence(t *testing.T) {
	const name = `xid\u0041dmin`
	spec := `
openapi: 3.0.0
info: {title: t, version: "1"}
paths:
  /x:
    get:
      operationId: getX
      parameters:
        - name: '` + name + `'
          in: query
          schema: {type: string}
      responses:
        "200":
          description: ok
          content:
            application/json:
              schema:
                type: object
                properties:
                  '` + name + `': {type: string}
`
	code, calls := generatedCalls(t, spec, GenerateOptions{StdHTTPServer: true, Client: true, Models: true}, "BindQueryParameterWithOptions")
	require.Len(t, calls, 1)
	require.NotNil(t, calls[0][3])
	assert.Equal(t, name, *calls[0][3])

	// Every struct tag that names the parameter or the property names it as
	// the spec does.
	file, err := parser.ParseFile(token.NewFileSet(), "api.go", code, parser.SkipObjectResolution)
	require.NoError(t, err)
	tags := 0
	ast.Inspect(file, func(n ast.Node) bool {
		field, ok := n.(*ast.Field)
		if !ok || field.Tag == nil {
			return true
		}
		content, err := strconv.Unquote(field.Tag.Value)
		require.NoError(t, err)
		for _, key := range []string{"json", "form"} {
			if value, ok := reflect.StructTag(content).Lookup(key); ok {
				tagName, _, _ := strings.Cut(value, ",")
				assert.Equal(t, name, tagName, "the %s tag %s", key, field.Tag.Value)
				tags++
			}
		}
		return true
	})
	assert.NotZero(t, tags)
}

// A schema of another document is a type of another package, and its
// contents are not validated. As a member of an allOf it is still merged
// into the schema that lists it by the v2 schema merging, and then its
// property names are written into this package's source: encoded, like all
// other text. v1 embeds the member's type instead, and v3 refuses to merge a
// schema of another document.
func TestMergedMemberOfAnotherDocumentIsEncoded(t *testing.T) {
	generate := func(t *testing.T, behavior, name string) (string, error) {
		str := &openapi3.SchemaRef{Value: &openapi3.Schema{Type: &openapi3.Types{"string"}}}
		object := func(property string) *openapi3.Schema {
			return &openapi3.Schema{Type: &openapi3.Types{"object"}, Properties: openapi3.Schemas{property: str}}
		}
		spec := &openapi3.T{
			OpenAPI: "3.0.3",
			Info:    &openapi3.Info{Title: "t", Version: "0"},
			Paths:   openapi3.NewPaths(),
			Components: &openapi3.Components{Schemas: openapi3.Schemas{"Merged": {Value: &openapi3.Schema{
				AllOf: openapi3.SchemaRefs{
					{Ref: "other.yaml#/components/schemas/Base", Value: object(name)},
					{Value: object("own")},
				},
			}}}},
		}
		require.NoError(t, ValidateSpec(spec))

		config := Configuration{
			PackageName:   "api",
			Generate:      GenerateOptions{Models: true},
			ImportMapping: map[string]string{"other.yaml": "example.com/other"},
			// Nothing refers to the schema, which would be pruned.
			OutputOptions: OutputOptions{SkipFmt: true, SkipPrune: true},
		}
		config.Compatibility.SchemaMergingBehavior = behavior
		return Generate(spec, config)
	}

	for _, name := range []string{"x`+" + sinkAuditCanary + "()+`", `x"+` + sinkAuditCanary + `()+"`, "x\n" + sinkAuditCanary + "()\n"} {
		code, err := generate(t, SchemaMergingV1, name)
		require.NoError(t, err)
		assert.Empty(t, sinkAuditCheck(code), "v1, %q", name)
		assert.NotContains(t, code, sinkAuditCanary, "v1 embeds the member's type")

		code, err = generate(t, SchemaMergingV2, name)
		require.NoError(t, err)
		assert.Empty(t, sinkAuditCheck(code), "v2, %q", name)
		assert.Contains(t, code, sinkAuditCanary, "v2 merges the member")

		_, err = generate(t, SchemaMergingV3, name)
		assert.ErrorContains(t, err, "can't be merged", "v3")
	}
}

// A struct type separates its fields with semicolons when it is written on
// one line, and is a valid x-go-type.
func TestGoTypeOverrideWithAStructType(t *testing.T) {
	const spec = `
openapi: 3.0.0
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    Thing:
      type: object
      properties:
        point:
          type: object
          x-go-type: "struct{ X int; Y int }"
`
	swagger, err := openapi3.NewLoader().LoadFromData([]byte(spec))
	require.NoError(t, err)
	require.NoError(t, ValidateSpec(swagger))
	code, err := Generate(swagger, Configuration{
		PackageName:   "api",
		Generate:      GenerateOptions{Models: true},
		OutputOptions: OutputOptions{SkipFmt: true, SkipPrune: true},
	})
	require.NoError(t, err)
	assert.Contains(t, code, "struct{ X int; Y int }")
	assert.Empty(t, sinkAuditCheck(code))
}

// The generated union reads its discriminator through a json struct tag,
// which cannot name a property with a backslash in it: From* would write the
// discriminator under the property's name, and Discriminator would look for
// it under the name of a Go field. Such a name is refused.
func TestDiscriminatorPropertyNameWithABackslashIsRefused(t *testing.T) {
	const spec = `
openapi: 3.0.0
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    Cat:
      type: object
      required: ['pet\u0054ype']
      properties:
        'pet\u0054ype': {type: string}
    Dog:
      type: object
      required: ['pet\u0054ype']
      properties:
        'pet\u0054ype': {type: string}
    Pet:
      oneOf:
        - $ref: '#/components/schemas/Cat'
        - $ref: '#/components/schemas/Dog'
      discriminator:
        propertyName: 'pet\u0054ype'
        mapping:
          cat: '#/components/schemas/Cat'
          dog: '#/components/schemas/Dog'
`
	load := func() *openapi3.T {
		swagger, err := openapi3.NewLoader().LoadFromData([]byte(spec))
		require.NoError(t, err)
		return swagger
	}
	err := ValidateSpec(load())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "discriminator propertyName in schema \"Pet\"")
	assert.Contains(t, err.Error(), "backslash")

	// The generators refuse it themselves, where they read it.
	for _, behavior := range []string{SchemaMergingV1, SchemaMergingV2, SchemaMergingV3} {
		config := Configuration{
			PackageName:   "api",
			Generate:      GenerateOptions{Models: true},
			OutputOptions: OutputOptions{SkipPrune: true},
		}
		config.Compatibility.SchemaMergingBehavior = behavior
		_, err := generateWithoutValidation(load(), config)
		assert.ErrorContains(t, err, "discriminator propertyName may not contain a backslash", behavior)
	}
}

// A discriminator value is written twice: as JSON in a raw string literal,
// which the From* helpers stamp the union with, and as a string literal in
// the switch of ValueByDiscriminator. Both have to read back as the value,
// whatever characters it has: a byte order mark, for one, cannot be in Go
// source as itself.
func TestDiscriminatorValueIsWrittenExactly(t *testing.T) {
	for _, key := range []string{
		"cat",
		"c\ufeffat",
		"\ufeffcat",
		"c\u200bat",
		"c\u2028at",
		"c\ue000at",
		"c\U000f0000at",
		"cät 🙂",
		"<cat> & 'co'",
	} {
		doc := map[string]any{
			"openapi": "3.0.0",
			"info":    map[string]any{"title": "t", "version": "1"},
			"paths":   map[string]any{},
			"components": map[string]any{"schemas": map[string]any{
				"Cat": map[string]any{"type": "object", "required": []string{"petType"}, "properties": map[string]any{"petType": map[string]any{"type": "string"}}},
				"Dog": map[string]any{"type": "object", "required": []string{"petType"}, "properties": map[string]any{"petType": map[string]any{"type": "string"}}},
				"Pet": map[string]any{
					"oneOf": []any{map[string]any{"$ref": "#/components/schemas/Cat"}, map[string]any{"$ref": "#/components/schemas/Dog"}},
					"discriminator": map[string]any{"propertyName": "petType", "mapping": map[string]any{
						key:   "#/components/schemas/Cat",
						"dog": "#/components/schemas/Dog",
					}},
				},
			}},
		}
		data, err := json.Marshal(doc)
		require.NoError(t, err)
		spec, err := openapi3.NewLoader().LoadFromData(data)
		require.NoError(t, err)

		code, err := Generate(spec, Configuration{
			PackageName:   "api",
			Generate:      GenerateOptions{Models: true},
			OutputOptions: OutputOptions{SkipPrune: true},
		})
		require.NoError(t, err, "%q", key)

		file, err := parser.ParseFile(token.NewFileSet(), "api.go", code, parser.SkipObjectResolution)
		require.NoError(t, err, "%q", key)
		var stamped, cases []string
		ast.Inspect(file, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CallExpr:
				// runtime.JSONMerge(b, []byte(`{"petType":"cat"}`))
				if sel, ok := n.Fun.(*ast.SelectorExpr); !ok || sel.Sel.Name != "JSONMerge" || len(n.Args) != 2 {
					return true
				}
				conversion, ok := n.Args[1].(*ast.CallExpr)
				if !ok || len(conversion.Args) != 1 {
					return true
				}
				lit, ok := conversion.Args[0].(*ast.BasicLit)
				if !ok {
					return true
				}
				raw, err := strconv.Unquote(lit.Value)
				require.NoError(t, err)
				var patch map[string]string
				require.NoError(t, json.Unmarshal([]byte(raw), &patch), "%q: the stamp %s", key, lit.Value)
				stamped = append(stamped, patch["petType"])
			case *ast.CaseClause:
				for _, expr := range n.List {
					if lit, ok := expr.(*ast.BasicLit); ok && lit.Kind == token.STRING {
						value, err := strconv.Unquote(lit.Value)
						require.NoError(t, err)
						cases = append(cases, value)
					}
				}
			}
			return true
		})
		assert.Contains(t, stamped, key, "the value From* stamps")
		assert.Contains(t, stamped, "dog")
		assert.Contains(t, cases, key, "the case of ValueByDiscriminator")
	}
}
