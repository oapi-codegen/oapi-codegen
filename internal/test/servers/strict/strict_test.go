package serversstrict

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/go-chi/chi/v5"
	fiberv3 "github.com/gofiber/fiber/v3"
	fiberv3adaptor "github.com/gofiber/fiber/v3/middleware/adaptor"
	"github.com/kataras/iris/v12"
	"github.com/labstack/echo/v4"
	echov5 "github.com/labstack/echo/v5"
	"github.com/stretchr/testify/assert"

	chiAPI "github.com/oapi-codegen/oapi-codegen/v2/internal/test/servers/strict/chi"
	clientAPI "github.com/oapi-codegen/oapi-codegen/v2/internal/test/servers/strict/client"
	echoAPI "github.com/oapi-codegen/oapi-codegen/v2/internal/test/servers/strict/echo"
	echo5API "github.com/oapi-codegen/oapi-codegen/v2/internal/test/servers/strict/echo5"
	fiberv3API "github.com/oapi-codegen/oapi-codegen/v2/internal/test/servers/strict/fiberv3"
	ginAPI "github.com/oapi-codegen/oapi-codegen/v2/internal/test/servers/strict/gin"
	irisAPI "github.com/oapi-codegen/oapi-codegen/v2/internal/test/servers/strict/iris"

	"github.com/oapi-codegen/runtime"
	"github.com/oapi-codegen/testutil"
)

func TestIrisServer(t *testing.T) {
	server := irisAPI.StrictServer{}
	strictHandler := irisAPI.NewStrictHandler(server, nil)
	i := iris.New()
	irisAPI.RegisterHandlers(i, strictHandler)
	testImpl(t, i)
	testVendorJSON(t, i)
}

type failingJSONCodec struct{ runtime.StdJSONCodec }

func (failingJSONCodec) MarshalWrite(w io.Writer, _ any) error {
	_, _ = io.WriteString(w, `{"partial":`)
	return errors.New("encoding failed")
}

func (failingJSONCodec) UnmarshalRead(r io.Reader, v any) error {
	return json.NewDecoder(r).Decode(v)
}

// From issue-2764: Iris must be able to send a 500 even when the runtime
// codec fails after writing part of the response.
func TestIrisResponseEncodingError(t *testing.T) {
	runtime.SetJSONCodec(failingJSONCodec{})
	t.Cleanup(func() { runtime.SetJSONCodec(nil) })

	app := iris.New()
	irisAPI.RegisterHandlers(app, irisAPI.NewStrictHandler(irisAPI.StrictServer{}, nil))
	rr := testutil.NewRequest().Post("/with-headers").WithHeader("header1", "value1").WithHeader("header2", "890").
		WithContentType("application/json").WithBody([]byte(`{"value":"test"}`)).GoWithHTTPHandler(t, app).Recorder
	assert.Equal(t, http.StatusInternalServerError, rr.Code)
	assert.Equal(t, "encoding failed", rr.Body.String())
	assert.Empty(t, rr.Header().Get("header1"))
	assert.Empty(t, rr.Header().Get("header2"))
	assert.NotContains(t, rr.Header().Get("Content-Type"), "application/json")
}

func TestChiServer(t *testing.T) {
	server := chiAPI.StrictServer{}
	strictHandler := chiAPI.NewStrictHandler(server, nil)
	r := chi.NewRouter()
	handler := chiAPI.HandlerFromMux(strictHandler, r)
	testImpl(t, handler)
	testVendorJSON(t, handler)
}

func TestEchoServer(t *testing.T) {
	server := echoAPI.StrictServer{}
	strictHandler := echoAPI.NewStrictHandler(server, nil)
	e := echo.New()
	echoAPI.RegisterHandlers(e, strictHandler)
	testImpl(t, e)
}

func TestEcho5Server(t *testing.T) {
	server := echo5API.StrictServer{}
	strictHandler := echo5API.NewStrictHandler(server, nil)
	e := echov5.New()
	echo5API.RegisterHandlers(e, strictHandler)
	testImpl(t, e)
}

