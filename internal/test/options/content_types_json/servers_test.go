package optionscontenttypesjson

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/go-chi/chi/v5"
	fiberv2 "github.com/gofiber/fiber/v2"
	fiberv2adaptor "github.com/gofiber/fiber/v2/middleware/adaptor"
	fiberv3 "github.com/gofiber/fiber/v3"
	fiberv3adaptor "github.com/gofiber/fiber/v3/middleware/adaptor"
	"github.com/gorilla/mux"
	"github.com/kataras/iris/v12"
	echov4 "github.com/labstack/echo/v4"
	echov5 "github.com/labstack/echo/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	chiAPI "github.com/oapi-codegen/oapi-codegen/v2/internal/test/options/content_types_json/chi"
	echoAPI "github.com/oapi-codegen/oapi-codegen/v2/internal/test/options/content_types_json/echo"
	echo5API "github.com/oapi-codegen/oapi-codegen/v2/internal/test/options/content_types_json/echo5"
	fiberAPI "github.com/oapi-codegen/oapi-codegen/v2/internal/test/options/content_types_json/fiber"
	fiberv3API "github.com/oapi-codegen/oapi-codegen/v2/internal/test/options/content_types_json/fiberv3"
	ginAPI "github.com/oapi-codegen/oapi-codegen/v2/internal/test/options/content_types_json/gin"
	gorillaAPI "github.com/oapi-codegen/oapi-codegen/v2/internal/test/options/content_types_json/gorilla"
	irisAPI "github.com/oapi-codegen/oapi-codegen/v2/internal/test/options/content_types_json/iris"
)

const thingMediaType = "application/x-thing"

// postThing sends the request of spec.yaml: a body, a query parameter and a
// header parameter, all in application/x-thing.
func postThing(handler http.Handler, contentType, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, `/things?filter={"name":"filter"}`, strings.NewReader(body))
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("X-Trace", `{"name":"trace"}`)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

// thingBinderV4 is an Echo binder which decodes application/x-thing as JSON,
// after docs/echo-server.md.
type thingBinderV4 struct{ echov4.DefaultBinder }

func (b *thingBinderV4) Bind(i any, c echov4.Context) error {
	mediaType, _, _ := strings.Cut(c.Request().Header.Get(echov4.HeaderContentType), ";")
	if strings.TrimSpace(mediaType) != thingMediaType {
		return b.BindBody(c, i)
	}
	if err := c.Echo().JSONSerializer.Deserialize(c, i); err != nil {
		return echov4.NewHTTPError(http.StatusBadRequest, err.Error()).SetInternal(err)
	}
	return nil
}

// thingBinderV5 is the same for Echo v5, after docs/echo5-server.md.
type thingBinderV5 struct{}

func (thingBinderV5) Bind(c *echov5.Context, target any) error {
	mediaType, _, _ := strings.Cut(c.Request().Header.Get(echov5.HeaderContentType), ";")
	if strings.TrimSpace(mediaType) != thingMediaType {
		return echov5.BindBody(c, target)
	}
	return c.Echo().JSONSerializer.Deserialize(c, target)
}

// thingBinderFiberV3 is a Fiber v3 custom binder for application/x-thing,
// after docs/fiber-v3-server.md.
type thingBinderFiberV3 struct{}

func (thingBinderFiberV3) Name() string        { return "x-thing" }
func (thingBinderFiberV3) MIMETypes() []string { return []string{thingMediaType} }
func (thingBinderFiberV3) Parse(c fiberv3.Ctx, out any) error {
	return c.App().Config().JSONDecoder(c.Body(), out)
}

