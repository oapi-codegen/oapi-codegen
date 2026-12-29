package codegen

import (
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestQualifyExternalTypeNames(t *testing.T) {
	for _, tt := range []struct {
		name     string
		typeExpr string
		expected string
	}{
		{name: "model", typeExpr: "Foo", expected: "ext.Foo"},
		{name: "any", typeExpr: "any", expected: "any"},
		{name: "empty interface", typeExpr: "interface{}", expected: "interface{}"},
		{name: "builtin", typeExpr: "string", expected: "string"},
		{name: "error", typeExpr: "error", expected: "error"},
		{name: "pointer to builtin", typeExpr: "*string", expected: "*string"},
		{name: "pointer to model", typeExpr: "*Foo", expected: "*ext.Foo"},
		{name: "slice of models", typeExpr: "[]Foo", expected: "[]ext.Foo"},
		{name: "array of models", typeExpr: "[4]Foo", expected: "[4]ext.Foo"},
		{name: "slice of builtins", typeExpr: "[]string", expected: "[]string"},
		{name: "map of models", typeExpr: "map[string]Foo", expected: "map[string]ext.Foo"},
		{name: "map keyed by model", typeExpr: "map[Key]*Foo", expected: "map[ext.Key]*ext.Foo"},
		{name: "qualified", typeExpr: "time.Time", expected: "time.Time"},
		{name: "slice of qualified", typeExpr: "[]openapi_types.UUID", expected: "[]openapi_types.UUID"},
		{name: "other external package", typeExpr: "externalRef1.Bar", expected: "externalRef1.Bar"},
		{name: "generic", typeExpr: "Page[Foo, int]", expected: "ext.Page[ext.Foo, int]"},
		{name: "interface methods", typeExpr: "interface{ M(Foo) Bar }", expected: "interface{ M(ext.Foo) ext.Bar }"},
		{
			name:     "struct literal",
			typeExpr: "struct {\n\t// F refers to a Foo\n\tF *Foo `json:\"f,omitempty\"`\n\tS string `json:\"s\"`\n}",
			expected: "struct {\n\t// F refers to a Foo\n\tF *ext.Foo `json:\"f,omitempty\"`\n\tS string `json:\"s\"`\n}",
		},
		{name: "not a type", typeExpr: "not a type!", expected: "not a type!"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expected, qualifyExternalTypeNames(tt.typeExpr, "ext"))
		})
	}
}

