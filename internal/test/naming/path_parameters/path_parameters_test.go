package namingpathparameters

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type server struct {
	since time.Time
	trace string
}

func (s *server) PostAll(_ context.Context, r PostAllRequestObject) (PostAllResponseObject, error) {
	s.since, s.trace = *r.Params.Since, *r.Params.XTrace
	return PostAll200JSONResponse{
		r.PBody, r.PParams, r.ContentType, r.Url, r.Server, r.Request, r.Response,
		r.Context, r.Time, r.String, r.Error, r.Id, r.Body.Text,
	}, nil
}

func (s *server) GetBody(_ context.Context, r GetBodyRequestObject) (GetBodyResponseObject, error) {
	return GetBody200TextResponse(r.Body), nil
}

// Every path parameter has to arrive in its own field, whatever its name is.
func TestPathParameters(t *testing.T) {
	impl := &server{}
	srv := httptest.NewServer(Handler(NewStrictHandler(impl, nil)))
	defer srv.Close()
	client, err := NewClientWithResponses(srv.URL)
	require.NoError(t, err)

	since, trace := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC), "abc"
	all, err := client.PostAllWithResponse(t.Context(),
		"body", "params", "contentType", "url", "server", "request", "response",
		"context", "time", "string", "error", "id",
		&PostAllParams{Since: &since, XTrace: &trace}, PostAllJSONRequestBody{Text: "note"})
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, all.StatusCode(), string(all.Body))
	assert.Equal(t, []string{
		"body", "params", "contentType", "url", "server", "request", "response",
		"context", "time", "string", "error", "id", "note",
	}, *all.JSON200)
	assert.True(t, since.Equal(impl.since))
	assert.Equal(t, trace, impl.trace)

	body, err := client.GetBodyWithResponse(t.Context(), "a/b")
	require.NoError(t, err)
	assert.Equal(t, "a/b", string(body.Body))
}