// From issue-2744: application/x-thing is JSON because the configuration lists
// it under a key with the +json marker, so every strict server takes a typed
// request body for it. Whether a request in that media type is decoded is up to the
// router's binder, where the router has one.
func TestRequestBodyOnEveryServer(t *testing.T) {
	const (
		body = `{"name":"body"}`
		want = `{"body":{"name":"body"},"filter":{"name":"filter"},"trace":{"name":"trace"}}`
	)

	// These decode a JSON body whatever its Content-Type says.
	gin.SetMode(gin.ReleaseMode)
	ginRouter := gin.New()
	ginAPI.RegisterHandlers(ginRouter, ginAPI.NewStrictHandler(ginAPI.Server{}, nil))
	irisApp := iris.New()
	irisAPI.RegisterHandlers(irisApp, irisAPI.NewStrictHandler(irisAPI.Server{}, nil))
	require.NoError(t, irisApp.Build())

	for name, handler := range map[string]http.Handler{
		"chi":      chiAPI.HandlerFromMux(chiAPI.NewStrictHandler(chiAPI.Server{}, nil), chi.NewRouter()),
		"gorilla":  gorillaAPI.HandlerFromMux(gorillaAPI.NewStrictHandler(gorillaAPI.Server{}, nil), mux.NewRouter()),
		"net/http": Handler(NewStrictHandler(&server{}, nil)),
		"gin":      ginRouter,
		"iris":     irisApp,
	} {
		t.Run(name, func(t *testing.T) {
			rec := postThing(handler, thingMediaType, body)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			assert.JSONEq(t, want, rec.Body.String())
			assert.Equal(t, thingMediaType, rec.Header().Get("Content-Type"))

			rec = postThing(handler, thingMediaType, "not json")
			assert.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())

			// application/x-widget is JSON by the +json marker on its key,
			// and shares the request body with application/json.
			for _, mediaType := range []string{"application/x-widget", "application/json"} {
				req := httptest.NewRequest(http.MethodPut, "/widgets", strings.NewReader(`{"name":"widget"}`))
				req.Header.Set("Content-Type", mediaType)
				rec = httptest.NewRecorder()
				handler.ServeHTTP(rec, req)
				require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
				assert.JSONEq(t, `{"name":"widget"}`, rec.Body.String())
				wantType := mediaType
				if name == "iris" && mediaType == "application/json" {
					// Iris adds the application's charset to
					// application/json itself. Sending the other JSON media
					// types as declared leaves that as it was.
					wantType = "application/json; charset=utf-8"
				}
				assert.Equal(t, wantType, rec.Header().Get("Content-Type"))
			}
		})
	}

	// Echo's binder decodes application/json alone. The strict server leaves
	// the body to it, and says why the request was refused.
	t.Run("echo", func(t *testing.T) {
		e := echov4.New()
		echoAPI.RegisterHandlers(e, echoAPI.NewStrictHandler(echoAPI.Server{}, nil))

		rec := postThing(e, thingMediaType, body)
		require.Equal(t, http.StatusUnsupportedMediaType, rec.Code, rec.Body.String())
		assert.JSONEq(t, `{"message":"Echo's binder does not decode the request's Content-Type \"application/x-thing\"; the server needs an echo.Binder that decodes it to accept the application/x-thing body this operation declares"}`, rec.Body.String())

		// It decodes JSON which is sent as application/json, as before.
		rec = postThing(e, "application/json", body)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.JSONEq(t, want, rec.Body.String())
	})
	t.Run("echo with a binder for it", func(t *testing.T) {
		e := echov4.New()
		e.Binder = &thingBinderV4{}
		echoAPI.RegisterHandlers(e, echoAPI.NewStrictHandler(echoAPI.Server{}, nil))

		rec := postThing(e, thingMediaType, body)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.JSONEq(t, want, rec.Body.String())
		assert.Equal(t, thingMediaType, rec.Header().Get("Content-Type"))
	})
	t.Run("echo v5", func(t *testing.T) {
		e := echov5.New()
		echo5API.RegisterHandlers(e, echo5API.NewStrictHandler(echo5API.Server{}, nil))

		rec := postThing(e, thingMediaType, body)
		require.Equal(t, http.StatusUnsupportedMediaType, rec.Code, rec.Body.String())
		assert.JSONEq(t, `{"message":"Echo's binder does not decode the request's Content-Type \"application/x-thing\"; the server needs an echo.Binder that decodes it to accept the application/x-thing body this operation declares"}`, rec.Body.String())

		rec = postThing(e, "application/json", body)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.JSONEq(t, want, rec.Body.String())
	})
	t.Run("echo v5 with a binder for it", func(t *testing.T) {
		e := echov5.New()
		e.Binder = thingBinderV5{}
		echo5API.RegisterHandlers(e, echo5API.NewStrictHandler(echo5API.Server{}, nil))

		rec := postThing(e, thingMediaType, body)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.JSONEq(t, want, rec.Body.String())
		assert.Equal(t, thingMediaType, rec.Header().Get("Content-Type"))
	})

	// Fiber's binders decode application/json and the +json media types.
	// Fiber v2 has no way to teach BodyParser another.
	t.Run("fiber", func(t *testing.T) {
		app := fiberv2.New()
		fiberAPI.RegisterHandlers(app, fiberAPI.NewStrictHandler(fiberAPI.Server{}, nil))
		handler := fiberv2adaptor.FiberApp(app)

		rec := postThing(handler, thingMediaType, body)
		require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
		assert.Equal(t, `Fiber's BodyParser does not decode the request's Content-Type "application/x-thing", so the application/x-thing body this operation declares cannot be read`, rec.Body.String())

		rec = postThing(handler, "application/json", body)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.JSONEq(t, want, rec.Body.String())
		assert.Equal(t, thingMediaType, rec.Header().Get("Content-Type"))
	})
	t.Run("fiber v3", func(t *testing.T) {
		app := fiberv3.New()
		fiberv3API.RegisterHandlers(app, fiberv3API.NewStrictHandler(fiberv3API.Server{}, nil))
		handler := fiberv3adaptor.FiberApp(app)

		rec := postThing(handler, thingMediaType, body)
		require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
		assert.Equal(t, `Fiber's binder does not decode the request's Content-Type "application/x-thing"; the server needs a custom binder registered for it to accept the application/x-thing body this operation declares`, rec.Body.String())

		rec = postThing(handler, "application/json", body)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.JSONEq(t, want, rec.Body.String())
		assert.Equal(t, thingMediaType, rec.Header().Get("Content-Type"))
	})
	t.Run("fiber v3 with a binder for it", func(t *testing.T) {
		app := fiberv3.New()
		app.RegisterCustomBinder(thingBinderFiberV3{})
		fiberv3API.RegisterHandlers(app, fiberv3API.NewStrictHandler(fiberv3API.Server{}, nil))
		handler := fiberv3adaptor.FiberApp(app)

		rec := postThing(handler, thingMediaType, body)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.JSONEq(t, want, rec.Body.String())
		assert.Equal(t, thingMediaType, rec.Header().Get("Content-Type"))

		rec = postThing(handler, thingMediaType, "not json")
		assert.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	})
}

// From issue-2764: sending the declared media type must still use the
// application's JSON encoder on both versions of Fiber.
func TestFiberResponseJSONEncoder(t *testing.T) {
	const encoded = `{"encoded":true}`
	encode := func(any) ([]byte, error) { return []byte(encoded), nil }
	v2 := fiberv2.New(fiberv2.Config{JSONEncoder: encode})
	fiberAPI.RegisterHandlers(v2, fiberAPI.NewStrictHandler(fiberAPI.Server{}, nil))
	v3 := fiberv3.New(fiberv3.Config{JSONEncoder: encode})
	fiberv3API.RegisterHandlers(v3, fiberv3API.NewStrictHandler(fiberv3API.Server{}, nil))

	for name, handler := range map[string]http.Handler{
		"fiber":    fiberv2adaptor.FiberApp(v2),
		"fiber v3": fiberv3adaptor.FiberApp(v3),
	} {
		t.Run(name, func(t *testing.T) {
			rec := postThing(handler, "application/json", `{"name":"body"}`)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			assert.Equal(t, encoded, rec.Body.String())
			assert.Equal(t, thingMediaType, rec.Header().Get("Content-Type"))
		})
	}
}
