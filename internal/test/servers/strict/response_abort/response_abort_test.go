package responseabort

import (
	"bufio"
	"context"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	echov4 "github.com/labstack/echo/v4"
	echov5 "github.com/labstack/echo/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	echoapi "github.com/oapi-codegen/oapi-codegen/v2/internal/test/servers/strict/response_abort/echo"
	echo5api "github.com/oapi-codegen/oapi-codegen/v2/internal/test/servers/strict/response_abort/echo5"
	ginapi "github.com/oapi-codegen/oapi-codegen/v2/internal/test/servers/strict/response_abort/gin"
	stdapi "github.com/oapi-codegen/oapi-codegen/v2/internal/test/servers/strict/response_abort/stdhttp"
)

// These tests are regression tests for https://github.com/oapi-codegen/oapi-codegen/issues/1647.
//
// The issue: a strict response body in a media type the strict server doesn't
// encode is an io.Reader, which the generated code copies to the client after
// it has sent the headers. When the copy failed part-way, the error went to
// the response error handler, which called WriteHeader a second time and
// appended its error message to the body that had already started.
//
// The fix: an error after the headers were sent goes to
// ResponseAbortedHandlerFunc instead, which by default aborts the response.
// Such a body can also be a function that writes it, in a ...WriterResponse,
// and the response with a reader is sent as one of those.

var (
	errBoom  = errors.New("boom")
	errWrite = errors.New("write failed")
)

// scenario is what the handlers of a test server respond with. Each framework
// has a server of its own, because each has its own generated types, and all
// of them answer from a scenario.
type scenario struct {
	// handlerErr, if set, is returned by /download's handler in place of a response.
	handlerErr error
	// reader, if set, returns the reader that is the body of /download, /report
	// and /events.
	reader func() io.Reader
	// body writes the body of /download, /report and /events when there is no reader.
	body func(w http.ResponseWriter) error
	// contentLength is the Content-Length /download declares, if not zero.
	contentLength int64
	// archiveStatus, if not zero, makes /archive answer with its default
	// response and this status, instead of with its 200 and a header.
	archiveStatus int
	// parts writes the body of /parts.
	parts func(w *multipart.Writer) error
	// document is the body of /document.
	document map[string]any
}

type stdServer struct{ *scenario }

func (s stdServer) Archive(context.Context, stdapi.ArchiveRequestObject) (stdapi.ArchiveResponseObject, error) {
	headers := stdapi.Archive200ResponseHeaders{XChecksum: "abc"}
	switch {
	case s.archiveStatus != 0 && s.reader != nil:
		return stdapi.ArchivedefaultApplicationzipResponse{Body: s.reader(), StatusCode: s.archiveStatus}, nil
	case s.archiveStatus != 0:
		return stdapi.ArchivedefaultApplicationzipWriterResponse{Body: s.body, StatusCode: s.archiveStatus}, nil
	case s.reader != nil:
		return stdapi.Archive200ApplicationzipResponse{Body: s.reader(), Headers: headers}, nil
	default:
		return stdapi.Archive200ApplicationzipWriterResponse{Body: s.body, Headers: headers}, nil
	}
}

func (s stdServer) Document(context.Context, stdapi.DocumentRequestObject) (stdapi.DocumentResponseObject, error) {
	return stdapi.Document200JSONResponse(s.document), nil
}

func (s stdServer) Download(context.Context, stdapi.DownloadRequestObject) (stdapi.DownloadResponseObject, error) {
	if s.handlerErr != nil {
		return nil, s.handlerErr
	}
	if s.reader != nil {
		return stdapi.Download200ApplicationoctetStreamResponse{Body: s.reader(), ContentLength: s.contentLength}, nil
	}
	return stdapi.Download200ApplicationoctetStreamWriterResponse{Body: s.body, ContentLength: s.contentLength}, nil
}

func (s stdServer) Events(context.Context, stdapi.EventsRequestObject) (stdapi.EventsResponseObject, error) {
	if s.reader != nil {
		return stdapi.Events200TexteventStreamResponse{Body: s.reader()}, nil
	}
	return stdapi.Events200TexteventStreamWriterResponse{Body: s.body}, nil
}

func (s stdServer) Parts(context.Context, stdapi.PartsRequestObject) (stdapi.PartsResponseObject, error) {
	return stdapi.Parts200MultipartResponse(s.parts), nil
}

