package codegen

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"regexp"
	"strconv"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// majorVersion is the last element of an import path such as echo/v5.
var majorVersion = regexp.MustCompile(`/v[0-9]+$`)

func TestGoVariableName(t *testing.T) {
	for name, want := range map[string]string{
		"id":           "id",
		"pet_id":       "petId",
		"value":        "value",
		"1param":       "n1param",
		"type":         "pType",
		"string":       "pString",
		"any":          "pAny",
		"url":          "pUrl",
		"content-type": "pContentType",
		"pathParam0":   "pPathParam0",
	} {
		param := ParameterDefinition{ParamName: name, In: "path", Spec: &openapi3.Parameter{Name: name}}
		assert.Equal(t, want, param.GoVariableName(), name)
	}
}

// TestPathParameterNamesAreFree reads the functions that are generated for a
// path parameter and checks that a parameter named as a package, an argument or
// a variable they use would get another name. If this fails after a change to a
// template, add the name to reservedVariableNames.
func TestPathParameterNamesAreFree(t *testing.T) {
	paths := `
openapi: "3.0.3"
info: {title: t, version: "1"}
security: [{key: []}]
paths:
  /things/{probe}/{when}/{structured}/{plain}:
    post:
      operationId: doThing
      parameters:
        - {name: probe, in: path, required: true, schema: {type: string}}
        - {name: when, in: path, required: true, schema: {type: string, format: date-time}}
        - {name: structured, in: path, required: true, content: {application/json: {schema: {type: string}}}}
        - {name: plain, in: path, required: true, content: {text/plain: {schema: {type: string}}}}
        - {name: q, in: query, schema: {type: string}}
        - {name: qj, in: query, content: {application/json: {schema: {type: object}}}}
        - {name: h, in: header, schema: {type: string}}
        - {name: c, in: cookie, schema: {type: string}}
      requestBody:
        content:
          application/json: {schema: {type: object, properties: {a: {type: string}}}}
          application/x-www-form-urlencoded: {schema: {type: object, properties: {a: {type: string}}}}
          multipart/form-data: {schema: {type: object, properties: {a: {type: string}}}}
          text/plain: {schema: {type: string}}
          application/octet-stream: {schema: {type: string, format: binary}}
      responses:
        "200": {description: ok, content: {application/json: {schema: {type: string}}}}
`
	const components = `components:
  securitySchemes:
    key: {type: apiKey, in: header, name: Key}
`
	// The code for a body differs when it is the only one of its operation.
	for i, contentType := range []string{"application/json", "application/x-www-form-urlencoded",
		"multipart/form-data", "multipart/related", "text/plain", "application/octet-stream"} {
		schema := "{type: object, properties: {a: {type: string}}}"
		if contentType == "text/plain" || contentType == "application/octet-stream" {
			schema = "{type: string}"
		}
		paths += fmt.Sprintf(`  /bodies/%d/{probe}:
    post:
      operationId: sendBody%d
      parameters: [{name: probe, in: path, required: true, schema: {type: string}}]
      requestBody: {required: true, content: {%s: {schema: %s}}}
      responses: {"204": {description: ok}}
`, i, i, contentType, schema)
	}
	spec := paths + components

	for name, generate := range map[string]GenerateOptions{
		"client":   {Client: true},
		"chi":      {ChiServer: true},
		"echo":     {EchoServer: true},
		"echo5":    {Echo5Server: true},
		"fiber":    {FiberServer: true},
		"fiberv3":  {FiberV3Server: true},
		"gin":      {GinServer: true},
		"gorilla":  {GorillaServer: true},
		"iris":     {IrisServer: true},
		"std-http": {StdHTTPServer: true},
	} {
		t.Run(name, func(t *testing.T) {
			swagger, err := openapi3.NewLoader().LoadFromData([]byte(spec))
			require.NoError(t, err)
			generate.Models = true
			generate.Strict = !generate.Client
			code, err := Generate(swagger, Configuration{PackageName: "api", Generate: generate})
			require.NoError(t, err)

			file, err := parser.ParseFile(token.NewFileSet(), "api.go", code, parser.SkipObjectResolution)
			require.NoError(t, err)

			packages := map[string]bool{}
			for _, spec := range file.Imports {
				importPath, err := strconv.Unquote(spec.Path.Value)
				require.NoError(t, err)
				packages[path.Base(majorVersion.ReplaceAllString(importPath, ""))] = true
				if spec.Name != nil {
					packages[spec.Name.Name] = true
				}
			}

			functions := 0
			for _, decl := range file.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Body == nil {
					continue
				}
				names := namesInFunction(fn, packages)
				if !names["probe"] {
					continue
				}
				functions++
				for own := range pathParameters {
					delete(names, own)
				}
				delete(names, "_")
				for name := range names {
					param := ParameterDefinition{ParamName: name, In: "path", Spec: &openapi3.Parameter{Name: name}}
					assert.NotEqual(t, name, param.GoVariableName(), "%s uses %s", fn.Name.Name, name)
				}
			}
			assert.NotZero(t, functions)
		})
	}
}

// pathParameters are the names of the path parameters in the test's spec.
var pathParameters = map[string]bool{"probe": true, "when": true, "structured": true, "plain": true}

// namesInFunction returns the packages a function uses and the names it
// declares where a path parameter would hide them or be hidden by them: for its
// whole body, or in an inner block that uses a path parameter.
func namesInFunction(fn *ast.FuncDecl, packages map[string]bool) map[string]bool {
	names := map[string]bool{}
	addFields := func(lists ...*ast.FieldList) {
		for _, list := range lists {
			if list == nil {
				continue
			}
			for _, field := range list.List {
				for _, name := range field.Names {
					names[name.Name] = true
				}
			}
		}
	}
	addDeclared := func(stmts ...ast.Stmt) {
		for _, stmt := range stmts {
			switch stmt := stmt.(type) {
			case *ast.AssignStmt:
				if stmt.Tok != token.DEFINE {
					continue
				}
				for _, expr := range stmt.Lhs {
					if ident, ok := expr.(*ast.Ident); ok {
						names[ident.Name] = true
					}
				}
			case *ast.DeclStmt:
				for _, spec := range stmt.Decl.(*ast.GenDecl).Specs {
					if value, ok := spec.(*ast.ValueSpec); ok {
						for _, name := range value.Names {
							names[name.Name] = true
						}
					}
				}
			}
		}
	}

	addFields(fn.Recv, fn.Type.Params, fn.Type.Results)
	addDeclared(fn.Body.List...)
	ast.Inspect(fn.Body, func(node ast.Node) bool {
		if selector, ok := node.(*ast.SelectorExpr); ok {
			if ident, ok := selector.X.(*ast.Ident); ok && packages[ident.Name] {
				names[ident.Name] = true
			}
		}
		if node == nil || !usesPathParameter(node) {
			return true
		}
		switch node := node.(type) {
		case *ast.BlockStmt:
			addDeclared(node.List...)
		case *ast.IfStmt:
			addDeclared(node.Init)
		case *ast.FuncLit:
			addFields(node.Type.Params, node.Type.Results)
		}
		return true
	})
	return names
}

func usesPathParameter(node ast.Node) bool {
	uses := false
	ast.Inspect(node, func(node ast.Node) bool {
		if ident, ok := node.(*ast.Ident); ok && pathParameters[ident.Name] {
			uses = true
		}
		return !uses
	})
	return uses
}
