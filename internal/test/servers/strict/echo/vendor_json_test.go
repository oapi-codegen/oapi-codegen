package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/oapi-codegen/testutil"
)

// jsonBinder is the binder docs/echo-server.md shows: it decodes request
// bodies with a +json suffix, which Echo's own binder refuses.
type jsonBinder struct{ echo.DefaultBinder }

func (b *jsonBinder) Bind(i any, c echo.Context) error {
	mediaType, _, _ := strings.Cut(c.Request().Header.Get(echo.HeaderContentType), ";")
	if !strings.HasSuffix(strings.TrimSpace(mediaType), "+json") {
		// Bind the body alone. DefaultBinder.Bind would bind path and query
		// parameters into it as well.
		return b.BindBody(c, i)
	}
	err := c.Echo().JSONSerializer.Deserialize(c, i)
	var httpError *echo.HTTPError
	if err != nil && !errors.As(err, &httpError) {
		return echo.NewHTTPError(http.StatusBadRequest, err.Error()).SetInternal(err)
	}
	return err
}

func postBody(t *testing.T, handler http.Handler, path, contentType, body string) *httptest.ResponseRecorder {
	return testutil.NewRequest().Post(path).WithContentType(contentType).WithBody([]byte(body)).GoWithHTTPHandler(t, handler).Recorder
}

func errorMessage(t *testing.T, rr *httptest.ResponseRecorder) string {
	t.Helper()
	var response struct {
		Message string `json:"message"`
	}
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &response), rr.Body.String())
	return response.Message
}

// From issue-2744: application/vnd.example+json is JSON, and the handler takes a
// typed body for it, but Echo's binder decodes application/json alone. The
// strict server leaves the body to the binder, and says why it was refused.
func TestEchoServer_VendorJSONBody(t *testing.T) {
	const body = `{"name":"body-value"}`

	t.Run("Echo's binder refuses the declared media type", func(t *testing.T) {
		for _, contentType := range []string{"application/vnd.example+json", "application/vnd.example+json; charset=utf-8"} {
			rr := postBody(t, newStrictServer(), "/vendor-json/path-value", contentType, body)
			require.Equal(t, http.StatusUnsupportedMediaType, rr.Code, rr.Body.String())
			assert.Equal(t,
				`Echo's binder does not decode the request's Content-Type "`+contentType+`"; the server needs an echo.Binder that decodes it to accept the application/vnd.example+json body this operation declares`,
				errorMessage(t, rr))
		}
	})

	t.Run("application/json is decoded as before", func(t *testing.T) {
		rr := postBody(t, newStrictServer(), "/vendor-json/path-value", "application/json", body)
		require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
		assert.JSONEq(t, body, rr.Body.String())
	})

	t.Run("an operation which declares application/json keeps Echo's error", func(t *testing.T) {
		rr := postBody(t, newStrictServer(), "/json", "text/plain", `{"value":"123"}`)
		require.Equal(t, http.StatusUnsupportedMediaType, rr.Code, rr.Body.String())
		assert.Equal(t, "Unsupported Media Type", errorMessage(t, rr))
	})

	t.Run("a binder which decodes it", func(t *testing.T) {
		e := echo.New()
		e.Binder = &jsonBinder{}
		RegisterHandlers(e, NewStrictHandler(StrictServer{}, nil))

		for _, contentType := range []string{"application/vnd.example+json", "application/vnd.example+json; charset=utf-8", "application/json"} {
			rr := postBody(t, e, "/vendor-json/path-value", contentType, body)
			require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
			assert.JSONEq(t, body, rr.Body.String(), contentType)

			// The path parameter has the name of a body property, and is not
			// bound into it (issue #1757).
			rr = postBody(t, e, "/vendor-json/path-value", contentType, `{}`)
			require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
			assert.JSONEq(t, `{}`, rr.Body.String(), contentType)
		}

		rr := postBody(t, e, "/vendor-json/path-value", "application/vnd.example+json", `{"name":`)
		assert.Equal(t, http.StatusBadRequest, rr.Code, rr.Body.String())

		// What the binder refuses is still refused, in its own words.
		rr = postBody(t, e, "/vendor-json/path-value", "text/plain", body)
		require.Equal(t, http.StatusUnsupportedMediaType, rr.Code, rr.Body.String())
		assert.Equal(t, "Unsupported Media Type", errorMessage(t, rr))
	})
}
