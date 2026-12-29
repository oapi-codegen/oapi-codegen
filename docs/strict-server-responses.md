# Streamed responses and errors in a strict server

A [strict server](../README.md#strict-server) sends a response in two steps: the status line and headers, then the body. An error before the first step can still become an error response. An error after it can't: the client already has a `200`, and all that is left to decide is whether the client can tell that the body is incomplete, and whether you get to hear about the error.

This page covers how to return a body that the strict server doesn't encode itself, and what happens when a response fails after its headers were sent. Such a body is best written by a function, in a `...WriterResponse`. The older response with an `io.Reader` is still there, and still works. It applies to the strict servers of `std-http-server`, `chi-server`, `gorilla-server`, `gin-server`, `echo-server` and `echo5-server`. Those of `iris-server`, `fiber-server` and `fiber-v3-server` have neither the `...WriterResponse` types nor `ResponseAbortedHandlerFunc` yet.

- [Write the body with a function](#write-the-body-with-a-function)
- [The older way: a reader](#the-older-way-a-reader)
- [Errors after the headers](#errors-after-the-headers)
- [Declare a `Content-Length` when you can](#declare-a-content-length-when-you-can)
- [Recovery middleware](#recovery-middleware)
- [Response types of your own](#response-types-of-your-own)
- [What changed for existing servers](#what-changed-for-existing-servers)

## Write the body with a function

A response in a media type that the strict server doesn't encode, which is anything but JSON, a form, text or multipart, has a response type whose body is a function:

```go
type GetDocument200ApplicationoctetStreamWriterResponse struct {
	Body          func(w http.ResponseWriter) error
	ContentLength int64
}
```

Use this one in new code. The generated code sets the `Content-Type`, the `Content-Length` if you gave one and the headers of the response, sends them with the status, and then calls `Body`, which writes the body to the response. A nil `Body` is an empty body. This is how a multipart response works as well, with a `*multipart.Writer` in place of the `http.ResponseWriter`.

Everything that can fail before the first byte belongs in the handler, where it can still become a response of its own. What is left for `Body` is the transfer:

```go
func (s *Server) GetDocument(ctx context.Context, request GetDocumentRequestObject) (GetDocumentResponseObject, error) {
	object, err := s.store.Open(ctx, request.Id)
	if errors.Is(err, ErrNotFound) {
		return GetDocument404JSONResponse{Message: "no such document"}, nil
	}
	if err != nil {
		return nil, err
	}

	return GetDocument200ApplicationoctetStreamWriterResponse{
		ContentLength: object.Size,
		Body: func(w http.ResponseWriter) error {
			defer object.Close()
			_, err := io.Copy(w, object)
			return err
		},
	}, nil
}
```

`Body` is only called if the response is sent. If a strict middleware replaces the response, close what the function would have closed.

Because `Body` writes to the response itself, your code is in charge of the transfer. It can:

- tell an error of its source from an error of the client, since it makes both calls;
- flush when it chooses, with `http.NewResponseController(w).Flush()`;
- set a write deadline, or send trailers;
- recover from an error and carry on, or end the body in a way the client understands, such as a final event in an event stream, and return nil.

The generated code never flushes for a function, whatever the media type. A `Body` that streams events flushes after each one:

```go
Body: func(w http.ResponseWriter) error {
	response := http.NewResponseController(w)
	for event := range events {
		if _, err := fmt.Fprintf(w, "data: %s\n\n", event); err != nil {
			return err
		}
		if err := response.Flush(); err != nil {
			return err
		}
	}
	return nil
},
```

## The older way: a reader

The same response has a second type, whose body is an `io.Reader`. It has the name the response always had, without `Writer`:

```go
type GetDocument200ApplicationoctetStreamResponse struct {
	Body          io.Reader
	ContentLength int64
}
```

This was the only way to return such a body before the `...WriterResponse` types existed. It is kept so that existing servers compile and behave as they did, and because it is the least code when all there is to say about the transfer is where the bytes come from:

```go
return GetDocument200ApplicationoctetStreamResponse{Body: file, ContentLength: size}, nil
```

The generated code sends the headers, copies the reader to the client, and closes it if it is an `io.ReadCloser`. For a response in one of the `output-options.streaming-content-types`, such as `text/event-stream`, it flushes after every read.

What it costs is visibility and control. The copy is made for you, so your code doesn't see it fail, can't tell a failing source from a client that went away, and can't decide when to flush or how to end a body that went wrong. A handler that produces its body as it goes has to feed the reader through an `io.Pipe` from a goroutine. None of that is needed with a function, so prefer the `...WriterResponse` for anything new, and consider moving a response over when you next touch it:

```go
// file is an io.ReadCloser, such as an *os.File, and size is its length.

// Before: the generated code copies file to the client, and closes it.
return GetDocument200ApplicationoctetStreamResponse{Body: file, ContentLength: size}, nil

// After: the function does both.
return GetDocument200ApplicationoctetStreamWriterResponse{
	ContentLength: size,
	Body: func(w http.ResponseWriter) error {
		defer file.Close()
		_, err := io.Copy(w, file)
		return err
	},
}, nil
```

Both types are a `GetDocumentResponseObject`, so a server can move one operation at a time. The response with a reader is in fact sent as the one with a function, whose function copies the reader, so everything below holds for both.

## Errors after the headers

A reader that fails part-way, a `Body` function that returns an error, a multipart function that returns an error, and a failed write of a body that the generated code encodes all happen after the headers were sent. None of these go to `ResponseErrorHandlerFunc`, which exists to send an error response. They go to an option of their own:

```go
type StrictHTTPServerOptions struct {
	RequestErrorHandlerFunc    func(w http.ResponseWriter, r *http.Request, err error)
	ResponseErrorHandlerFunc   func(w http.ResponseWriter, r *http.Request, err error)
	ResponseAbortedHandlerFunc func(w http.ResponseWriter, r *http.Request, err error)
}
```

The default `ResponseAbortedHandlerFunc` panics with [`http.ErrAbortHandler`](https://pkg.go.dev/net/http#ErrAbortHandler). `net/http` recovers that panic without logging it and aborts the response: it closes an HTTP/1.1 connection without ending the body, and resets an HTTP/2 stream. The client then gets an error while it reads the body, instead of a body that looks complete.

Set the option to hear about these errors. Most of them are clients that went away, so the default says nothing. To log them and still abort:

```go
handler := NewStrictHandlerWithOptions(server, nil, StrictHTTPServerOptions{
	ResponseAbortedHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
		slog.ErrorContext(r.Context(), "response aborted", "path", r.URL.Path, "error", err)
		panic(http.ErrAbortHandler)
	},
})
```

It must not write to the response. If it returns instead of panicking, the response ends as it stands.

Gin has the same option in `StrictGinServerOptions`, with the signature `func(ctx *gin.Context, err error)`. Echo has it in `StrictEchoServerOptions`, which is passed to `NewStrictHandlerWithOptions`.

The error passed to the handler wraps both `http.ErrAbortHandler` and the error that caused it, so `errors.Is` and `errors.As` find the cause.

Errors before the headers are not affected. An error that your handler returns, a JSON body that fails to encode and a response header that fails to serialize go to the response error handler, which can still send an error response.

## Declare a `Content-Length` when you can

Aborting a response is the only signal available for a body of unknown length, and it doesn't survive every proxy. A declared length is a better one: every client checks it, and a body that falls short of it is an error whatever happened in between. If you know the size before you start, as you do for an object in a store or a file on disk, set `ContentLength`.

With a `Content-Length`, `net/http` also hands a copy from a file to the kernel. On `std-http-server`, `chi-server` and `gorilla-server`, the copy of a reader and a `Body` function both write to the `http.ResponseWriter` of the request and not to a wrapper of it, so `io.Copy(w, file)` keeps that path.

## Recovery middleware

The default abort is a panic, so a middleware that recovers panics decides whether it works:

- Chi's `middleware.Recoverer` and Echo's `middleware.Recover` pass `http.ErrAbortHandler` on, and the response is aborted.
- Gin's `gin.Recovery`, which `gin.Default()` installs, recovers it and ends the request normally. The response is not aborted, so a client only notices a truncated body if a `Content-Length` was declared.
- A recovery middleware of your own should re-panic when the value it recovered is `http.ErrAbortHandler`. One that logs every panic will otherwise log each client that goes away in the middle of a response.

## Response types of your own

Any type with the right `Visit*Response` method is a response, and you may have written some. They keep working: an error that such a method returns goes to the response error handler.

If your method can fail after it has called `WriteHeader`, mark that error the way the generated methods do, so that it goes to `ResponseAbortedHandlerFunc` instead:

```go
func (r archiveResponse) VisitGetArchiveResponse(w http.ResponseWriter) error {
	w.Header().Set("Content-Type", "application/zip")
	w.WriteHeader(http.StatusOK)
	if err := r.writeArchive(w); err != nil {
		return errors.Join(http.ErrAbortHandler, err)
	}
	return nil
}
```

## What changed for existing servers

`ResponseAbortedHandlerFunc` and the `...WriterResponse` types were added together, to fix [issue #1647](https://github.com/oapi-codegen/oapi-codegen/issues/1647). Before, every error of a response went to `ResponseErrorHandlerFunc`. For a download that failed half-way, the default handler called `http.Error`: the status couldn't change any more, so `net/http` logged `superfluous response.WriteHeader call`, and the error message was appended to the part of the file that had been sent. A client that wasn't told the length of the body received a `200` whose body was a truncated file followed by an error message, and had no way to tell.

Handlers that return a reader compile as before, and need not change. What a server that is regenerated will notice:

- A `ResponseErrorHandlerFunc` that logged errors of the transfer no longer receives them. Set `ResponseAbortedHandlerFunc` to log them.
- A response that fails after its headers is aborted, where it used to end normally with the error handler's output appended.
- That includes a JSON, form or text body whose write fails because the client has gone away, which used to call the error handler to send a response into a dead connection.
- A multipart body whose function returns an error no longer ends with the closing boundary, which made it look complete.
- Code that builds a `StrictHTTPServerOptions` or `StrictGinServerOptions` without field names needs the new field.
