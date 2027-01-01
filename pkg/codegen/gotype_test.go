package codegen

import (
	"go/ast"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTypeIdents(t *testing.T) {
	for decl, want := range map[string][]string{
		"Foo":                     {"Foo"},
		"(Foo)":                   {"Foo"},
		"*[]map[Key]Value":        {"Key", "Value"},
		"[N]Elem":                 {"Elem"},
		"pkg.Name":                nil,
		"Generic[Arg, pkg.Other]": {"Generic", "Arg"},
		"struct {\n\tF *Foo `json:\"f\"`\n\tG string\n\tEmbedded\n}": {"Foo", "string", "Embedded"},
		"interface {\n\tM(In) Out\n\tBase\n}":                        {"In", "Out", "Base"},
		"func(A, ...B) (C, error)":                                   {"A", "B", "C", "error"},
		"chan<- Msg":                                                 {"Msg"},
	} {
		t.Run(decl, func(t *testing.T) {
			expr, _, ok := parseGoType(decl)
			require.True(t, ok)
			var got []string
			typeIdents(expr, func(id *ast.Ident) bool {
				got = append(got, id.Name)
				return true
			})
			assert.Equal(t, want, got)
		})
	}
}

func TestTypeIdentsStops(t *testing.T) {
	expr, _, ok := parseGoType("map[A]B")
	require.True(t, ok)
	var got []string
	typeIdents(expr, func(id *ast.Ident) bool {
		got = append(got, id.Name)
		return false
	})
	assert.Equal(t, []string{"A"}, got)
}

func TestParseGoType(t *testing.T) {
	_, _, ok := parseGoType("not a type (")
	assert.False(t, ok)

	expr, _, ok := parseGoType("((*Foo))")
	require.True(t, ok)
	_, isStar := unparen(expr).(*ast.StarExpr)
	assert.True(t, isStar)
}

func TestGoTypeIsNamed(t *testing.T) {
	for decl, want := range map[string]bool{
		"Foo":                     true,
		"(Foo)":                   true,
		"time.Time":               true,
		"openapi_types.UUID":      true,
		"Box[Pet]":                true,
		"pkg.Box[A, pkg.B]":       true,
		"(pkg.Box[A])":            true,
		"string":                  false,
		"any":                     false,
		"error":                   false,
		"[]Foo":                   false,
		"[3]Foo":                  false,
		"map[string]Foo":          false,
		"*Foo":                    false,
		"interface{}":             false,
		"func() error":            false,
		"chan Foo":                false,
		"struct {\n\tA string\n}": false,
		"not a type (":            false,
		"":                        false,
	} {
		t.Run(decl, func(t *testing.T) {
			assert.Equal(t, want, goTypeIsNamed(decl))
		})
	}
}

func TestGoTypeIsPackageQualified(t *testing.T) {
	for decl, want := range map[string]bool{
		"time.Time":                true,
		"string":                   true,
		"[]time.Time":              true,
		"pkg.Box[pkg.Pet, string]": true,
		"map[string]pkg.Value":     true,
		"Foo":                      false,
		"[]Foo":                    false,
		"pkg.Box[Foo]":             false,
		"struct {\n\tA Foo\n}":     false,
		"not a type (":             false,
	} {
		t.Run(decl, func(t *testing.T) {
			assert.Equal(t, want, goTypeIsPackageQualified(decl))
		})
	}
}
