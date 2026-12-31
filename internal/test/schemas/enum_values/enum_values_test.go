package enumvalues

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// assertEnumValues uses Go generics so the compiler enforces that got and want
// share the exact same enum slice type []T.
func assertEnumValues[T interface {
	comparable
	Valid() bool
}](t *testing.T, got, want []T) {
	t.Helper()
	require.Equal(t, want, got)
	for _, v := range got {
		assert.True(t, v.Valid())
	}
}

func TestEnumValues(t *testing.T) {
	t.Run("string enum", func(t *testing.T) {
		got := Status("").Values()
		assertEnumValues(t, got, []Status{Active, Closed, Pending})
		// Coexists with a schema named StatusValues.
		assert.Equal(t, StatusValues{Active, Closed, Pending}, got)
	})

	t.Run("integer enum", func(t *testing.T) {
		assertEnumValues(t, Priority(0).Values(), []Priority{PriorityN1, PriorityN2, PriorityN3})
	})

	t.Run("number enum", func(t *testing.T) {
		assertEnumValues(t, Ratio(0).Values(), []Ratio{RatioN05, RatioN1})
	})

	t.Run("boolean enum", func(t *testing.T) {
		assertEnumValues(t, Flag(false).Values(), []Flag{False, True})
	})

	t.Run("prefixed colliding enums including values member", func(t *testing.T) {
		assertEnumValues(t, ColorA("").Values(), []ColorA{ColorAGreen, ColorARed})
		assertEnumValues(t, ColorB("").Values(), []ColorB{ColorBBlue, ColorBRed})
		assertEnumValues(t, FieldKind("").Values(), []FieldKind{FieldKindKeys, FieldKindValues})
		assertEnumValues(t, MapPart("").Values(), []MapPart{MapPartEntries, MapPartKeys})
	})

	t.Run("inline property enum", func(t *testing.T) {
		assertEnumValues(t, ItemKind("").Values(), []ItemKind{Book, Movie})
	})

	t.Run("server url enum", func(t *testing.T) {
		assertEnumValues(t, ApiEnvVariable("").Values(), []ApiEnvVariable{
			ApiEnvVariableDev,
			ApiEnvVariableProd,
			ApiEnvVariableStaging,
		})
	})

	t.Run("returns a fresh slice each call", func(t *testing.T) {
		first := Status("").Values()
		first[0] = Status("mutated")
		first = append(first, Status("extra"))
		_ = first

		second := Status("").Values()
		assertEnumValues(t, second, []Status{Active, Closed, Pending})
	})
}