func TestGinServer(t *testing.T) {
	server := ginAPI.StrictServer{}
	strictHandler := ginAPI.NewStrictHandler(server, nil)
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	ginAPI.RegisterHandlers(r, strictHandler)
	testImpl(t, r)
	testVendorJSON(t, r)
}

// Fiber v3 specializes the shared strict Fiber template through the hooks in
// templates/fiber-v3/hooks.tmpl: bodies bind via ctx.Bind().Body rather than
// v2's ctx.BodyParser, and the handler context is ctx.Context() rather than
// ctx.UserContext(). Exercising the same suite as v2 keeps those overrides
// honest.
func TestFiberV3Server(t *testing.T) {
	server := fiberv3API.StrictServer{}
	strictHandler := fiberv3API.NewStrictHandler(server, nil)
	app := fiberv3.New()
	fiberv3API.RegisterHandlers(app, strictHandler)
	testImpl(t, fiberv3adaptor.FiberApp(app))
	testVendorJSON(t, fiberv3adaptor.FiberApp(app))
}

type erroringFiberV3Server struct{ fiberv3API.StrictServer }

func (erroringFiberV3Server) JSONExample(ctx context.Context, request fiberv3API.JSONExampleRequestObject) (fiberv3API.JSONExampleResponseObject, error) {
	return nil, errors.New("handler failure")
}

// Errors returned by strict handlers must reach fiber's error chain untouched,
// where the default handler reports them as 500 rather than being wrapped as a
// 400. This mirrors TestFiberHandlerErrorIsServerError on the v2 side.
func TestFiberV3HandlerErrorIsServerError(t *testing.T) {
	strictHandler := fiberv3API.NewStrictHandler(erroringFiberV3Server{}, nil)
	app := fiberv3.New()
	fiberv3API.RegisterHandlers(app, strictHandler)

	value := "123"
	requestBody := clientAPI.Example{Value: &value}
	rr := testutil.NewRequest().Post("/json").WithJsonBody(requestBody).GoWithHTTPHandler(t, fiberv3adaptor.FiberApp(app)).Recorder
	assert.Equal(t, http.StatusInternalServerError, rr.Code)
}

// testVendorJSON sends a request body in a JSON media type other than
// application/json (issue #2744). Every backend decodes it but Echo, whose
// binder refuses the media type: the echo and echo5 packages test that.
func testVendorJSON(t *testing.T, handler http.Handler) {
	t.Run("VendorJSONExample", func(t *testing.T) {
		for _, contentType := range []string{"application/vnd.example+json", "application/vnd.example+json; charset=utf-8"} {
			rr := testutil.NewRequest().Post("/vendor-json/path-value").WithContentType(contentType).WithBody([]byte(`{"name":"body-value"}`)).GoWithHTTPHandler(t, handler).Recorder
			assert.Equal(t, http.StatusOK, rr.Code, contentType)
			assert.Equal(t, "application/json", rr.Header().Get("Content-Type"), contentType)
			assert.JSONEq(t, `{"name":"body-value"}`, rr.Body.String(), contentType)
		}
	})
}

