package serversstrictrequestmediatypes

import (
	"context"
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

	chiAPI "github.com/oapi-codegen/oapi-codegen/v2/internal/test/servers/strict/request_media_types/chi"
	echoAPI "github.com/oapi-codegen/oapi-codegen/v2/internal/test/servers/strict/request_media_types/echo"
	echo5API "github.com/oapi-codegen/oapi-codegen/v2/internal/test/servers/strict/request_media_types/echo5"
	fiberAPI "github.com/oapi-codegen/oapi-codegen/v2/internal/test/servers/strict/request_media_types/fiber"
	fiberv3API "github.com/oapi-codegen/oapi-codegen/v2/internal/test/servers/strict/request_media_types/fiberv3"
	ginAPI "github.com/oapi-codegen/oapi-codegen/v2/internal/test/servers/strict/request_media_types/gin"
	gorillaAPI "github.com/oapi-codegen/oapi-codegen/v2/internal/test/servers/strict/request_media_types/gorilla"
	irisAPI "github.com/oapi-codegen/oapi-codegen/v2/internal/test/servers/strict/request_media_types/iris"
)

// server answers with the field of the request object which holds the body,
// as the Server of each package below this one does.
type server struct{}

func (server) PostDocument(_ context.Context, request PostDocumentRequestObject) (PostDocumentResponseObject, error) {
	field := "none"
	set := func(name string) {
		if field != "none" {
			name = field + " and " + name
		}
		field = name
	}
	if request.JSONBody != nil {
		set("JSONBody")
	}
	if request.ApplicationJSONPatchPlusJSONBody != nil {
		set("ApplicationJSONPatchPlusJSONBody")
	}
	if request.ApplicationJSONVersion2Body != nil {
		set("ApplicationJSONVersion2Body")
	}
	if request.TextBody != nil {
		set("TextBody")
	}
	if request.Body != nil {
		set("Body")
	}
	return PostDocument200TextResponse(field), nil
}

const (
	document  = `{"title":"a"}`
	jsonPatch = `[{"op":"replace","path":"/title","value":"b"}]`
)

// jsonPatchRequests are the requests of issue 2765, which the strict servers
// took for application/json, the start of their media type.
var jsonPatchRequests = []string{
	"application/json-patch+json",
	"application/json-patch+json; charset=utf-8",
}

// requests are in the media types spec.yaml declares for the request body,
// and want is the field of the request object each belongs in.
var requests = []struct {
	contentType string
	body        string
	want        string
}{
	{"application/json", document, "JSONBody"},
	{"application/json; charset=utf-8", document, "JSONBody"},
	{jsonPatchRequests[0], jsonPatch, "ApplicationJSONPatchPlusJSONBody"},
	{jsonPatchRequests[1], jsonPatch, "ApplicationJSONPatchPlusJSONBody"},

	// The media type declared with a parameter is for the requests which
	// have it, wherever it is among their parameters and however it is
	// written. A request with another value is for application/json.
	{"application/json; version=2", document, "ApplicationJSONVersion2Body"},
	{`application/json;charset=utf-8;version="2"`, document, "ApplicationJSONVersion2Body"},
	{"application/json; version=3", document, "JSONBody"},

	// The name of a media type is in any case: in the request, and in the
	// specification, which declares Text/CSV.
	{"text/plain", "a", "TextBody"},
	{"TEXT/PLAIN; charset=utf-8", "a", "TextBody"},
	{"text/csv", "a", "Body"},
	{"Text/CSV; header=present", "a", "Body"},

	// These are for no declared media type, though their names start with
	// one. The handler is called without a body, as for any other.
	{"text/csv-schema", "a", "none"},
	{"text/plain-text", "a", "none"},
}