func (s stdServer) Report(context.Context, stdapi.ReportRequestObject) (stdapi.ReportResponseObject, error) {
	if s.reader != nil {
		return stdapi.Report200ApplicationpdfResponse{ReportApplicationpdfResponse: stdapi.ReportApplicationpdfResponse{Body: s.reader()}}, nil
	}
	return stdapi.Report200ApplicationpdfWriterResponse{Body: s.body}, nil
}

type ginServer struct{ *scenario }

func (s ginServer) Archive(context.Context, ginapi.ArchiveRequestObject) (ginapi.ArchiveResponseObject, error) {
	headers := ginapi.Archive200ResponseHeaders{XChecksum: "abc"}
	switch {
	case s.archiveStatus != 0 && s.reader != nil:
		return ginapi.ArchivedefaultApplicationzipResponse{Body: s.reader(), StatusCode: s.archiveStatus}, nil
	case s.archiveStatus != 0:
		return ginapi.ArchivedefaultApplicationzipWriterResponse{Body: s.body, StatusCode: s.archiveStatus}, nil
	case s.reader != nil:
		return ginapi.Archive200ApplicationzipResponse{Body: s.reader(), Headers: headers}, nil
	default:
		return ginapi.Archive200ApplicationzipWriterResponse{Body: s.body, Headers: headers}, nil
	}
}

func (s ginServer) Document(context.Context, ginapi.DocumentRequestObject) (ginapi.DocumentResponseObject, error) {
	return ginapi.Document200JSONResponse(s.document), nil
}

func (s ginServer) Download(context.Context, ginapi.DownloadRequestObject) (ginapi.DownloadResponseObject, error) {
	if s.handlerErr != nil {
		return nil, s.handlerErr
	}
	if s.reader != nil {
		return ginapi.Download200ApplicationoctetStreamResponse{Body: s.reader(), ContentLength: s.contentLength}, nil
	}
	return ginapi.Download200ApplicationoctetStreamWriterResponse{Body: s.body, ContentLength: s.contentLength}, nil
}

func (s ginServer) Events(context.Context, ginapi.EventsRequestObject) (ginapi.EventsResponseObject, error) {
	if s.reader != nil {
		return ginapi.Events200TexteventStreamResponse{Body: s.reader()}, nil
	}
	return ginapi.Events200TexteventStreamWriterResponse{Body: s.body}, nil
}

func (s ginServer) Parts(context.Context, ginapi.PartsRequestObject) (ginapi.PartsResponseObject, error) {
	return ginapi.Parts200MultipartResponse(s.parts), nil
}

func (s ginServer) Report(context.Context, ginapi.ReportRequestObject) (ginapi.ReportResponseObject, error) {
	if s.reader != nil {
		return ginapi.Report200ApplicationpdfResponse{ReportApplicationpdfResponse: ginapi.ReportApplicationpdfResponse{Body: s.reader()}}, nil
	}
	return ginapi.Report200ApplicationpdfWriterResponse{Body: s.body}, nil
}

type echoServer struct{ *scenario }

func (s echoServer) Archive(context.Context, echoapi.ArchiveRequestObject) (echoapi.ArchiveResponseObject, error) {
	headers := echoapi.Archive200ResponseHeaders{XChecksum: "abc"}
	switch {
	case s.archiveStatus != 0 && s.reader != nil:
		return echoapi.ArchivedefaultApplicationzipResponse{Body: s.reader(), StatusCode: s.archiveStatus}, nil
	case s.archiveStatus != 0:
		return echoapi.ArchivedefaultApplicationzipWriterResponse{Body: s.body, StatusCode: s.archiveStatus}, nil
	case s.reader != nil:
		return echoapi.Archive200ApplicationzipResponse{Body: s.reader(), Headers: headers}, nil
	default:
		return echoapi.Archive200ApplicationzipWriterResponse{Body: s.body, Headers: headers}, nil
	}
}

func (s echoServer) Document(context.Context, echoapi.DocumentRequestObject) (echoapi.DocumentResponseObject, error) {
	return echoapi.Document200JSONResponse(s.document), nil
}

func (s echoServer) Download(context.Context, echoapi.DownloadRequestObject) (echoapi.DownloadResponseObject, error) {
	if s.handlerErr != nil {
		return nil, s.handlerErr
	}
	if s.reader != nil {
		return echoapi.Download200ApplicationoctetStreamResponse{Body: s.reader(), ContentLength: s.contentLength}, nil
	}
	return echoapi.Download200ApplicationoctetStreamWriterResponse{Body: s.body, ContentLength: s.contentLength}, nil
}

