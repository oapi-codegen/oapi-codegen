package responsesnonjsonnestedtypes

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The generator emitted the constants and the Valid method of an enum nested
// in an XML, YAML or HAL+JSON response without declaring the enum's type, so
// the package did not compile (issue #2750). These tests exist primarily to
// prove that it does: they would not type-check if the client's response
// fields named a type which is not declared.

func TestClientResponseFieldsUseDeclaredEnums(t *testing.T) {
	code := InvalidId
	reason := QueueFull
	kind := User
	field := ListThings422HALJSONResponseBodyFieldName
	severity := High

	var resp ListThingsResponse
	resp.XML400 = &struct {
		Code *ListThings400XMLResponseBodyCode `json:"code,omitempty"`
	}{Code: &code}
	resp.HALJSON422 = &struct {
		Field *ListThings422HALJSONResponseBodyField `json:"field,omitempty"`
	}{Field: &field}
	resp.XML500 = &struct {
		Severity *ListThings500XMLResponseBodySeverity `json:"severity,omitempty"`
	}{Severity: &severity}

	assert.True(t, resp.XML400.Code.Valid())
	assert.True(t, resp.HALJSON422.Field.Valid())
	assert.True(t, resp.XML500.Severity.Valid())
	assert.True(t, reason.Valid())
	assert.True(t, kind.Valid())
	assert.False(t, ListThings400XMLResponseBodyCode("other").Valid())
}

// A callback operation's response types are declared like a path operation's.
func TestCallbackResponseEnumIsDeclared(t *testing.T) {
	assert.True(t, Rejected.Valid())
	assert.False(t, ThingCreated400XMLResponseBodyProblem("other").Valid())
}

// A nested oneOf and a nested object with additionalProperties have methods as
// well as a type; both must be usable.
func TestNestedUnionAndAdditionalPropertiesAreDeclared(t *testing.T) {
	text := "locked by another job"
	var detail ListThings409YAMLResponseBody_Detail
	require.NoError(t, detail.FromListThings409YAMLResponseBodyDetail0(ListThings409YAMLResponseBodyDetail0{Text: &text}))

	got, err := detail.AsListThings409YAMLResponseBodyDetail0()
	require.NoError(t, err)
	require.NotNil(t, got.Text)
	assert.Equal(t, text, *got.Text)

	var extra ListThings409YAMLResponseBody_Extra
	extra.Set("attempts", 3)
	attempts, found := extra.Get("attempts")
	assert.True(t, found)
	assert.Equal(t, 3, attempts)
}

func TestClientResponseRootsAreDeclared(t *testing.T) {
	resp := ListThingsResponse{
		XML424:     &ListThings424XMLResponseBody{},
		YAML425:    &ListThings425YAMLResponseBody{},
		HALJSON426: &ListThings426HALJSONResponseBody{},
	}
	require.NoError(t, resp.XML424.FromListThings424XMLResponseBody0("retry"))
	message, err := resp.XML424.AsListThings424XMLResponseBody0()
	require.NoError(t, err)
	assert.Equal(t, "retry", message)

	resp.YAML425.Set("count", 2)
	resp.HALJSON426.Set("count", 3)
	count, ok := resp.YAML425.Get("count")
	assert.True(t, ok)
	assert.Equal(t, 2, count)
	count, ok = resp.HALJSON426.Get("count")
	assert.True(t, ok)
	assert.Equal(t, 3, count)
}
