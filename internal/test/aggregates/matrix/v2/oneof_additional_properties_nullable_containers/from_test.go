package matrixv2oneofadditionalpropertiesnullablecontainers

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestUnsetRequiredNullableContainersMarshalAsNull: a subject built in Go
// leaves no union data to carry the required keys, so MarshalJSON writes the
// unset containers itself, as null.
func TestUnsetRequiredNullableContainersMarshalAsNull(t *testing.T) {
	var s Subject
	require.NoError(t, s.FromCat(Cat{Meow: "purr"}))

	b, err := json.Marshal(s)
	require.NoError(t, err)
	assert.JSONEq(t, `{"tags": null, "attrs": null, "meow": "purr"}`, string(b))
}

// TestClearedRequiredNullableContainersMarshalAsNull: UnmarshalJSON keeps the
// decoded keys in the union data too. Setting the fields to nil afterwards
// must write null, not the values the union data still holds.
func TestClearedRequiredNullableContainersMarshalAsNull(t *testing.T) {
	var s Subject
	require.NoError(t, json.Unmarshal([]byte(`{"tags": ["a"], "attrs": {"x": 1}, "meow": "purr"}`), &s))
	s.Tags = nil
	s.Attrs = nil

	b, err := json.Marshal(s)
	require.NoError(t, err)
	assert.JSONEq(t, `{"tags": null, "attrs": null, "meow": "purr"}`, string(b))
}

// TestFromAdoptsVariantContainer: Dog carries tags as well. MarshalJSON always
// writes the subject's own tags, so From* copies the variant's value into the
// unset field, and null doesn't overwrite it.
func TestFromAdoptsVariantContainer(t *testing.T) {
	var s Subject
	require.NoError(t, s.FromDog(Dog{Bark: "woof", Tags: &[]string{"a"}}))
	require.NotNil(t, s.Tags)
	assert.Equal(t, []string{"a"}, *s.Tags)

	b, err := json.Marshal(s)
	require.NoError(t, err)
	assert.JSONEq(t, `{"tags": ["a"], "attrs": null, "bark": "woof"}`, string(b))
}