func (s echoServer) Events(context.Context, echoapi.EventsRequestObject) (echoapi.EventsResponseObject, error) {
	if s.reader != nil {
		return echoapi.Events200TexteventStreamResponse{Body: s.reader()}, nil
	}
	return echoapi.Events200TexteventStreamWriterResponse{Body: s.body}, nil
}

func (s echoServer) Parts(context.Context, echoapi.PartsRequestObject) (echoapi.PartsResponseObject, error) {
	return echoapi.Parts200MultipartResponse(s.parts), nil
}

func (s echoServer) Report(context.Context, echoapi.ReportRequestObject) (echoapi.ReportResponseObject, error) {
	if s.reader != nil {
		return echoapi.Report200ApplicationpdfResponse{ReportApplicationpdfResponse: echoapi.ReportApplicationpdfResponse{Body: s.reader()}}, nil
	}
	return echoapi.Report200ApplicationpdfWriterResponse{Body: s.body}, nil
}

type echo5Server struct{ *scenario }

func (s echo5Server) Archive(context.Context, echo5api.ArchiveRequestObject) (echo5api.ArchiveResponseObject, error) {
	headers := echo5api.Archive200ResponseHeaders{XChecksum: "abc"}
	switch {
	case s.archiveStatus != 0 && s.reader != nil:
		return echo5api.ArchivedefaultApplicationzipResponse{Body: s.reader(), StatusCode: s.archiveStatus}, nil
	case s.archiveStatus != 0:
		return echo5api.ArchivedefaultApplicationzipWriterResponse{Body: s.body, StatusCode: s.archiveStatus}, nil
	case s.reader != nil:
		return echo5api.Archive200ApplicationzipResponse{Body: s.reader(), Headers: headers}, nil
	default:
		return echo5api.Archive200ApplicationzipWriterResponse{Body: s.body, Headers: headers}, nil
	}
}

func (s echo5Server) Document(context.Context, echo5api.DocumentRequestObject) (echo5api.DocumentResponseObject, error) {
	return echo5api.Document200JSONResponse(s.document), nil
}

func (s echo5Server) Download(context.Context, echo5api.DownloadRequestObject) (echo5api.DownloadResponseObject, error) {
	if s.handlerErr != nil {
		return nil, s.handlerErr
	}
	if s.reader != nil {
		return echo5api.Download200ApplicationoctetStreamResponse{Body: s.reader(), ContentLength: s.contentLength}, nil
	}
	return echo5api.Download200ApplicationoctetStreamWriterResponse{Body: s.body, ContentLength: s.contentLength}, nil
}

func (s echo5Server) Events(context.Context, echo5api.EventsRequestObject) (echo5api.EventsResponseObject, error) {
	if s.reader != nil {
		return echo5api.Events200TexteventStreamResponse{Body: s.reader()}, nil
	}
	return echo5api.Events200TexteventStreamWriterResponse{Body: s.body}, nil
}

func (s echo5Server) Parts(context.Context, echo5api.PartsRequestObject) (echo5api.PartsResponseObject, error) {
	return echo5api.Parts200MultipartResponse(s.parts), nil
}

func (s echo5Server) Report(context.Context, echo5api.ReportRequestObject) (echo5api.ReportResponseObject, error) {
	if s.reader != nil {
		return echo5api.Report200ApplicationpdfResponse{ReportApplicationpdfResponse: echo5api.ReportApplicationpdfResponse{Body: s.reader()}}, nil
	}
	return echo5api.Report200ApplicationpdfWriterResponse{Body: s.body}, nil
}

