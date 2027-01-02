package schemasenums

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/oapi-codegen/oapi-codegen/v2/pkg/codegen"
	"github.com/stretchr/testify/require"
)

// issue-illegal_enum_names: codegen must produce valid, unique Go identifiers
// for enum values that are empty strings, contain spaces, hyphens, leading
// digits, leading/trailing underscores, or that collide after normalization.
func TestIllegalEnumNames(t *testing.T) {
	swagger, err := openapi3.NewLoader().LoadFromFile("spec.yaml")
	require.NoError(t, err)

	opts := codegen.Configuration{
		PackageName: "schemasenums",
		Generate: codegen.GenerateOptions{
			EchoServer:   true,
			Client:       true,
			Models:       true,
			EmbeddedSpec: true,
		},
	}

	code, err := codegen.Generate(swagger, opts)
	require.NoError(t, err)

	f, err := parser.ParseFile(token.NewFileSet(), "", code, parser.AllErrors)
	require.NoError(t, err)

	constDefs := make(map[string]string)
	for _, d := range f.Decls {
		decl, ok := d.(*ast.GenDecl)
		if !ok || decl.Tok != token.CONST {
			continue
		}

		for _, s := range decl.Specs {
			spec, ok := s.(*ast.ValueSpec)
			if !ok {
				continue
			}

			if v, ok := spec.Names[0].Obj.Decl.(*ast.ValueSpec).Values[0].(*ast.BasicLit); ok {
				constDefs[spec.Names[0].Name] = v.Value
			}
		}
	}

	require.Equal(t, `""`, constDefs["BarEmpty"])
	require.Equal(t, `"Bar"`, constDefs["BarBar"])
	require.Equal(t, `"Foo"`, constDefs["BarFoo"])
	require.Equal(t, `"Foo Bar"`, constDefs["BarFooBar"])
	require.Equal(t, `"Foo-Bar"`, constDefs["BarFooBar1"])
	require.Equal(t, `"1Foo"`, constDefs["BarN1Foo"])
	require.Equal(t, `" Foo"`, constDefs["BarFoo1"])
	require.Equal(t, `" Foo "`, constDefs["BarFoo2"])
	require.Equal(t, `"_Foo_"`, constDefs["BarUnderscoreFoo"])
	require.Equal(t, `"1"`, constDefs["BarN1"])
}

// From issue-1137: x-go-enum-ci generates case-insensitive Valid() checks.
func TestCaseInsensitiveEnumValid(t *testing.T) {
	testCases := []struct {
		name  string
		value CaseInsensitiveStatus
		want  bool
	}{
		{name: "exact lowercase", value: "active", want: true},
		{name: "uppercase", value: "ACTIVE", want: true},
		{name: "mixed case underscore", value: "In_Progress", want: true},
		{name: "exact mixed case", value: "Done", want: true},
		{name: "lowercase variant", value: "done", want: true},
		{name: "unknown value", value: "archived", want: false},
		{name: "empty value", value: "", want: false},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, tc.value.Valid())
		})
	}
}