func testImpl(t *testing.T, handler http.Handler) {
	t.Run("JSONExample", func(t *testing.T) {
		value := "123"
		requestBody := clientAPI.Example{Value: &value}
		rr := testutil.NewRequest().Post("/json").WithJsonBody(requestBody).GoWithHTTPHandler(t, handler).Recorder
		assert.Equal(t, http.StatusOK, rr.Code)
		assert.True(t, strings.HasPrefix(rr.Header().Get("Content-Type"), "application/json"))
		var responseBody clientAPI.Example
		err := json.NewDecoder(rr.Body).Decode(&responseBody)
		assert.NoError(t, err)
		assert.Equal(t, requestBody, responseBody)
	})
	t.Run("SameNameParamAndBodyProperty", func(t *testing.T) {
		// Regression test for issue #1757: the "name" path parameter must not
		// be bound into the request body's same-named "name" property.
		rr := testutil.NewRequest().Post("/same-name-param-and-body-property/path-value").WithJsonBody(clientAPI.SameName{}).GoWithHTTPHandler(t, handler).Recorder
		assert.Equal(t, http.StatusOK, rr.Code)
		var responseBody clientAPI.SameName
		err := json.NewDecoder(rr.Body).Decode(&responseBody)
		assert.NoError(t, err)
		assert.Nil(t, responseBody.Name)
	})
	t.Run("URLEncodedExample", func(t *testing.T) {
		value := "456"
		requestBody := clientAPI.Example{Value: &value}
		requestBodyEncoded, err := runtime.MarshalForm(&requestBody, nil)
		assert.NoError(t, err)
		rr := testutil.NewRequest().Post("/urlencoded").WithContentType("application/x-www-form-urlencoded").WithBody([]byte(requestBodyEncoded.Encode())).GoWithHTTPHandler(t, handler).Recorder
		assert.Equal(t, http.StatusOK, rr.Code)
		assert.Equal(t, "application/x-www-form-urlencoded", rr.Header().Get("Content-Type"))
		values, err := url.ParseQuery(rr.Body.String())
		assert.NoError(t, err)
		var responseBody clientAPI.Example
		err = runtime.BindForm(&responseBody, values, nil, nil)
		assert.NoError(t, err)
		assert.Equal(t, requestBody, responseBody)
	})
	t.Run("MultipartExample", func(t *testing.T) {
		value := "789"
		fieldName := "value"
		var writer bytes.Buffer
		mw := multipart.NewWriter(&writer)
		field, err := mw.CreateFormField(fieldName)
		assert.NoError(t, err)
		_, _ = field.Write([]byte(value))
		assert.NoError(t, mw.Close())
		rr := testutil.NewRequest().Post("/multipart").WithContentType(mw.FormDataContentType()).WithBody(writer.Bytes()).GoWithHTTPHandler(t, handler).Recorder
		assert.Equal(t, http.StatusOK, rr.Code)
		contentType, params, err := mime.ParseMediaType(rr.Header().Get("Content-Type"))
		assert.NoError(t, err)
		assert.Equal(t, "multipart/form-data", contentType)
		reader := multipart.NewReader(rr.Body, params["boundary"])
		part, err := reader.NextPart()
		assert.NoError(t, err)
		assert.Equal(t, part.FormName(), fieldName)
		readValue, err := io.ReadAll(part)
		assert.NoError(t, err)
		assert.Equal(t, value, string(readValue))
		_, err = reader.NextPart()
		assert.Equal(t, io.EOF, err)
	})
	t.Run("MultipartRelatedExample", func(t *testing.T) {
		value := "789"
		fieldName := "value"
		var writer bytes.Buffer
		mw := multipart.NewWriter(&writer)
		field, err := mw.CreateFormField(fieldName)
		assert.NoError(t, err)
		_, _ = field.Write([]byte(value))
		assert.NoError(t, mw.Close())
		rr := testutil.NewRequest().Post("/multipart-related").WithContentType(mime.FormatMediaType("multipart/related", map[string]string{"boundary": mw.Boundary()})).WithBody(writer.Bytes()).GoWithHTTPHandler(t, handler).Recorder
		assert.Equal(t, http.StatusOK, rr.Code)
		contentType, params, err := mime.ParseMediaType(rr.Header().Get("Content-Type"))
		assert.NoError(t, err)
		assert.Equal(t, "multipart/related", contentType)
		reader := multipart.NewReader(rr.Body, params["boundary"])
		part, err := reader.NextPart()
		assert.NoError(t, err)
		assert.Equal(t, part.FormName(), fieldName)
		readValue, err := io.ReadAll(part)
		assert.NoError(t, err)
		assert.Equal(t, value, string(readValue))
		_, err = reader.NextPart()
		assert.Equal(t, io.EOF, err)
	})
	t.Run("TextExample", func(t *testing.T) {
		value := "text"
		rr := testutil.NewRequest().Post("/text").WithContentType("text/plain").WithBody([]byte(value)).GoWithHTTPHandler(t, handler).Recorder
		assert.Equal(t, http.StatusOK, rr.Code)
		assert.Equal(t, "text/plain", rr.Header().Get("Content-Type"))
		assert.Equal(t, value, rr.Body.String())
	})
	t.Run("UnknownExample", func(t *testing.T) {
		data := []byte("unknown data")
		rr := testutil.NewRequest().Post("/unknown").WithContentType("image/png").WithBody(data).GoWithHTTPHandler(t, handler).Recorder
		assert.Equal(t, http.StatusOK, rr.Code)
		assert.Equal(t, "video/mp4", rr.Header().Get("Content-Type"))
		assert.Equal(t, data, rr.Body.Bytes())
	})
	t.Run("MultipleRequestAndResponseTypesJSON", func(t *testing.T) {
		value := "123"
		requestBody := clientAPI.Example{Value: &value}
		rr := testutil.NewRequest().Post("/multiple").WithJsonBody(requestBody).GoWithHTTPHandler(t, handler).Recorder
		assert.Equal(t, http.StatusOK, rr.Code)
		assert.True(t, strings.HasPrefix(rr.Header().Get("Content-Type"), "application/json"))
		var responseBody clientAPI.Example
		err := json.NewDecoder(rr.Body).Decode(&responseBody)
		assert.NoError(t, err)
		assert.Equal(t, requestBody, responseBody)
	})
	t.Run("MultipleRequestAndResponseTypesFormdata", func(t *testing.T) {
		value := "456"
		requestBody := clientAPI.Example{Value: &value}
		requestBodyEncoded, err := runtime.MarshalForm(&requestBody, nil)
		assert.NoError(t, err)
		rr := testutil.NewRequest().Post("/multiple").WithContentType("application/x-www-form-urlencoded").WithBody([]byte(requestBodyEncoded.Encode())).GoWithHTTPHandler(t, handler).Recorder
		assert.Equal(t, http.StatusOK, rr.Code)
		assert.Equal(t, "application/x-www-form-urlencoded", rr.Header().Get("Content-Type"))
		values, err := url.ParseQuery(rr.Body.String())
		assert.NoError(t, err)
		var responseBody clientAPI.Example
		err = runtime.BindForm(&responseBody, values, nil, nil)
		assert.NoError(t, err)
		assert.Equal(t, requestBody, responseBody)
	})
	t.Run("MultipleRequestAndResponseTypesMultipart", func(t *testing.T) {
		value := "789"
		fieldName := "value"
		var writer bytes.Buffer
		mw := multipart.NewWriter(&writer)
		field, err := mw.CreateFormField(fieldName)
		assert.NoError(t, err)
		_, _ = field.Write([]byte(value))
		assert.NoError(t, mw.Close())
		rr := testutil.NewRequest().Post("/multiple").WithContentType(mw.FormDataContentType()).WithBody(writer.Bytes()).GoWithHTTPHandler(t, handler).Recorder
		assert.Equal(t, http.StatusOK, rr.Code)
		contentType, params, err := mime.ParseMediaType(rr.Header().Get("Content-Type"))
		assert.NoError(t, err)
		assert.Equal(t, "multipart/form-data", contentType)
		reader := multipart.NewReader(rr.Body, params["boundary"])
		part, err := reader.NextPart()
		assert.NoError(t, err)
		assert.Equal(t, part.FormName(), fieldName)
		readValue, err := io.ReadAll(part)
		assert.NoError(t, err)
		assert.Equal(t, value, string(readValue))
		_, err = reader.NextPart()
		assert.Equal(t, io.EOF, err)
	})
	t.Run("MultipleRequestAndResponseTypesText", func(t *testing.T) {
		value := "text"
		rr := testutil.NewRequest().Post("/multiple").WithContentType("text/plain").WithBody([]byte(value)).GoWithHTTPHandler(t, handler).Recorder
		assert.Equal(t, http.StatusOK, rr.Code)
		assert.Equal(t, "text/plain", rr.Header().Get("Content-Type"))
		assert.Equal(t, value, rr.Body.String())
	})
	t.Run("MultipleRequestAndResponseTypesImage", func(t *testing.T) {
		data := []byte("unknown data")
		rr := testutil.NewRequest().Post("/multiple").WithContentType("image/png").WithBody(data).GoWithHTTPHandler(t, handler).Recorder
		assert.Equal(t, http.StatusOK, rr.Code)
		assert.Equal(t, "image/png", rr.Header().Get("Content-Type"))
		assert.Equal(t, data, rr.Body.Bytes())
	})
	t.Run("HeadersExample", func(t *testing.T) {
		header1 := "value1"
		header2 := "890"
		value := "asdf"
		requestBody := clientAPI.Example{Value: &value}
		rr := testutil.NewRequest().Post("/with-headers").WithHeader("header1", header1).WithHeader("header2", header2).WithJsonBody(requestBody).GoWithHTTPHandler(t, handler).Recorder
		assert.Equal(t, http.StatusOK, rr.Code)
		assert.True(t, strings.HasPrefix(rr.Header().Get("Content-Type"), "application/json"))
		var responseBody clientAPI.Example
		err := json.NewDecoder(rr.Body).Decode(&responseBody)
		assert.NoError(t, err)
		assert.Equal(t, requestBody, responseBody)
		assert.Equal(t, header1, rr.Header().Get("header1"))
		assert.Equal(t, header2, rr.Header().Get("header2"))
	})
	t.Run("NoContentHeadersOmitUnset", func(t *testing.T) {
		rr := testutil.NewRequest().Post("/no-content-headers").GoWithHTTPHandler(t, handler).Recorder
		assert.Equal(t, http.StatusNoContent, rr.Code)
		assert.Empty(t, rr.Header().Values("optional-header"), "optional-header should be omitted when the response field is nil")
		assert.Empty(t, rr.Header().Values("nullable-header"), "nullable-header should be omitted when the response field is unspecified")
	})
	t.Run("UnspecifiedContentType", func(t *testing.T) {
		data := []byte("image data")
		contentType := "image/jpeg"
		rr := testutil.NewRequest().Post("/unspecified-content-type").WithContentType(contentType).WithBody(data).GoWithHTTPHandler(t, handler).Recorder
		assert.Equal(t, http.StatusOK, rr.Code)
		assert.Equal(t, contentType, rr.Header().Get("Content-Type"))
		assert.Equal(t, data, rr.Body.Bytes())
	})
	t.Run("ReusableResponses", func(t *testing.T) {
		value := "jkl;"
		requestBody := clientAPI.Example{Value: &value}
		rr := testutil.NewRequest().Post("/reusable-responses").WithJsonBody(requestBody).GoWithHTTPHandler(t, handler).Recorder
		assert.Equal(t, http.StatusOK, rr.Code)
		assert.True(t, strings.HasPrefix(rr.Header().Get("Content-Type"), "application/json"))
		var responseBody clientAPI.Example
		err := json.NewDecoder(rr.Body).Decode(&responseBody)
		assert.NoError(t, err)
		assert.Equal(t, requestBody, responseBody)
	})
	t.Run("ReusableURLEncodedResponse", func(t *testing.T) {
		// The operation embeds the reusable form envelope, which must be
		// encoded itself rather than as a field of the operation's struct.
		value := "zxcv"
		requestBody := clientAPI.Example{Value: &value}
		requestBodyEncoded, err := runtime.MarshalForm(&requestBody, nil)
		assert.NoError(t, err)
		rr := testutil.NewRequest().Post("/reusable-urlencoded-response").WithContentType("application/x-www-form-urlencoded").WithBody([]byte(requestBodyEncoded.Encode())).GoWithHTTPHandler(t, handler).Recorder
		assert.Equal(t, http.StatusOK, rr.Code)
		assert.Equal(t, "application/x-www-form-urlencoded", rr.Header().Get("Content-Type"))
		assert.Equal(t, "value=zxcv", rr.Body.String())
	})
	t.Run("UnionResponses", func(t *testing.T) {
		value := "union"
		requestBody := clientAPI.Example{Value: &value}
		rr := testutil.NewRequest().Post("/with-union").WithJsonBody(requestBody).GoWithHTTPHandler(t, handler).Recorder
		assert.Equal(t, http.StatusOK, rr.Code)
		assert.True(t, strings.HasPrefix(rr.Header().Get("Content-Type"), "application/json"))
		var responseBody clientAPI.Example
		err := json.NewDecoder(rr.Body).Decode(&responseBody)
		assert.NoError(t, err)
		assert.Equal(t, requestBody, responseBody)
	})
}