func TestEnsureExternalRefsInSchema(t *testing.T) {
	resetGlobalState(t)
	globalState.importMapping = constructImportMapping(map[string]string{"./ext.yaml": "example.com/ext"})
	pkg := globalState.importMapping["./ext.yaml"].Name

	const ref = "./ext.yaml#/components/responses/R"
	for _, tt := range []struct {
		name   string
		schema Schema
		want   string
		isRef  bool
	}{
		{name: "model", schema: Schema{GoType: "Foo"}, want: pkg + ".Foo", isRef: true},
		{name: "builtin", schema: Schema{GoType: "any"}, want: "any"},
		{name: "pointer", schema: Schema{GoType: "*string"}, want: "*string"},
		{name: "slice of models", schema: Schema{GoType: "[]Foo"}, want: "[]" + pkg + ".Foo"},
		{name: "qualified", schema: Schema{GoType: "time.Time"}, want: "time.Time"},
		{name: "struct literal", schema: Schema{GoType: "struct {\n\tF Foo\n}"}, want: "struct {\n\tF " + pkg + ".Foo\n}"},
		// A named type the schema already refers to keeps that name when
		// its Go type isn't a plain model name.
		{name: "qualified ref", schema: Schema{GoType: "string", RefType: pkg + ".OpJSONBody"}, want: pkg + ".OpJSONBody", isRef: true},
		{name: "local ref", schema: Schema{GoType: "string", RefType: "OpParamsQ"}, want: pkg + ".OpParamsQ", isRef: true},
		// These are qualified as they always were.
		{name: "model with ref", schema: Schema{GoType: "Foo", RefType: pkg + ".OpJSONBody"}, want: pkg + ".Foo", isRef: true},
		{name: "struct literal with ref", schema: Schema{GoType: "struct {\n\tF Foo\n}", RefType: "OpBody"}, want: "OpBody", isRef: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			schema := tt.schema
			ensureExternalRefsInSchema(&schema, ref)
			assert.Equal(t, tt.want, schema.TypeDecl())
			assert.Equal(t, tt.isRef, schema.IsRef())
		})
	}

	t.Run("response headers", func(t *testing.T) {
		defs := []ResponseDefinition{{Headers: []ResponseHeaderDefinition{
			{SpecName: "X-Model", Schema: Schema{GoType: "Foo"}},
			{SpecName: "X-Builtin", Schema: Schema{GoType: "string"}},
			// A header $ref into a third document is already qualified.
			{SpecName: "X-Third", Schema: Schema{GoType: "Bar", RefType: "externalRef1.Bar"}},
		}}}
		ensureExternalRefsInResponseDefinitions(&defs, ref)
		assert.Equal(t, pkg+".Foo", defs[0].Headers[0].Schema.TypeDecl())
		assert.Equal(t, "string", defs[0].Headers[1].Schema.TypeDecl())
		assert.Equal(t, "externalRef1.Bar", defs[0].Headers[2].Schema.TypeDecl())
	})

	t.Run("local ref is left alone", func(t *testing.T) {
		schema := Schema{GoType: "any"}
		ensureExternalRefsInSchema(&schema, "#/components/responses/R")
		assert.Equal(t, Schema{GoType: "any"}, schema)
	})
}

const externalTypesCommonSpec = `
openapi: "3.0.4"
info: {title: common, version: "1"}
paths:
  /things/{id}:
    post:
      operationId: updateThing
      parameters:
        - {name: id, in: path, required: true, schema: {type: string}}
        - {name: limit, in: query, schema: {type: integer}}
      requestBody:
        required: true
        content:
          application/json:
            schema: {type: array, items: {$ref: "#/components/schemas/Thing"}}
      responses:
        "200":
          description: ok
          headers:
            X-Thing-ID:
              required: true
              schema: {$ref: "#/components/schemas/ThingID"}
          content:
            application/json:
              schema: {type: array, items: {$ref: "#/components/schemas/Thing"}}
        default:
          description: untyped
          content:
            application/json:
              schema: {}
components:
  schemas:
    ThingID: {type: string}
    Thing:
      type: object
      properties:
        id: {$ref: "#/components/schemas/ThingID"}
  responses:
    Untyped:
      description: untyped
      content:
        application/json:
          schema: {}
    Pointer:
      description: pointer
      content:
        application/json:
          schema: {x-go-type: "*string"}
    Things:
      description: things
      content:
        application/json:
          schema: {type: array, items: {$ref: "#/components/schemas/Thing"}}
`

const externalTypesAPISpec = `
openapi: "3.0.4"
info: {title: api, version: "1"}
paths:
  /things/{id}:
    $ref: "./common.yaml#/paths/~1things~1{id}"
  /untyped:
    get:
      operationId: getUntyped
      responses:
        default: {$ref: "./common.yaml#/components/responses/Untyped"}
  /pointer:
    get:
      operationId: getPointer
      responses:
        default: {$ref: "./common.yaml#/components/responses/Pointer"}
  /things:
    get:
      operationId: listThings
      responses:
        default: {$ref: "./common.yaml#/components/responses/Things"}
`