// frameworks are the strict servers under test. handler serves a scenario;
// onAbort, if not nil, replaces the default ResponseAbortedHandlerFunc, which
// aborts the response.
var frameworks = []struct {
	name    string
	handler func(s *scenario, onAbort func(err error)) http.Handler
}{
	{"stdhttp", func(s *scenario, onAbort func(err error)) http.Handler {
		si := stdapi.NewStrictHandler(stdServer{s}, nil)
		if onAbort != nil {
			si = stdapi.NewStrictHandlerWithOptions(stdServer{s}, nil, stdapi.StrictHTTPServerOptions{
				ResponseAbortedHandlerFunc: func(_ http.ResponseWriter, _ *http.Request, err error) { onAbort(err) },
			})
		}
		return stdapi.Handler(si)
	}},
	{"gin", func(s *scenario, onAbort func(err error)) http.Handler {
		si := ginapi.NewStrictHandler(ginServer{s}, nil)
		if onAbort != nil {
			si = ginapi.NewStrictHandlerWithOptions(ginServer{s}, nil, ginapi.StrictGinServerOptions{
				ResponseAbortedHandlerFunc: func(_ *gin.Context, err error) { onAbort(err) },
			})
		}
		gin.SetMode(gin.ReleaseMode)
		// No gin.Recovery: it would recover the panic that aborts a response.
		r := gin.New()
		ginapi.RegisterHandlers(r, si)
		return r
	}},
	{"echo", func(s *scenario, onAbort func(err error)) http.Handler {
		si := echoapi.NewStrictHandler(echoServer{s}, nil)
		if onAbort != nil {
			si = echoapi.NewStrictHandlerWithOptions(echoServer{s}, nil, echoapi.StrictEchoServerOptions{
				ResponseAbortedHandlerFunc: func(_ echov4.Context, err error) { onAbort(err) },
			})
		}
		e := echov4.New()
		echoapi.RegisterHandlers(e, si)
		return e
	}},
	{"echo5", func(s *scenario, onAbort func(err error)) http.Handler {
		si := echo5api.NewStrictHandler(echo5Server{s}, nil)
		if onAbort != nil {
			si = echo5api.NewStrictHandlerWithOptions(echo5Server{s}, nil, echo5api.StrictEchoServerOptions{
				ResponseAbortedHandlerFunc: func(_ *echov5.Context, err error) { onAbort(err) },
			})
		}
		e := echov5.New()
		echo5api.RegisterHandlers(e, si)
		return e
	}},
}

// protocols are the HTTP versions the tests run over. net/http aborts a
// response by closing the connection in HTTP/1.1 and by resetting the stream
// in HTTP/2.
var protocols = []struct {
	name  string
	start func(h http.Handler) *httptest.Server
}{
	{"HTTP1", httptest.NewServer},
	{"HTTP2", func(h http.Handler) *httptest.Server {
		srv := httptest.NewUnstartedServer(h)
		srv.EnableHTTP2 = true
		srv.StartTLS()
		return srv
	}},
}

// serveFunc starts a server for a scenario, which is closed when the test ends.
type serveFunc func(s *scenario, onAbort func(err error)) *httptest.Server

// forEachServer runs test once for each framework over each protocol.
func forEachServer(t *testing.T, test func(t *testing.T, serve serveFunc)) {
	t.Helper()
	for _, fw := range frameworks {
		for _, proto := range protocols {
			t.Run(fw.name+"/"+proto.name, func(t *testing.T) {
				test(t, func(s *scenario, onAbort func(err error)) *httptest.Server {
					srv := proto.start(fw.handler(s, onAbort))
					t.Cleanup(srv.Close)
					// A response that never arrives fails the test instead of hanging it.
					srv.Client().Timeout = 10 * time.Second
					return srv
				})
			})
		}
	}
}

