package serversstrictbuffering

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var errDownloadFailed = errors.New("upstream download failed")

type downloadServer struct {
	binary BinaryEndpointResponseObject
	stream StreamEndpointResponseObject
}

func (s downloadServer) JsonEndpoint(context.Context, JsonEndpointRequestObject) (JsonEndpointResponseObject, error) {
	return nil, fmt.Errorf("not implemented")
}
func (s downloadServer) TextEndpoint(context.Context, TextEndpointRequestObject) (TextEndpointResponseObject, error) {
	return nil, fmt.Errorf("not implemented")
}
func (s downloadServer) FormdataEndpoint(context.Context, FormdataEndpointRequestObject) (FormdataEndpointResponseObject, error) {
	return nil, fmt.Errorf("not implemented")
}
func (s downloadServer) MultipartEndpoint(context.Context, MultipartEndpointRequestObject) (MultipartEndpointResponseObject, error) {
	return nil, fmt.Errorf("not implemented")
}
func (s downloadServer) BinaryEndpoint(context.Context, BinaryEndpointRequestObject) (BinaryEndpointResponseObject, error) {
	return s.binary, nil
}
func (s downloadServer) StreamEndpoint(context.Context, StreamEndpointRequestObject) (StreamEndpointResponseObject, error) {
	return s.stream, nil
}

type failReader struct{ err error }

func (r failReader) Read([]byte) (int, error) { return 0, r.err }

type emptyThenFailReader struct {
	reads int
	err   error
}

func (r *emptyThenFailReader) Read([]byte) (int, error) {
	if r.reads == 0 {
		r.reads++
		return 0, nil
	}
	return 0, r.err
}

type noProgressReader struct{}

func (noProgressReader) Read([]byte) (int, error) { return 0, nil }

type eofReader struct {
	data []byte
	done bool
}

func (r *eofReader) Read(p []byte) (int, error) {
	if r.done {
		return 0, io.EOF
	}
	r.done = true
	return copy(p, r.data), io.EOF
}

type dataThenErrReader struct {
	data []byte
	err  error
	sent bool
}

func (r *dataThenErrReader) Read(p []byte) (int, error) {
	if r.sent {
		return 0, r.err
	}
	r.sent = true
	return copy(p, r.data), nil
}

type midCopyErrReader struct {
	chunks [][]byte
	err    error
	i      int
}

func (r *midCopyErrReader) Read(p []byte) (int, error) {
	if r.i >= len(r.chunks) {
		return 0, r.err
	}
	n := copy(p, r.chunks[r.i])
	r.i++
	return n, nil
}

type countingCloser struct {
	io.Reader
	closes atomic.Int32
}

func (c *countingCloser) Close() error {
	c.closes.Add(1)
	return nil
}

type protocolCase struct {
	name  string
	http2 bool
	start func(http.Handler) (*httptest.Server, *http.Client)
}

func protocols() []protocolCase {
	return []protocolCase{
		{
			name: "http1",
			start: func(h http.Handler) (*httptest.Server, *http.Client) {
				srv := httptest.NewServer(h)
				srv.Config.ErrorLog = log.New(io.Discard, "", 0)
				return srv, srv.Client()
			},
		},
		{
			name:  "http2",
			http2: true,
			start: func(h http.Handler) (*httptest.Server, *http.Client) {
				srv := httptest.NewUnstartedServer(h)
				srv.EnableHTTP2 = true
				srv.Config.ErrorLog = log.New(io.Discard, "", 0)
				srv.StartTLS()
				return srv, srv.Client()
			},
		},
	}
}

func startDownloadServer(t *testing.T, server downloadServer, proto protocolCase) (*httptest.Server, *http.Client) {
	t.Helper()
	mux := http.NewServeMux()
	HandlerFromMux(NewStrictHandler(server, nil), mux)
	srv, client := proto.start(mux)
	t.Cleanup(srv.Close)
	return srv, client
}