// Types that come from an import-mapped document but are not named types of
// it are qualified only where they name the document's models.
func TestExternalTypeQualification(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "common.yaml"), []byte(externalTypesCommonSpec), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "api.yaml"), []byte(externalTypesAPISpec), 0o600))

	loader := openapi3.NewLoader()
	loader.IsExternalRefsAllowed = true
	swagger, err := loader.LoadFromFile(filepath.Join(dir, "api.yaml"))
	require.NoError(t, err)

	code, err := Generate(swagger, Configuration{
		PackageName: "api",
		Generate: GenerateOptions{
			StdHTTPServer: true,
			Strict:        true,
			Models:        true,
			Client:        true,
		},
		ImportMapping: map[string]string{"./common.yaml": "example.com/common"},
	})
	require.NoError(t, err)

	// A reusable response reached from a non-fixed status code.
	assertField(t, code, "Body", "any")
	assertField(t, code, "Body", "*string")
	assertField(t, code, "Body", "[]externalRef0.Thing")
	assert.NotContains(t, code, "externalRef0.any")
	assert.NotContains(t, code, "externalRef0.*string")

	// An operation of a path item reused by $ref.
	assertField(t, code, "Limit", "*int")
	assertField(t, code, "Id", "string")
	assert.Contains(t, code, "type UpdateThingJSONRequestBody = externalRef0.UpdateThingJSONBody")
	assertField(t, code, "XThingID", "externalRef0.ThingID")
	assertField(t, code, "JSON200", "*[]externalRef0.Thing")
	assertField(t, code, "JSONDefault", "*any")
	assert.NotContains(t, code, "externalRef0.string")
	assert.NotContains(t, code, "externalRef0.int")
}

const parameterAliasCommonSpec = `
openapi: "3.0.4"
info: {title: common, version: "1"}
paths:
  /things:
    get:
      operationId: getThing
      parameters:
        - $ref: "#/components/parameters/Shared"
      responses:
        "204": {description: ok}
components:
  parameters:
    Shared: {name: shared, in: query, schema: {type: integer}}
`

const parameterAliasAPISpec = `
openapi: "3.0.4"
info: {title: api, version: "1"}
paths:
  /things:
    $ref: "./common.yaml#/paths/~1things"
  /local:
    get:
      operationId: getLocal
      parameters:
        - $ref: "#/components/parameters/Shared"
      responses:
        "204": {description: ok}
    put:
      operationId: putLocal
      parameters:
        - $ref: "#/components/parameters/Imported"
      responses:
        "204": {description: ok}
components:
  parameters:
    Shared: {$ref: "#/components/parameters/Local"}
    Local: {name: local, in: query, schema: {type: string}}
    Imported: {$ref: "./common.yaml#/components/parameters/Shared"}
`

// A components/parameters entry that is a $ref to another entry is typed by
// that entry (issue #2772), but only where the $ref to it is one of this
// document. The same $ref in a path item of an import-mapped document points
// into that document's components.
func TestParameterAliasAcrossDocuments(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "common.yaml"), []byte(parameterAliasCommonSpec), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "api.yaml"), []byte(parameterAliasAPISpec), 0o600))

	loader := openapi3.NewLoader()
	loader.IsExternalRefsAllowed = true
	swagger, err := loader.LoadFromFile(filepath.Join(dir, "api.yaml"))
	require.NoError(t, err)

	code, err := Generate(swagger, Configuration{
		PackageName: "api",
		Generate: GenerateOptions{
			Models: true,
			Client: true,
		},
		ImportMapping: map[string]string{"./common.yaml": "example.com/common"},
	})
	require.NoError(t, err)

	// This document's Shared is its Local under a second name.
	assertField(t, code, "Local", "*Local")
	assert.NotContains(t, code, "*Shared ")

	// The other document's Shared, in the path item taken from it, is not.
	assertField(t, code, "Shared", "*externalRef0.Shared")

	// An entry that is a $ref into the other document is declared here, under
	// a name made from the one it has there.
	assert.Contains(t, code, "type ExternalRef0Shared = int")
	assertField(t, code, "Shared", "*ExternalRef0Shared")
}

type mapImporter struct {
	pkgs     map[string]*types.Package
	fallback types.Importer
}

func (m mapImporter) Import(path string) (*types.Package, error) {
	if pkg, ok := m.pkgs[path]; ok {
		return pkg, nil
	}
	return m.fallback.Import(path)
}

