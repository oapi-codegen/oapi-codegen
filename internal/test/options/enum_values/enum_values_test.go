package enumvalues

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEnumValuesFunctions(t *testing.T) {
	t.Run("string enum", func(t *testing.T) {
		got := Status("").Values()
		require.Equal(t, []Status{Active, Closed, Pending}, got)
		for _, v := range got {
			assert.True(t, v.Valid())
		}
		// Coexists with a schema named StatusValues.
		assert.Equal(t, StatusValues{Active, Closed, Pending}, got)
	})

	t.Run("integer enum", func(t *testing.T) {
		got := Priority(0).Values()
		require.Equal(t, []Priority{N1, N2, N3}, got)
		for _, v := range got {
			assert.True(t, v.Valid())
		}
	})

	t.Run("prefixed colliding enums including values member", func(t *testing.T) {
		assert.Equal(t, []ColorA{ColorAGreen, ColorARed}, ColorA("").Values())
		assert.Equal(t, []ColorB{ColorBBlue, ColorBRed}, ColorB("").Values())
		assert.Equal(t, []FieldKind{FieldKindKeys, FieldKindValues}, FieldKind("").Values())
		assert.Equal(t, []MapPart{MapPartEntries, MapPartKeys}, MapPart("").Values())
	})

	t.Run("inline property enum", func(t *testing.T) {
		assert.Equal(t, []ItemKind{Book, Movie}, ItemKind("").Values())
	})

	t.Run("server url enum", func(t *testing.T) {
		assert.Equal(t, []ApiEnvVariable{
			ApiEnvVariableDev,
			ApiEnvVariableProd,
			ApiEnvVariableStaging,
		}, ApiEnvVariable("").Values())
	})

	t.Run("returns a fresh slice each call", func(t *testing.T) {
		first := Status("").Values()
		first[0] = Status("mutated")
		first = append(first, Status("extra"))
		_ = first

		second := Status("").Values()
		assert.Equal(t, []Status{Active, Closed, Pending}, second)
	})
}