func postBinary(t *testing.T, client *http.Client, url string) (*http.Response, []byte, error) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, url+"/binary", strings.NewReader("ignored"))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, readErr := io.ReadAll(resp.Body)
	return resp, body, readErr
}

func binaryResponse(body io.Reader, length int64) BinaryEndpoint200ApplicationoctetStreamResponse {
	disp := `attachment; filename="file.bin"`
	return BinaryEndpoint200ApplicationoctetStreamResponse{
		Body: body,
		Headers: BinaryEndpoint200ResponseHeaders{
			ContentDisposition: &disp,
		},
		ContentLength: length,
	}
}

func TestIssue1647_Success(t *testing.T) {
	payload := []byte("binary data")
	for _, proto := range protocols() {
		t.Run(proto.name, func(t *testing.T) {
			srv, client := startDownloadServer(t, downloadServer{
				binary: binaryResponse(strings.NewReader(string(payload)), int64(len(payload))),
			}, proto)
			resp, body, err := postBinary(t, client, srv.URL)
			require.NoError(t, err)
			assert.Equal(t, http.StatusOK, resp.StatusCode)
			assert.Equal(t, "application/octet-stream", resp.Header.Get("Content-Type"))
			assert.Equal(t, "11", resp.Header.Get("Content-Length"))
			assert.Equal(t, `attachment; filename="file.bin"`, resp.Header.Get("Content-Disposition"))
			assert.Equal(t, payload, body)
			if proto.http2 {
				assert.Equal(t, 2, resp.ProtoMajor)
			}
		})
	}
}

func TestIssue1647_FirstReadError(t *testing.T) {
	for _, proto := range protocols() {
		t.Run(proto.name, func(t *testing.T) {
			srv, client := startDownloadServer(t, downloadServer{
				binary: binaryResponse(failReader{err: errDownloadFailed}, 11),
			}, proto)
			resp, body, err := postBinary(t, client, srv.URL)
			require.NoError(t, err)
			assert.Equal(t, http.StatusInternalServerError, resp.StatusCode)
			assert.Empty(t, resp.Header.Get("Content-Disposition"))
			assert.NotEqual(t, "application/octet-stream", resp.Header.Get("Content-Type"))
			assert.NotEqual(t, "11", resp.Header.Get("Content-Length"))
			assert.NotContains(t, string(body), "binary data")
			assert.Contains(t, string(body), errDownloadFailed.Error())
		})
	}
}

func TestIssue1647_EmptyReadThenError(t *testing.T) {
	for _, proto := range protocols() {
		t.Run(proto.name, func(t *testing.T) {
			srv, client := startDownloadServer(t, downloadServer{
				binary: binaryResponse(&emptyThenFailReader{err: errDownloadFailed}, 11),
			}, proto)
			resp, body, err := postBinary(t, client, srv.URL)
			require.NoError(t, err)
			assert.Equal(t, http.StatusInternalServerError, resp.StatusCode)
			assert.Empty(t, resp.Header.Get("Content-Disposition"))
			assert.NotEqual(t, "application/octet-stream", resp.Header.Get("Content-Type"))
			assert.Contains(t, string(body), errDownloadFailed.Error())
		})
	}
}

func TestIssue1647_NoProgress(t *testing.T) {
	for _, proto := range protocols() {
		t.Run(proto.name, func(t *testing.T) {
			srv, client := startDownloadServer(t, downloadServer{
				binary: binaryResponse(noProgressReader{}, 11),
			}, proto)
			resp, body, err := postBinary(t, client, srv.URL)
			require.NoError(t, err)
			assert.Equal(t, http.StatusInternalServerError, resp.StatusCode)
			assert.Empty(t, resp.Header.Get("Content-Disposition"))
			assert.Contains(t, string(body), io.ErrNoProgress.Error())
		})
	}
}