func typeCheckGeneratedPackages(t *testing.T, commonCode, apiCode string) {
	t.Helper()
	fset := token.NewFileSet()

	const runtimeStub = `package runtime
import "io"
type ParamLocation string
const ParamLocationHeader ParamLocation = "header"
type BindStyledParameterOptions struct {
	ParamLocation ParamLocation
	Explode       bool
	Required      bool
	Type          string
	Format        string
	Types         []string
}
type StyleParamOptions struct {
	ParamLocation ParamLocation
	Type          string
	Format        string
}
func JSONMarshal(v any) ([]byte, error) { return nil, nil }
func JSONUnmarshal(data []byte, v any) error { return nil }
func JSONMarshalWrite(w io.Writer, v any) error { return nil }
func JSONMerge(dst, src []byte) ([]byte, error) { return nil, nil }
func BindStyledParameterWithOptions(style, name, value string, dest any, opts BindStyledParameterOptions) error { return nil }
func StyleParamWithOptions(style string, explode bool, name string, val any, opts StyleParamOptions) (string, error) { return "", nil }
`
	stdImporter := importer.Default()
	checkPkg := func(pkgPath, name, src string, extra map[string]*types.Package) *types.Package {
		f, err := parser.ParseFile(fset, name+".go", src, 0)
		require.NoError(t, err, "generated %s must parse", name)
		cfg := types.Config{
			Importer: mapImporter{pkgs: extra, fallback: stdImporter},
		}
		pkg, err := cfg.Check(pkgPath, fset, []*ast.File{f}, nil)
		require.NoError(t, err, "generated %s must type-check:\n%s", name, src)
		return pkg
	}

	runtimePkg := checkPkg("github.com/oapi-codegen/runtime", "runtime", runtimeStub, nil)
	commonPkg := checkPkg("example.com/common", "common", commonCode, map[string]*types.Package{
		"github.com/oapi-codegen/runtime": runtimePkg,
	})
	_ = checkPkg("example.com/api", "api", apiCode, map[string]*types.Package{
		"github.com/oapi-codegen/runtime": runtimePkg,
		"example.com/common":              commonPkg,
	})
}