// get requests path from srv, and returns the response with its body unread.
func get(t *testing.T, srv *httptest.Server, path string) *http.Response {
	t.Helper()
	resp, err := srv.Client().Get(srv.URL + path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

// received returns the error that the ResponseAbortedHandlerFunc of a test
// sent to ch.
func received(t *testing.T, ch <-chan error) error {
	t.Helper()
	select {
	case err := <-ch:
		return err
	case <-time.After(5 * time.Second):
		require.FailNow(t, "ResponseAbortedHandlerFunc was not called")
		return nil
	}
}

// fetch requests path from srv and reads the whole response. A response that
// is aborted before its headers were flushed fails the request, and one that
// is aborted later fails the read; err is the error of either.
func fetch(srv *httptest.Server, path string) (body string, err error) {
	resp, err := srv.Client().Get(srv.URL + path)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(resp.Body)
	return string(data), err
}

// closingReader counts how often it is closed.
type closingReader struct {
	io.Reader
	closed *atomic.Int32
}

func (r closingReader) Close() error {
	r.closed.Add(1)
	return nil
}

// failingReader returns "partial" from its first Read, and errBoom from every
// other.
type failingReader struct{ read bool }

func (r *failingReader) Read(p []byte) (int, error) {
	if r.read {
		return 0, errBoom
	}
	r.read = true
	return copy(p, "partial"), nil
}

func writeHello(w http.ResponseWriter) error {
	_, err := io.WriteString(w, "hello")
	return err
}

// failAfterPartial writes and flushes part of a body, so that the client has
// the headers and that part, and then fails.
func failAfterPartial(w http.ResponseWriter) error {
	if _, err := io.WriteString(w, "partial"); err != nil {
		return err
	}
	if err := http.NewResponseController(w).Flush(); err != nil {
		return err
	}
	return errBoom
}

// A reader is copied to the client and closed, as it always was.
func TestReaderIsCopiedAndClosed(t *testing.T) {
	forEachServer(t, func(t *testing.T, serve serveFunc) {
		var closed atomic.Int32
		srv := serve(&scenario{
			reader:        func() io.Reader { return closingReader{Reader: strings.NewReader("hello"), closed: &closed} },
			contentLength: 5,
		}, nil)

		for path, contentType := range map[string]string{
			"/download": "application/octet-stream",
			"/report":   "application/pdf", // declared under components/responses
			"/events":   "text/event-stream",
		} {
			resp := get(t, srv, path)
			body, err := io.ReadAll(resp.Body)
			require.NoError(t, err, path)
			assert.Equal(t, http.StatusOK, resp.StatusCode, path)
			assert.Equal(t, contentType, resp.Header.Get("Content-Type"), path)
			assert.Equal(t, "hello", string(body), path)
		}
		assert.Equal(t, int32(3), closed.Load(), "each reader is closed once")
	})
}

// The regression test for issue #1647. A reader that fails after the headers
// were sent aborts the response by default, and the error handler's response
// is no longer appended to the body.
func TestReaderErrorAbortsTheResponse(t *testing.T) {
	failing := func() io.Reader { return &failingReader{} }

	forEachServer(t, func(t *testing.T, serve serveFunc) {
		// The copy is not flushed, so the client may get no response at all.
		t.Run("unflushed", func(t *testing.T) {
			srv := serve(&scenario{reader: failing}, nil)

			body, err := fetch(srv, "/download")
			assert.Error(t, err, "the client must be able to tell that the body is incomplete")
			assert.NotContains(t, body, errBoom.Error())
		})

		// A reader in a streaming media type is flushed after each read, so the
		// client has the headers and the first part when the reader fails.
		t.Run("flushed", func(t *testing.T) {
			srv := serve(&scenario{reader: failing}, nil)

			resp := get(t, srv, "/events")
			assert.Equal(t, http.StatusOK, resp.StatusCode)

			body, err := io.ReadAll(resp.Body)
			assert.Error(t, err, "the client must be able to tell that the body is incomplete")
			assert.Equal(t, "partial", string(body))
		})

		// ResponseAbortedHandlerFunc gets the error of the reader. This one
		// returns, so the response ends as it stands.
		t.Run("handled", func(t *testing.T) {
			aborted := make(chan error, 1)
			srv := serve(&scenario{reader: failing}, func(err error) { aborted <- err })

			body, err := fetch(srv, "/download")
			require.NoError(t, err)
			assert.Equal(t, "partial", body)

			got := received(t, aborted)
			assert.ErrorIs(t, got, errBoom)
			assert.ErrorIs(t, got, http.ErrAbortHandler)
		})
	})
}

// A reader in a streaming media type is still flushed after each read: the
// client reads the first event before the second is written to the reader.
func TestStreamingReaderIsFlushedAfterEachRead(t *testing.T) {
	forEachServer(t, func(t *testing.T, serve serveFunc) {
		pr, pw := io.Pipe()
		srv := serve(&scenario{reader: func() io.Reader { return pr }}, nil)

		// A write to the pipe returns once the generated code has read it.
		go func() { _, _ = io.WriteString(pw, "data: first\n\n") }()

		resp := get(t, srv, "/events")
		reader := bufio.NewReader(resp.Body)

		first, err := reader.ReadString('\n')
		require.NoError(t, err)
		assert.Equal(t, "data: first\n", first)

		go func() {
			_, _ = io.WriteString(pw, "data: second\n\n")
			_ = pw.Close()
		}()

		rest, err := io.ReadAll(reader)
		require.NoError(t, err)
		assert.Equal(t, "\ndata: second\n\n", string(rest))
	})
}

// The response with a reader is sent as the one with a function, so it has to
// pass on its headers and its status code. Both kinds of response send them.
func TestBothBodyKindsSendHeadersAndStatus(t *testing.T) {
	forEachServer(t, func(t *testing.T, serve serveFunc) {
		for name, s := range map[string]scenario{
			"reader":   {reader: func() io.Reader { return strings.NewReader("hello") }},
			"function": {body: writeHello},
		} {
			t.Run(name, func(t *testing.T) {
				resp := get(t, serve(&s, nil), "/archive")
				body, err := io.ReadAll(resp.Body)
				require.NoError(t, err)
				assert.Equal(t, http.StatusOK, resp.StatusCode)
				assert.Equal(t, "application/zip", resp.Header.Get("Content-Type"))
				assert.Equal(t, "abc", resp.Header.Get("X-Checksum"))
				assert.Equal(t, "hello", string(body))

				s.archiveStatus = http.StatusTeapot
				resp = get(t, serve(&s, nil), "/archive")
				body, err = io.ReadAll(resp.Body)
				require.NoError(t, err)
				assert.Equal(t, http.StatusTeapot, resp.StatusCode)
				assert.Equal(t, "hello", string(body))
			})
		}
	})
}

// A body function writes the body, after the generated code has sent the
// status, the Content-Type of the spec and the Content-Length of the response.
func TestBodyFunctionWritesTheBody(t *testing.T) {
	forEachServer(t, func(t *testing.T, serve serveFunc) {
		srv := serve(&scenario{body: writeHello, contentLength: 5}, nil)

		for path, contentType := range map[string]string{
			"/download": "application/octet-stream",
			"/report":   "application/pdf", // declared under components/responses
			"/events":   "text/event-stream",
		} {
			resp := get(t, srv, path)
			body, err := io.ReadAll(resp.Body)
			require.NoError(t, err, path)
			assert.Equal(t, http.StatusOK, resp.StatusCode, path)
			assert.Equal(t, contentType, resp.Header.Get("Content-Type"), path)
			assert.Equal(t, "hello", string(body), path)
		}

		resp := get(t, srv, "/download")
		assert.Equal(t, "5", resp.Header.Get("Content-Length"))
	})
}

// A response without a body function has an empty body.
func TestNilBodyFunctionIsAnEmptyBody(t *testing.T) {
	forEachServer(t, func(t *testing.T, serve serveFunc) {
		srv := serve(&scenario{}, nil)

		resp := get(t, srv, "/download")
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Empty(t, body)
	})
}

// A body function that fails after the headers were sent aborts the response
// by default too: the client gets what was written and then an error, whether
// or not a Content-Length was declared, and nothing is appended to the body.
func TestBodyErrorAbortsTheResponse(t *testing.T) {
	forEachServer(t, func(t *testing.T, serve serveFunc) {
		for name, contentLength := range map[string]int64{"chunked": 0, "Content-Length": 100} {
			t.Run(name, func(t *testing.T) {
				srv := serve(&scenario{body: failAfterPartial, contentLength: contentLength}, nil)

				resp := get(t, srv, "/download")
				assert.Equal(t, http.StatusOK, resp.StatusCode)

				body, err := io.ReadAll(resp.Body)
				assert.Error(t, err, "the client must be able to tell that the body is incomplete")
				assert.Equal(t, "partial", string(body))
			})
		}
	})
}

// ResponseAbortedHandlerFunc gets the error of the body function, marked with
// http.ErrAbortHandler. One that returns instead of aborting ends the response
// as it stands, and still nothing is appended to the body.
func TestAbortedHandlerGetsTheBodyError(t *testing.T) {
	forEachServer(t, func(t *testing.T, serve serveFunc) {
		aborted := make(chan error, 1)
		srv := serve(&scenario{body: failAfterPartial}, func(err error) { aborted <- err })

		resp := get(t, srv, "/download")
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		assert.Equal(t, "partial", string(body))

		got := received(t, aborted)
		assert.ErrorIs(t, got, errBoom)
		assert.ErrorIs(t, got, http.ErrAbortHandler)
	})
}

// An error before the headers are sent still gets an error response, and is
// not an aborted response: an error that the handler returns, and a JSON body
// that fails to encode.
func TestErrorBeforeTheHeadersGetsAnErrorResponse(t *testing.T) {
	forEachServer(t, func(t *testing.T, serve serveFunc) {
		aborted := make(chan error, 1)
		srv := serve(&scenario{
			handlerErr: errBoom,
			document:   map[string]any{"unencodable": make(chan int)},
		}, func(err error) { aborted <- err })

		for _, path := range []string{"/download", "/document"} {
			resp := get(t, srv, path)
			assert.Equal(t, http.StatusInternalServerError, resp.StatusCode, path)
		}
		assert.Empty(t, aborted, "ResponseAbortedHandlerFunc must not be called")
	})
}

// failingWriter is a ResponseWriter whose connection is gone.
type failingWriter struct{ header http.Header }

func (w failingWriter) Header() http.Header     { return w.header }
func (failingWriter) WriteHeader(int)           {}
func (failingWriter) Write([]byte) (int, error) { return 0, errWrite }

// A body that the generated code writes itself, here a JSON one, can fail
// after the headers too, when the client has gone away. That error also goes
// to ResponseAbortedHandlerFunc, and not to the handler that would try to
// send an error response.
func TestWriteErrorOfEncodedBodyAbortsTheResponse(t *testing.T) {
	for _, fw := range frameworks {
		t.Run(fw.name, func(t *testing.T) {
			aborted := make(chan error, 1)
			handler := fw.handler(&scenario{document: map[string]any{"key": "value"}}, func(err error) { aborted <- err })

			handler.ServeHTTP(failingWriter{header: http.Header{}}, httptest.NewRequest(http.MethodGet, "/document", nil))

			got := received(t, aborted)
			assert.ErrorIs(t, got, errWrite)
			assert.ErrorIs(t, got, http.ErrAbortHandler)
		})
	}
}

// A multipart body is a function as well. When it fails, the closing boundary
// is not written, so that the body doesn't look complete, and the error goes
// to ResponseAbortedHandlerFunc.
func TestPartsErrorLeavesOutTheClosingBoundary(t *testing.T) {
	writeField := func(w *multipart.Writer) error { return w.WriteField("name", "value") }

	// read returns the body of /parts, and the boundary that ends a complete one.
	read := func(t *testing.T, srv *httptest.Server) (body, closingBoundary string) {
		resp := get(t, srv, "/parts")
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		data, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		_, params, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
		require.NoError(t, err)
		require.NotEmpty(t, params["boundary"])
		return string(data), "--" + params["boundary"] + "--"
	}

	forEachServer(t, func(t *testing.T, serve serveFunc) {
		t.Run("complete", func(t *testing.T) {
			body, closingBoundary := read(t, serve(&scenario{parts: writeField}, nil))
			assert.Contains(t, body, "value")
			assert.Contains(t, body, closingBoundary)
		})

		t.Run("failed", func(t *testing.T) {
			aborted := make(chan error, 1)
			srv := serve(&scenario{parts: func(w *multipart.Writer) error {
				if err := writeField(w); err != nil {
					return err
				}
				return errBoom
			}}, func(err error) { aborted <- err })

			body, closingBoundary := read(t, srv)
			assert.Contains(t, body, "value")
			assert.NotContains(t, body, closingBoundary)
			assert.ErrorIs(t, received(t, aborted), errBoom)
		})
	})
}

// The generated code doesn't flush for a body function, not even in a
// streaming media type: the function decides when its events go out. The
// client reads the first event while the function is still waiting to write
// the second.
func TestBodyFunctionFlushesItsOwnEvents(t *testing.T) {
	forEachServer(t, func(t *testing.T, serve serveFunc) {
		firstRead := make(chan struct{})
		srv := serve(&scenario{body: func(w http.ResponseWriter) error {
			if _, err := io.WriteString(w, "data: first\n\n"); err != nil {
				return err
			}
			if err := http.NewResponseController(w).Flush(); err != nil {
				return err
			}
			select {
			case <-firstRead:
			case <-time.After(5 * time.Second):
				return errors.New("the first event did not reach the client before the second was written")
			}
			_, err := io.WriteString(w, "data: second\n\n")
			return err
		}}, nil)

		resp := get(t, srv, "/events")
		reader := bufio.NewReader(resp.Body)

		first, err := reader.ReadString('\n')
		require.NoError(t, err)
		assert.Equal(t, "data: first\n", first)
		close(firstRead)

		rest, err := io.ReadAll(reader)
		require.NoError(t, err)
		assert.Equal(t, "\ndata: second\n\n", string(rest))
	})
}
