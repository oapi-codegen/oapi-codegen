package optionsskipdescriptionnameprefix

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// docComments returns the doc comments in the generated code, as godoc and IDEs
// read them: by type name, and by "Type.Field" for struct fields.
func docComments(t *testing.T) map[string]string {
	t.Helper()

	file, err := parser.ParseFile(token.NewFileSet(), "skip_description_name_prefix.gen.go", nil, parser.ParseComments)
	require.NoError(t, err)

	docs := map[string]string{}
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.TYPE {
			continue
		}
		for _, spec := range gen.Specs {
			typ := spec.(*ast.TypeSpec)
			doc := typ.Doc
			if doc == nil {
				doc = gen.Doc
			}
			docs[typ.Name.Name] = doc.Text()

			if st, ok := typ.Type.(*ast.StructType); ok {
				for _, field := range st.Fields.List {
					for _, name := range field.Names {
						docs[typ.Name.Name+"."+name.Name] = field.Doc.Text()
					}
				}
			}
		}
	}
	return docs
}

// From issue-1333: a description that starts with the name must not have the
// name repeated in front of it.
func TestDescriptionsAreNotPrefixed(t *testing.T) {
	docs := docComments(t)

	for name, want := range map[string]string{
		"Error":                  "Error is returned when a request fails.\n",
		"Error.Code":             "Code is a machine-readable error code.\n",
		"Error.Message":          "Message is a human-readable message.\nIt may span lines.\n",
		"Error.Reason":           "Reason is the former error code.\nDeprecated: use code\n",
		"Severity":               "Severity says how bad an error is.\n",
		"ListErrorsParams.Limit": "Limit is the maximum number of errors to return.\n",
		// Parameters whose content isn't decoded take another path.
		"Filter": "Filter is an expression in our own syntax.\nIt is passed on as it is.\n",
		"Sort":   "Sort is given in one of two syntaxes.\n",
	} {
		assert.Equal(t, want, docs[name], name)
	}
}

// Comments that don't come from a description are sentences about the name, and
// keep it.
func TestOtherCommentsKeepTheName(t *testing.T) {
	docs := docComments(t)

	assert.Equal(t, "Undescribed defines model for Undescribed.\n", docs["Undescribed"])
	assert.Equal(t, "bearerContextKey is the context key for bearer security scheme\n", docs["bearerContextKey"])
	assert.Contains(t, docs, "Error.Plain")
	assert.Empty(t, docs["Error.Plain"])
}
