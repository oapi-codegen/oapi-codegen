package unexpectedresponse

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func response(status int, contentType, body string) *http.Response {
	header := http.Header{}
	if contentType != "" {
		header.Set("Content-Type", contentType)
	}
	return &http.Response{
		StatusCode: status,
		Header:     header,
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

const (
	thing    = `{"name":"a thing"}`
	things   = `[{"name":"a thing"}]`
	apiError = `{"message":"it failed"}`
	htmlPage = `<html><body>502 Bad Gateway</body></html>`
)

// A response which the spec declares parses as it does without
// client-response-error-on-unexpected-response.
func TestDeclaredResponsesParse(t *testing.T) {
	t.Run("JSON for a status code", func(t *testing.T) {
		rsp, err := ParseListThingsResponse(response(200, "application/json", things))
		require.NoError(t, err)
		require.NotNil(t, rsp.JSON200)
		assert.Equal(t, []Thing{{Name: "a thing"}}, *rsp.JSON200)
	})

	// The setting does not change how a response is matched: a JSON response
	// is found by "json" in the Content-Type, as it is without the setting,
	// and so is one in another JSON media type than the spec declares.
	t.Run("JSON in another JSON media type", func(t *testing.T) {
		for _, contentType := range []string{"application/json; charset=utf-8", "application/vnd.things+json"} {
			rsp, err := ParseListThingsResponse(response(200, contentType, things))
			require.NoError(t, err, contentType)
			require.NotNil(t, rsp.JSON200, contentType)
			assert.Equal(t, []Thing{{Name: "a thing"}}, *rsp.JSON200, contentType)
		}
	})

	t.Run("JSON for the default response", func(t *testing.T) {
		rsp, err := ParseListThingsResponse(response(500, "application/json", apiError))
		require.NoError(t, err)
		require.NotNil(t, rsp.JSONDefault)
		assert.Equal(t, "it failed", rsp.JSONDefault.Message)
	})

	t.Run("a response without content", func(t *testing.T) {
		rsp, err := ParseDeleteThingResponse(response(204, "", ""))
		require.NoError(t, err)
		assert.Equal(t, 204, rsp.StatusCode())
	})

	t.Run("a media type which is not unmarshaled", func(t *testing.T) {
		rsp, err := ParseGetThingFileResponse(response(200, "application/octet-stream", "\x00\x01"))
		require.NoError(t, err)
		assert.Equal(t, []byte("\x00\x01"), rsp.Body)
	})

	t.Run("the other response of that operation", func(t *testing.T) {
		rsp, err := ParseGetThingFileResponse(response(404, "application/json", apiError))
		require.NoError(t, err)
		require.NotNil(t, rsp.JSON404)
		assert.Equal(t, "it failed", rsp.JSON404.Message)
	})

	t.Run("JSON of a response which is also declared as text", func(t *testing.T) {
		rsp, err := ParseGetThingLabelResponse(response(200, "application/json", thing))
		require.NoError(t, err)
		require.NotNil(t, rsp.JSON200)
		assert.Equal(t, "a thing", rsp.JSON200.Name)
	})

	t.Run("text of a response which is also declared as JSON", func(t *testing.T) {
		rsp, err := ParseGetThingLabelResponse(response(200, "text/plain", "a thing"))
		require.NoError(t, err)
		assert.Nil(t, rsp.JSON200)
		assert.Equal(t, []byte("a thing"), rsp.Body)
	})

	t.Run("a status code in a declared range", func(t *testing.T) {
		rsp, err := ParseGetThingLabelResponse(response(503, "application/json", apiError))
		require.NoError(t, err)
		require.NotNil(t, rsp.JSON5XX)
		assert.Equal(t, "it failed", rsp.JSON5XX.Message)
	})

	t.Run("JSON without a schema", func(t *testing.T) {
		rsp, err := ParseGetThingRawResponse(response(200, "application/json", thing))
		require.NoError(t, err)
		assert.Equal(t, []byte(thing), rsp.Body)
	})

	t.Run("anything, when the default response has no content", func(t *testing.T) {
		rsp, err := ParsePingResponse(response(200, "application/json", thing))
		require.NoError(t, err)
		require.NotNil(t, rsp.JSON200)

		rsp, err = ParsePingResponse(response(502, "text/html", htmlPage))
		require.NoError(t, err)
		assert.Equal(t, 502, rsp.StatusCode())
	})
}

// A response which the spec does not declare is ErrOapiCodegenClientUnexpectedResponse,
// and the response is returned with it, so that the caller can see what the
// server sent.
func TestUndeclaredResponsesAreErrors(t *testing.T) {
	t.Run("another media type for a declared status code", func(t *testing.T) {
		rsp, err := ParseListThingsResponse(response(200, "text/html", htmlPage))
		require.ErrorIs(t, err, ErrOapiCodegenClientUnexpectedResponse)
		require.NotNil(t, rsp)
		assert.Nil(t, rsp.JSON200)
		assert.Equal(t, []byte(htmlPage), rsp.Body)
		assert.Equal(t, 200, rsp.StatusCode())
	})

	t.Run("another media type for the default response", func(t *testing.T) {
		rsp, err := ParseListThingsResponse(response(502, "text/html", htmlPage))
		require.ErrorIs(t, err, ErrOapiCodegenClientUnexpectedResponse)
		require.NotNil(t, rsp)
		assert.Nil(t, rsp.JSONDefault)
		assert.Equal(t, []byte(htmlPage), rsp.Body)
	})

	t.Run("an undeclared status code, with nothing to unmarshal for the operation", func(t *testing.T) {
		rsp, err := ParseDeleteThingResponse(response(500, "application/json", apiError))
		require.ErrorIs(t, err, ErrOapiCodegenClientUnexpectedResponse)
		require.NotNil(t, rsp)
		assert.Equal(t, 500, rsp.StatusCode())
	})

	t.Run("an undeclared status code, beside a media type which is not unmarshaled", func(t *testing.T) {
		_, err := ParseGetThingFileResponse(response(500, "application/octet-stream", ""))
		require.ErrorIs(t, err, ErrOapiCodegenClientUnexpectedResponse)
	})

	t.Run("another media type for a declared status code, beside one which is not unmarshaled", func(t *testing.T) {
		rsp, err := ParseGetThingFileResponse(response(404, "text/html", htmlPage))
		require.ErrorIs(t, err, ErrOapiCodegenClientUnexpectedResponse)
		assert.Nil(t, rsp.JSON404)
	})

	t.Run("a status code outside the declared range", func(t *testing.T) {
		_, err := ParseGetThingLabelResponse(response(404, "application/json", apiError))
		require.ErrorIs(t, err, ErrOapiCodegenClientUnexpectedResponse)
	})

	t.Run("another media type for a status code in the declared range", func(t *testing.T) {
		rsp, err := ParseGetThingLabelResponse(response(502, "text/html", htmlPage))
		require.ErrorIs(t, err, ErrOapiCodegenClientUnexpectedResponse)
		assert.Nil(t, rsp.JSON5XX)
	})

	t.Run("an undeclared status code, beside JSON without a schema", func(t *testing.T) {
		_, err := ParseGetThingRawResponse(response(404, "application/json", apiError))
		require.ErrorIs(t, err, ErrOapiCodegenClientUnexpectedResponse)
	})
}

// The client returns the same error, with the response.
func TestClientReturnsTheError(t *testing.T) {
	client, err := NewClientWithResponses("http://example.invalid", WithHTTPClient(doerFunc(func(*http.Request) (*http.Response, error) {
		return response(502, "text/html", htmlPage), nil
	})))
	require.NoError(t, err)

	rsp, err := client.ListThingsWithResponse(t.Context())
	require.ErrorIs(t, err, ErrOapiCodegenClientUnexpectedResponse)
	require.NotNil(t, rsp)
	assert.Equal(t, 502, rsp.StatusCode())
}

type doerFunc func(*http.Request) (*http.Response, error)

func (f doerFunc) Do(req *http.Request) (*http.Response, error) { return f(req) }