func TestIssue1647_ReadEOFWithBytes(t *testing.T) {
	payload := []byte("hello")
	for _, proto := range protocols() {
		t.Run(proto.name, func(t *testing.T) {
			srv, client := startDownloadServer(t, downloadServer{
				binary: binaryResponse(&eofReader{data: payload}, int64(len(payload))),
			}, proto)
			resp, body, err := postBinary(t, client, srv.URL)
			require.NoError(t, err)
			assert.Equal(t, http.StatusOK, resp.StatusCode)
			assert.Equal(t, payload, body)
		})
	}
}

func TestIssue1647_FirstReadPartialError(t *testing.T) {
	payload := []byte("partial")
	for _, proto := range protocols() {
		t.Run(proto.name, func(t *testing.T) {
			srv, client := startDownloadServer(t, downloadServer{
				binary: binaryResponse(&eofThenErrReader{data: payload, err: errDownloadFailed}, 0),
			}, proto)
			req, err := http.NewRequest(http.MethodPost, srv.URL+"/binary", strings.NewReader("ignored"))
			require.NoError(t, err)
			req.Header.Set("Content-Type", "application/octet-stream")
			resp, err := client.Do(req)
			if err != nil {
				// The handler aborts the committed stream, so the client may
				// observe a transport error before reading the status line.
				return
			}
			defer func() { _ = resp.Body.Close() }()
			body, readErr := io.ReadAll(resp.Body)
			assert.Equal(t, http.StatusOK, resp.StatusCode)
			assert.NotContains(t, string(body), errDownloadFailed.Error())
			if len(body) > 0 {
				assert.Equal(t, payload, body)
			}
			assert.Error(t, readErr)
		})
	}
}

// eofThenErrReader returns n bytes and a non-EOF error from the first Read.
type eofThenErrReader struct {
	data []byte
	err  error
	done bool
}

func (r *eofThenErrReader) Read(p []byte) (int, error) {
	if r.done {
		return 0, r.err
	}
	r.done = true
	return copy(p, r.data), r.err
}

func TestIssue1647_MidCopyError(t *testing.T) {
	for _, contentLength := range []int64{0, 12} {
		for _, proto := range protocols() {
			t.Run(fmt.Sprintf("%s/len=%d", proto.name, contentLength), func(t *testing.T) {
				reader := &midCopyErrReader{
					chunks: [][]byte{[]byte("hello "), []byte("world")},
					err:    errDownloadFailed,
				}
				srv, client := startDownloadServer(t, downloadServer{
					binary: binaryResponse(reader, contentLength),
				}, proto)
				req, err := http.NewRequest(http.MethodPost, srv.URL+"/binary", strings.NewReader("ignored"))
				require.NoError(t, err)
				req.Header.Set("Content-Type", "application/octet-stream")
				resp, err := client.Do(req)
				if err != nil {
					return
				}
				defer func() { _ = resp.Body.Close() }()
				body, readErr := io.ReadAll(resp.Body)
				assert.Equal(t, http.StatusOK, resp.StatusCode)
				assert.NotContains(t, string(body), errDownloadFailed.Error())
				assert.Error(t, readErr)
			})
		}
	}
}

func TestIssue1647_ReadCloserClosedOnce(t *testing.T) {
	cases := []struct {
		name string
		body io.Reader
	}{
		{name: "success", body: strings.NewReader("ok")},
		{name: "first-read-error", body: failReader{err: errDownloadFailed}},
		{name: "mid-copy-error", body: &midCopyErrReader{chunks: [][]byte{[]byte("hello ")}, err: errDownloadFailed}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			closer := &countingCloser{Reader: tc.body}
			srv, client := startDownloadServer(t, downloadServer{
				binary: binaryResponse(closer, 0),
			}, protocols()[0])
			_, _, _ = postBinary(t, client, srv.URL)
			require.Eventually(t, func() bool { return closer.closes.Load() == 1 }, time.Second, 10*time.Millisecond)
			assert.Equal(t, int32(1), closer.closes.Load())
		})
	}
}

