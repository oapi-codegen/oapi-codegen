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

// From issue-994: an array header may arrive on several header lines, which
// carry one list. Only the first line used to be bound.
func TestArrayResponseHeaderBindsEveryLine(t *testing.T) {
	rsp := makeResponse(200, map[string]string{"x-total": "3"}, `{}`)
	rsp.Header.Add("x-link", "a")
	rsp.Header.Add("x-link", "b,c")
	rsp.Header.Add("x-scores", "1")
	rsp.Header.Add("x-scores", "2")

	parsed, err := ParseListLinksResponse(rsp)
	require.NoError(t, err)

	require.NotNil(t, parsed.Headers200)
	require.NotNil(t, parsed.Headers200.XLink)
	assert.Equal(t, []string{"a", "b", "c"}, *parsed.Headers200.XLink)
	require.NotNil(t, parsed.Headers200.XScores)
	assert.Equal(t, []int{1, 2}, *parsed.Headers200.XScores)
	require.NotNil(t, parsed.Headers200.XTotal)
	assert.Equal(t, 3, *parsed.Headers200.XTotal)
}

// The whitespace a server or a proxy puts after the commas of a list is not
// part of its members (runtime v1.11.1).
func TestArrayResponseHeaderWithSpacesAfterCommas(t *testing.T) {
	rsp := makeResponse(200, nil, `{}`)
	rsp.Header.Add("x-scores", "1")
	rsp.Header.Add("x-scores", "2, 3")
	rsp.Header.Add("x-link", "a, b")

	parsed, err := ParseListLinksResponse(rsp)
	require.NoError(t, err)

	require.NotNil(t, parsed.Headers200)
	require.NotNil(t, parsed.Headers200.XScores)
	assert.Equal(t, []int{1, 2, 3}, *parsed.Headers200.XScores)
	require.NotNil(t, parsed.Headers200.XLink)
	assert.Equal(t, []string{"a", "b"}, *parsed.Headers200.XLink)
}

func TestArrayResponseHeaderOnOneLine(t *testing.T) {
	parsed, err := ParseListLinksResponse(makeResponse(200, map[string]string{"x-link": "a,b,c"}, `{}`))
	require.NoError(t, err)

	require.NotNil(t, parsed.Headers200)
	require.NotNil(t, parsed.Headers200.XLink)
	assert.Equal(t, []string{"a", "b", "c"}, *parsed.Headers200.XLink)
}
