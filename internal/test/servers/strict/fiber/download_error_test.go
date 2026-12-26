package api

import (
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/adaptor"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var errDownloadFailed = errors.New("upstream download failed")

type downloadFailServer struct {
	StrictServer
	body io.Reader
}

func (s downloadFailServer) UnknownExample(context.Context, UnknownExampleRequestObject) (UnknownExampleResponseObject, error) {
	return UnknownExample200Videomp4Response{Body: s.body}, nil
}

type failReader struct{ err error }

func (r failReader) Read([]byte) (int, error) { return 0, r.err }

type chunkThenErrReader struct {
	chunk []byte
	err   error
	sent  bool
}

func (r *chunkThenErrReader) Read(p []byte) (int, error) {
	if r.sent {
		return 0, r.err
	}
	r.sent = true
	return copy(p, r.chunk), nil
}

func TestDownloadErrorResponses(t *testing.T) {
	t.Run("pre-commit", func(t *testing.T) {
		app := fiber.New()
		RegisterHandlers(app, NewStrictHandler(downloadFailServer{body: failReader{err: errDownloadFailed}}, nil))
		srv := httptest.NewServer(adaptor.FiberApp(app))
		srv.Config.ErrorLog = log.New(io.Discard, "", 0)
		defer srv.Close()

		req, err := http.NewRequest(http.MethodPost, srv.URL+"/unknown", strings.NewReader("x"))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "image/png")
		resp, err := srv.Client().Do(req)
		require.NoError(t, err)
		defer func() { _ = resp.Body.Close() }()
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		assert.Equal(t, http.StatusInternalServerError, resp.StatusCode)
		assert.Contains(t, string(body), errDownloadFailed.Error())
	})

	t.Run("post-commit-buffered", func(t *testing.T) {
		app := fiber.New()
		RegisterHandlers(app, NewStrictHandler(downloadFailServer{body: &chunkThenErrReader{chunk: []byte("partial-bytes"), err: errDownloadFailed}}, nil))
		srv := httptest.NewServer(adaptor.FiberApp(app))
		srv.Config.ErrorLog = log.New(io.Discard, "", 0)
		defer srv.Close()

		req, err := http.NewRequest(http.MethodPost, srv.URL+"/unknown", strings.NewReader("x"))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "image/png")
		resp, err := srv.Client().Do(req)
		require.NoError(t, err)
		defer func() { _ = resp.Body.Close() }()
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		assert.Equal(t, http.StatusInternalServerError, resp.StatusCode)
		assert.Contains(t, string(body), errDownloadFailed.Error())
		assert.NotContains(t, string(body), "partial-bytes")
	})
}
