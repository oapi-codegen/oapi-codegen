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

	"github.com/gorilla/mux"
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

func (s downloadFailServer) MultipartRelatedExample(context.Context, MultipartRelatedExampleRequestObject) (MultipartRelatedExampleResponseObject, error) {
	return nil, errDownloadFailed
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
		r := mux.NewRouter()
		handler := HandlerFromMux(NewStrictHandler(downloadFailServer{body: failReader{err: errDownloadFailed}}, nil), r)
		srv := httptest.NewServer(handler)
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
		assert.NotEqual(t, "video/mp4", resp.Header.Get("Content-Type"))
		assert.Contains(t, string(body), errDownloadFailed.Error())
	})

	t.Run("post-commit", func(t *testing.T) {
		r := mux.NewRouter()
		handler := HandlerFromMux(NewStrictHandler(downloadFailServer{body: &chunkThenErrReader{chunk: []byte("partial-bytes"), err: errDownloadFailed}}, nil), r)
		srv := httptest.NewServer(handler)
		srv.Config.ErrorLog = log.New(io.Discard, "", 0)
		defer srv.Close()

		req, err := http.NewRequest(http.MethodPost, srv.URL+"/unknown", strings.NewReader("x"))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "image/png")
		resp, err := srv.Client().Do(req)
		if err != nil {
			return
		}
		defer func() { _ = resp.Body.Close() }()
		body, readErr := io.ReadAll(resp.Body)
		assert.NotContains(t, string(body), errDownloadFailed.Error())
		assert.Error(t, readErr)
	})
}
