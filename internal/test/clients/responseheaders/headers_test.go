package responseheaders

import (
	"bytes"
	"io"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func makeResponse(status int, headers map[string]string, body string) *http.Response {
	h := http.Header{}
	h.Set("Content-Type", "application/json")
	for k, v := range headers {
		h.Set(k, v)
	}
	return &http.Response{
		StatusCode: status,
		Header:     h,
		Body:       io.NopCloser(bytes.NewBufferString(body)),
	}
}

func TestParsesDeclaredResponseHeaders(t *testing.T) {
	rsp, err := ParseGetFooResponse(makeResponse(200, map[string]string{
		"bar":          "bar-value",
		"x-request-id": "42",
	}, `{"foo":"hello"}`))
	require.NoError(t, err)

	require.NotNil(t, rsp.Headers200)
	require.NotNil(t, rsp.Headers200.Bar)
	assert.Equal(t, "bar-value", *rsp.Headers200.Bar)
	assert.Equal(t, 42, rsp.Headers200.XRequestId)
	assert.Nil(t, rsp.Headers404)
	assert.Nil(t, rsp.HeadersDefault)
}

func TestParsesNullableResponseHeader(t *testing.T) {
	rsp, err := ParseGetFooResponse(makeResponse(200, map[string]string{
		"x-request-id":  "42",
		"x-next-cursor": "cursor-value",
	}, `{"foo":"hello"}`))
	require.NoError(t, err)

	require.NotNil(t, rsp.Headers200)
	require.True(t, rsp.Headers200.XNextCursor.IsSpecified())
	assert.Equal(t, "cursor-value", rsp.Headers200.XNextCursor.MustGet())
}

func TestAbsentNullableResponseHeaderIsUnspecified(t *testing.T) {
	rsp, err := ParseGetFooResponse(makeResponse(200, nil, `{"foo":"hello"}`))
	require.NoError(t, err)

	require.NotNil(t, rsp.Headers200)
	assert.False(t, rsp.Headers200.XNextCursor.IsSpecified())
}

func TestParsesComponentResponseHeaders(t *testing.T) {
	rsp, err := ParseGetFooResponse(makeResponse(404, map[string]string{
		"trace-id": "abc",
	}, `{}`))
	require.NoError(t, err)

	require.NotNil(t, rsp.Headers404)
	assert.Equal(t, "abc", rsp.Headers404.TraceId)
	assert.Nil(t, rsp.Headers200)
}

func TestAbsentOptionalHeaderLeavesFieldNil(t *testing.T) {
	rsp, err := ParseGetFooResponse(makeResponse(200, nil, `{"foo":"hello"}`))
	require.NoError(t, err)

	require.NotNil(t, rsp.Headers200)
	assert.Nil(t, rsp.Headers200.Bar)
	// Absent required headers are tolerated (spec-violating server); the
	// field is left at its zero value rather than failing the parse.
	assert.Equal(t, 0, rsp.Headers200.XRequestId)
}

func TestParsesDefaultResponseHeaders(t *testing.T) {
	rsp, err := ParseGetFooResponse(makeResponse(500, map[string]string{
		"retry-after": "3",
	}, ``))
	require.NoError(t, err)

	require.NotNil(t, rsp.HeadersDefault)
	require.NotNil(t, rsp.HeadersDefault.RetryAfter)
	assert.Equal(t, 3, *rsp.HeadersDefault.RetryAfter)
}

func TestMalformedHeaderValueErrors(t *testing.T) {
	_, err := ParseGetFooResponse(makeResponse(200, map[string]string{
		"x-request-id": "not-a-number",
	}, `{"foo":"hello"}`))
	assert.Error(t, err)
}

func TestStartJobDoesNotBindDefaultHeadersOn202(t *testing.T) {
	rsp, err := ParseStartJobResponse(makeResponse(202, map[string]string{
		"retry-after": "Wed, 21 Oct 2015 07:28:00 GMT",
	}, ``))
	require.NoError(t, err)
	assert.Nil(t, rsp.HeadersDefault)

	rsp, err = ParseStartJobResponse(makeResponse(202, nil, ``))
	require.NoError(t, err)
	assert.Nil(t, rsp.HeadersDefault)
}

func TestStartJobStillBindsDefaultHeadersOn500(t *testing.T) {
	rsp, err := ParseStartJobResponse(makeResponse(500, map[string]string{
		"retry-after": "3",
	}, ``))
	require.NoError(t, err)

	require.NotNil(t, rsp.HeadersDefault)
	require.NotNil(t, rsp.HeadersDefault.RetryAfter)
	assert.Equal(t, 3, *rsp.HeadersDefault.RetryAfter)
}

func TestStartJobRangeDoesNotBind2XXHeadersOn202(t *testing.T) {
	rsp, err := ParseStartJobRangeResponse(makeResponse(202, map[string]string{
		"x-job-id": "7",
	}, ``))
	require.NoError(t, err)
	assert.Nil(t, rsp.Headers2XX)
}

func TestStartJobRangeBindsUndeclared201To2XX(t *testing.T) {
	rsp, err := ParseStartJobRangeResponse(makeResponse(201, map[string]string{
		"x-job-id": "7",
	}, ``))
	require.NoError(t, err)

	require.NotNil(t, rsp.Headers2XX)
	require.NotNil(t, rsp.Headers2XX.XJobId)
	assert.Equal(t, 7, *rsp.Headers2XX.XJobId)
}

func TestStartJobOwnedBinds202Headers(t *testing.T) {
	rsp, err := ParseStartJobOwnedResponse(makeResponse(202, map[string]string{
		"x-job-token": "tok",
		"x-job-id":    "7",
		"retry-after": "3",
	}, ``))
	require.NoError(t, err)

	require.NotNil(t, rsp.Headers202)
	require.NotNil(t, rsp.Headers202.XJobToken)
	assert.Equal(t, "tok", *rsp.Headers202.XJobToken)
	assert.Nil(t, rsp.Headers2XX)
	assert.Nil(t, rsp.HeadersDefault)
}

func TestStartJobOwnedBindsUndeclared201To2XX(t *testing.T) {
	rsp, err := ParseStartJobOwnedResponse(makeResponse(201, map[string]string{
		"x-job-id": "7",
	}, ``))
	require.NoError(t, err)

	require.NotNil(t, rsp.Headers2XX)
	require.NotNil(t, rsp.Headers2XX.XJobId)
	assert.Equal(t, 7, *rsp.Headers2XX.XJobId)
	assert.Nil(t, rsp.Headers202)
	assert.Nil(t, rsp.HeadersDefault)
}

func TestStartJobOwnedStillBindsDefaultHeadersOn500(t *testing.T) {
	rsp, err := ParseStartJobOwnedResponse(makeResponse(500, map[string]string{
		"retry-after": "3",
	}, ``))
	require.NoError(t, err)

	require.NotNil(t, rsp.HeadersDefault)
	require.NotNil(t, rsp.HeadersDefault.RetryAfter)
	assert.Equal(t, 3, *rsp.HeadersDefault.RetryAfter)
	assert.Nil(t, rsp.Headers202)
	assert.Nil(t, rsp.Headers2XX)
}

func TestStartJobBareRangeDoesNotBindDefaultHeadersOn201(t *testing.T) {
	rsp, err := ParseStartJobBareRangeResponse(makeResponse(201, map[string]string{
		"retry-after": "3",
	}, ``))
	require.NoError(t, err)
	assert.Nil(t, rsp.HeadersDefault)
}

func TestStartJobBareRangeDoesNotBindDefaultHeadersOn202(t *testing.T) {
	rsp, err := ParseStartJobBareRangeResponse(makeResponse(202, map[string]string{
		"retry-after": "Wed, 21 Oct 2015 07:28:00 GMT",
	}, ``))
	require.NoError(t, err)
	assert.Nil(t, rsp.HeadersDefault)
}

func TestStartJobBareRangeStillBindsDefaultHeadersOn500(t *testing.T) {
	rsp, err := ParseStartJobBareRangeResponse(makeResponse(500, map[string]string{
		"retry-after": "3",
	}, ``))
	require.NoError(t, err)

	require.NotNil(t, rsp.HeadersDefault)
	require.NotNil(t, rsp.HeadersDefault.RetryAfter)
	assert.Equal(t, 3, *rsp.HeadersDefault.RetryAfter)
}

func TestParsesArrayOfObjectsResponseHeader(t *testing.T) {
	// The generated package must compile with a named item type, and
	// Parse*Response must allocate the typed Headers200 field.
	rsp, err := ParseListItemsResponse(makeResponse(200, nil, ``))
	require.NoError(t, err)

	require.NotNil(t, rsp.Headers200)
	assert.Nil(t, rsp.Headers200.Test)

	field1 := "a"
	items := []ListItems200TestHeader_Item{{Field1: &field1}}
	rsp.Headers200.Test = &items
	require.Len(t, *rsp.Headers200.Test, 1)
	require.NotNil(t, (*rsp.Headers200.Test)[0].Field1)
	assert.Equal(t, "a", *(*rsp.Headers200.Test)[0].Field1)
}

func TestParsesArrayOfObjectsResponseHeaderOnSecondOperation(t *testing.T) {
	rsp, err := ParseListOtherItemsResponse(makeResponse(200, nil, ``))
	require.NoError(t, err)

	require.NotNil(t, rsp.Headers200)
	assert.Nil(t, rsp.Headers200.Test)

	field1 := "a"
	items := []ListOtherItems200TestHeader_Item{{Field1: &field1}}
	rsp.Headers200.Test = &items
	require.Len(t, *rsp.Headers200.Test, 1)
}

func TestParsesReferencedArrayOfObjectsResponseHeader(t *testing.T) {
	rsp, err := ParseListRefItemsResponse(makeResponse(200, nil, ``))
	require.NoError(t, err)

	require.NotNil(t, rsp.Headers200)
	assert.Nil(t, rsp.Headers200.Test)

	field2 := "b"
	items := []ListRefItems200TestHeader_Item{{Field2: &field2}}
	rsp.Headers200.Test = &items
	require.Len(t, *rsp.Headers200.Test, 1)
}
