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

// Every expectation below lists the values in the order spec.yaml does, which
// is the order Values() promises.
func TestEnumValues(t *testing.T) {
	t.Run("string enum", func(t *testing.T) {
		got := Status("").Values()
		assertEnumValues(t, got, []Status{Pending, Active, Closed})
		// Coexists with a schema named StatusValues.
		assert.Equal(t, StatusValues{Pending, Active, Closed}, got)
	})

	t.Run("integer enum", func(t *testing.T) {
		assertEnumValues(t, Priority(0).Values(), []Priority{PriorityN1, PriorityN2, PriorityN3})
	})

	t.Run("integer enum whose constant names sort differently", func(t *testing.T) {
		assertEnumValues(t, Level(0).Values(), []Level{LevelN1, LevelN2, LevelN10})
	})

	t.Run("integer enum named by x-enum-varnames", func(t *testing.T) {
		got := Medal(0).Values()
		assertEnumValues(t, got, []Medal{Gold, Silver, Bronze})
		assert.Equal(t, []Medal{3, 2, 1}, got)
	})

	t.Run("number enum", func(t *testing.T) {
		assertEnumValues(t, Ratio(0).Values(), []Ratio{RatioN05, RatioN1})
	})

	t.Run("boolean enum", func(t *testing.T) {
		assertEnumValues(t, Flag(false).Values(), []Flag{True, False})
	})

	t.Run("prefixed colliding enums including values member", func(t *testing.T) {
		assertEnumValues(t, ColorA("").Values(), []ColorA{ColorARed, ColorAGreen})
		assertEnumValues(t, ColorB("").Values(), []ColorB{ColorBRed, ColorBBlue})
		assertEnumValues(t, FieldKind("").Values(), []FieldKind{FieldKindKeys, FieldKindValues})
		assertEnumValues(t, MapPart("").Values(), []MapPart{MapPartKeys, MapPartEntries})
	})

	t.Run("inline property enum", func(t *testing.T) {
		assertEnumValues(t, ItemKind("").Values(), []ItemKind{Book, Movie})
	})

	t.Run("server url enum", func(t *testing.T) {
		assertEnumValues(t, ApiEnvVariable("").Values(), []ApiEnvVariable{
			ApiEnvVariableDev,
			ApiEnvVariableStaging,
			ApiEnvVariableProd,
		})
	})

	t.Run("returns a fresh slice each call", func(t *testing.T) {
		first := Status("").Values()
		first[0] = Status("mutated")
		first = append(first, Status("extra"))
		_ = first

		second := Status("").Values()
		assertEnumValues(t, second, []Status{Pending, Active, Closed})
	})
}
