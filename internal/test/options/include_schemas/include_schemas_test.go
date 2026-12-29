package optionsincludeschemas

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The listed types compile only if the types of the schemas they reference,
// directly or not, are generated as well.
var _ = Book{
	Title: "title",
	Author: &Author{
		Address: &Address{},
	},
	Tags: &[]Tag{Fiction, Science},
}

var _ = Category{Parent: &Category{}}

// TestOnlyIncludedSchemasAreGenerated checks that no type is generated for a
// schema that is neither listed nor referenced by a listed schema: Article,
// which references a generated schema, and Publisher, which is referenced by
// nothing.
func TestOnlyIncludedSchemasAreGenerated(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "include_schemas.gen.go", nil, 0)
	require.NoError(t, err)

	var types []string
	for _, decl := range f.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.TYPE {
			continue
		}
		for _, spec := range gd.Specs {
			types = append(types, spec.(*ast.TypeSpec).Name.Name)
		}
	}

	assert.ElementsMatch(t, []string{"Address", "Author", "Book", "Category", "Tag"}, types)
}