func postDocument(handler http.Handler, contentType, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/documents", strings.NewReader(body))
	req.Header.Set("Content-Type", contentType)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

// plusJSONBinderV4 is an Echo binder which decodes the media types with a
// +json suffix, after docs/echo-server.md. Echo's own decodes
// application/json alone.
type plusJSONBinderV4 struct{ echov4.DefaultBinder }

func (b *plusJSONBinderV4) Bind(i any, c echov4.Context) error {
	mediaType, _, _ := strings.Cut(c.Request().Header.Get(echov4.HeaderContentType), ";")
	if !strings.HasSuffix(strings.TrimSpace(mediaType), "+json") {
		return b.BindBody(c, i)
	}
	if err := c.Echo().JSONSerializer.Deserialize(c, i); err != nil {
		return echov4.NewHTTPError(http.StatusBadRequest, err.Error()).SetInternal(err)
	}
	return nil
}

// plusJSONBinderV5 is the same for Echo v5, after docs/echo5-server.md.
type plusJSONBinderV5 struct{}

func (plusJSONBinderV5) Bind(c *echov5.Context, target any) error {
	mediaType, _, _ := strings.Cut(c.Request().Header.Get(echov5.HeaderContentType), ";")
	if !strings.HasSuffix(strings.TrimSpace(mediaType), "+json") {
		return echov5.BindBody(c, target)
	}
	return c.Echo().JSONSerializer.Deserialize(c, target)
}

// From issue-2765: a request gets the request body declared for the media
// type it names, on every strict server.
func TestRequestBodyByMediaTypeOnEveryServer(t *testing.T) {
	gin.SetMode(gin.ReleaseMode)
	ginRouter := gin.New()
	ginAPI.RegisterHandlers(ginRouter, ginAPI.NewStrictHandler(ginAPI.Server{}, nil))
	irisApp := iris.New()
	irisAPI.RegisterHandlers(irisApp, irisAPI.NewStrictHandler(irisAPI.Server{}, nil))
	require.NoError(t, irisApp.Build())
	fiberApp := fiberv2.New()
	fiberAPI.RegisterHandlers(fiberApp, fiberAPI.NewStrictHandler(fiberAPI.Server{}, nil))
	fiberV3App := fiberv3.New()
	fiberv3API.RegisterHandlers(fiberV3App, fiberv3API.NewStrictHandler(fiberv3API.Server{}, nil))

	// Echo's binder decodes no JSON media type but application/json, so
	// these have one which decodes JSON Patch. TestEchoBinderRefusesJSONPatch
	// is about Echo's own.
	echoApp := echov4.New()
	echoApp.Binder = &plusJSONBinderV4{}
	echoAPI.RegisterHandlers(echoApp, echoAPI.NewStrictHandler(echoAPI.Server{}, nil))
	echo5App := echov5.New()
	echo5App.Binder = plusJSONBinderV5{}
	echo5API.RegisterHandlers(echo5App, echo5API.NewStrictHandler(echo5API.Server{}, nil))

	for name, handler := range map[string]http.Handler{
		"net/http": Handler(NewStrictHandler(server{}, nil)),
		"chi":      chiAPI.HandlerFromMux(chiAPI.NewStrictHandler(chiAPI.Server{}, nil), chi.NewRouter()),
		"gorilla":  gorillaAPI.HandlerFromMux(gorillaAPI.NewStrictHandler(gorillaAPI.Server{}, nil), mux.NewRouter()),
		"gin":      ginRouter,
		"iris":     irisApp,
		"fiber":    fiberv2adaptor.FiberApp(fiberApp),
		"fiber v3": fiberv3adaptor.FiberApp(fiberV3App),
		"echo":     echoApp,
		"echo v5":  echo5App,
	} {
		t.Run(name, func(t *testing.T) {
			for _, request := range requests {
				rec := postDocument(handler, request.contentType, request.body)
				require.Equal(t, http.StatusOK, rec.Code, "%s: %s", request.contentType, rec.Body.String())
				assert.Equal(t, request.want, rec.Body.String(), request.contentType)
			}
		})
	}
}

// From issue-2765: Echo's own binder refuses a JSON Patch request, as it does
// every JSON media type but application/json. The strict server used to hand
// it the request for the application/json body, which it refused without a
// word about the media type. Now the refusal is of the JSON Patch body, and
// says what the server needs to take it.
func TestEchoBinderRefusesJSONPatch(t *testing.T) {
	echoApp := echov4.New()
	echoAPI.RegisterHandlers(echoApp, echoAPI.NewStrictHandler(echoAPI.Server{}, nil))
	echo5App := echov5.New()
	echo5API.RegisterHandlers(echo5App, echo5API.NewStrictHandler(echo5API.Server{}, nil))

	for name, handler := range map[string]http.Handler{
		"echo":    echoApp,
		"echo v5": echo5App,
	} {
		t.Run(name, func(t *testing.T) {
			for _, contentType := range jsonPatchRequests {
				rec := postDocument(handler, contentType, jsonPatch)
				require.Equal(t, http.StatusUnsupportedMediaType, rec.Code, rec.Body.String())
				assert.JSONEq(t, `{"message":"Echo's binder does not decode the request's Content-Type \"`+contentType+`\"; the server needs an echo.Binder that decodes it to accept the application/json-patch+json body this operation declares"}`, rec.Body.String())
			}

			// The other requests need no binder but Echo's own.
			for _, request := range requests {
				if request.want == "ApplicationJSONPatchPlusJSONBody" {
					continue
				}
				rec := postDocument(handler, request.contentType, request.body)
				require.Equal(t, http.StatusOK, rec.Code, "%s: %s", request.contentType, rec.Body.String())
				assert.Equal(t, request.want, rec.Body.String(), request.contentType)
			}
		})
	}
}