type flushProbeReader struct {
	first   []byte
	started chan struct{}
	release chan struct{}
	step    int
}

func (r *flushProbeReader) Read(p []byte) (int, error) {
	switch r.step {
	case 0:
		r.step++
		n := copy(p, r.first)
		close(r.started)
		return n, nil
	case 1:
		r.step++
		<-r.release
		return 0, io.EOF
	default:
		return 0, io.EOF
	}
}

func TestIssue1647_StreamingFlush(t *testing.T) {
	for _, proto := range protocols() {
		t.Run(proto.name, func(t *testing.T) {
			reader := &flushProbeReader{
				first:   []byte("data: one\n\n"),
				started: make(chan struct{}),
				release: make(chan struct{}),
			}
			srv, client := startDownloadServer(t, downloadServer{
				stream: StreamEndpoint200TexteventStreamResponse{Body: reader},
			}, proto)

			done := make(chan struct{})
			var firstChunk []byte
			var readErr error
			go func() {
				defer close(done)
				resp, err := client.Get(srv.URL + "/stream")
				if err != nil {
					readErr = err
					return
				}
				defer func() { _ = resp.Body.Close() }()
				buf := make([]byte, 64)
				n, err := resp.Body.Read(buf)
				firstChunk = append([]byte(nil), buf[:n]...)
				readErr = err
			}()

			select {
			case <-reader.started:
			case <-time.After(2 * time.Second):
				t.Fatal("stream reader was not started")
			}
			select {
			case <-done:
			case <-time.After(2 * time.Second):
				close(reader.release)
				t.Fatal("client did not receive the first flushed chunk")
			}
			close(reader.release)
			<-done
			require.NoError(t, readErr)
			assert.Equal(t, "data: one\n\n", string(firstChunk))
		})
	}
}

func TestIssue1647_StreamingErrorAfterFirstChunk(t *testing.T) {
	for _, proto := range protocols() {
		t.Run(proto.name, func(t *testing.T) {
			reader := &dataThenErrReader{data: []byte("data: one\n\n"), err: errDownloadFailed}
			srv, client := startDownloadServer(t, downloadServer{
				stream: StreamEndpoint200TexteventStreamResponse{Body: reader},
			}, proto)
			resp, err := client.Get(srv.URL + "/stream")
			if err != nil {
				return
			}
			defer func() { _ = resp.Body.Close() }()
			body, readErr := io.ReadAll(resp.Body)
			assert.NotContains(t, string(body), errDownloadFailed.Error())
			assert.Error(t, readErr)
		})
	}
}

type visitProbeResponse struct {
	status int
	flush  bool
}

func (r visitProbeResponse) VisitBinaryEndpointResponse(w http.ResponseWriter) error {
	if r.flush {
		flusher, ok := w.(http.Flusher)
		if !ok {
			return fmt.Errorf("response writer does not support flush")
		}
		flusher.Flush()
		return errDownloadFailed
	}
	w.WriteHeader(r.status)
	return errDownloadFailed
}

func TestIssue1647_InformationalStatusDoesNotCommit(t *testing.T) {
	srv, client := startDownloadServer(t, downloadServer{binary: visitProbeResponse{status: http.StatusEarlyHints}}, protocols()[0])
	resp, body, err := postBinary(t, client, srv.URL)
	require.NoError(t, err)
	assert.Equal(t, http.StatusInternalServerError, resp.StatusCode)
	assert.Contains(t, string(body), errDownloadFailed.Error())
}

func TestIssue1647_FlushCommitsResponse(t *testing.T) {
	srv, client := startDownloadServer(t, downloadServer{binary: visitProbeResponse{flush: true}}, protocols()[0])
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/binary", strings.NewReader("ignored"))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err := client.Do(req)
	if err != nil {
		return
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	assert.NotContains(t, string(body), errDownloadFailed.Error())
}