func TestExternalRefResponseHeaderContent(t *testing.T) {
	const commonSpec = `
openapi: "3.0.4"
info: {title: common, version: "1"}
paths: {}
components:
  schemas:
    Meta:
      type: object
      properties:
        id: {type: string}
  headers:
    JsonMeta:
      content:
        application/json:
          schema: {$ref: "#/components/schemas/Meta"}
    EnumHeader:
      content:
        application/json:
          schema:
            type: object
            properties:
              meta: {$ref: "#/components/schemas/Meta"}
              state:
                type: string
                enum: [active, paused]
    ExtraHeader:
      content:
        application/json:
          schema:
            type: object
            properties:
              primary: {$ref: "#/components/schemas/Meta"}
              status:
                type: string
                enum: [open, closed]
            additionalProperties:
              $ref: "#/components/schemas/Meta"
  responses:
    WithContentHeader:
      description: ok
      headers:
        X-Resp-Meta:
          content:
            application/json:
              schema: {$ref: "#/components/schemas/Meta"}
        X-Resp-Enum:
          content:
            application/json:
              schema:
                type: object
                properties:
                  meta: {$ref: "#/components/schemas/Meta"}
                  kind:
                    type: string
                    enum: [fast, slow]
        X-Resp-Extra:
          content:
            application/json:
              schema:
                type: object
                properties:
                  primary: {$ref: "#/components/schemas/Meta"}
                additionalProperties:
                  $ref: "#/components/schemas/Meta"
`
	const apiSpec = `
openapi: "3.0.4"
info: {title: api, version: "1"}
paths:
  /direct:
    get:
      operationId: getDirect
      responses:
        "204":
          description: ok
          headers:
            X-Header-Meta:
              $ref: "./common.yaml#/components/headers/JsonMeta"
            X-Header-Enum:
              $ref: "./common.yaml#/components/headers/EnumHeader"
            X-Header-Extra:
              $ref: "./common.yaml#/components/headers/ExtraHeader"
  /via-response:
    get:
      operationId: getViaResponse
      responses:
        "204":
          $ref: "./common.yaml#/components/responses/WithContentHeader"
`
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "common.yaml"), []byte(commonSpec), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "api.yaml"), []byte(apiSpec), 0o600))

	commonLoader := openapi3.NewLoader()
	commonLoader.IsExternalRefsAllowed = true
	commonSwagger, err := commonLoader.LoadFromFile(filepath.Join(dir, "common.yaml"))
	require.NoError(t, err)
	commonCode, err := Generate(commonSwagger, Configuration{
		PackageName: "common",
		Generate: GenerateOptions{
			Models:        true,
			StdHTTPServer: true,
			Strict:        true,
		},
		OutputOptions: OutputOptions{
			SkipPrune: true,
		},
	})
	require.NoError(t, err)

	apiLoader := openapi3.NewLoader()
	apiLoader.IsExternalRefsAllowed = true
	swagger, err := apiLoader.LoadFromFile(filepath.Join(dir, "api.yaml"))
	require.NoError(t, err)

	t.Run("default", func(t *testing.T) {
		code, err := Generate(swagger, Configuration{
			PackageName: "api",
			Generate: GenerateOptions{
				StdHTTPServer: true,
				Strict:        true,
				Models:        true,
				Client:        true,
			},
			ImportMapping: map[string]string{"./common.yaml": "example.com/common"},
		})
		require.NoError(t, err)

		assertField(t, code, "XHeaderMeta", "*externalRef0.Meta")
		assertField(t, code, "XRespMeta", "*externalRef0.Meta")
		assertField(t, code, "XHeaderExtra", "*GetDirect204ResponseHeadersXHeaderExtra")
		assertField(t, code, "XRespExtra", "*GetViaResponse204ResponseHeadersXRespExtra")
		assert.Contains(t, code, "State *GetDirect204ResponseHeadersXHeaderEnumState")
		assert.NotContains(t, code, "externalRef0.GetDirect204ResponseHeaders")
		assert.NotContains(t, code, "externalRef0.GetViaResponse204ResponseHeaders")
		assert.Contains(t, code, "AdditionalProperties map[string]externalRef0.Meta")
		assert.Contains(t, code, `runtime.JSONUnmarshal([]byte(values[0]), &headers.XHeaderMeta)`)
		assert.Contains(t, code, `runtime.JSONUnmarshal([]byte(values[0]), &headers.XRespMeta)`)
		assert.Contains(t, code, `runtime.JSONMarshal(response.Headers.XHeaderMeta)`)
		assert.Contains(t, code, `runtime.JSONMarshal(response.Headers.XRespMeta)`)

		typeCheckGeneratedPackages(t, commonCode, code)
	})

	t.Run("generate-types-for-anonymous-schemas", func(t *testing.T) {
		code, err := Generate(swagger, Configuration{
			PackageName: "api",
			Generate: GenerateOptions{
				StdHTTPServer: true,
				Strict:        true,
				Models:        true,
				Client:        true,
			},
			OutputOptions: OutputOptions{
				GenerateTypesForAnonymousSchemas: true,
			},
			ImportMapping: map[string]string{"./common.yaml": "example.com/common"},
		})
		require.NoError(t, err)

		assertField(t, code, "XHeaderEnum", "*GetDirect204ResponseHeadersXHeaderEnum")
		assertField(t, code, "XRespEnum", "*GetViaResponse204ResponseHeadersXRespEnum")
		assert.NotContains(t, code, "externalRef0.GetDirect204ResponseHeaders")
		assert.NotContains(t, code, "externalRef0.GetViaResponse204ResponseHeaders")

		typeCheckGeneratedPackages(t, commonCode, code)
	})
}
