package parametersroundtrip_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/go-chi/chi/v5"
	"github.com/gofiber/fiber/v2"
	fiberv3 "github.com/gofiber/fiber/v3"
	adaptorv3 "github.com/gofiber/fiber/v3/middleware/adaptor"
	"github.com/gorilla/mux"
	"github.com/kataras/iris/v12"
	"github.com/labstack/echo/v4"
	echov5 "github.com/labstack/echo/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	chiparams "github.com/oapi-codegen/oapi-codegen/v2/internal/test/parameters/roundtrip/chi"
	chigen "github.com/oapi-codegen/oapi-codegen/v2/internal/test/parameters/roundtrip/chi/gen"
	paramclient "github.com/oapi-codegen/oapi-codegen/v2/internal/test/parameters/roundtrip/client/gen"
	echoparams "github.com/oapi-codegen/oapi-codegen/v2/internal/test/parameters/roundtrip/echo"
	echogen "github.com/oapi-codegen/oapi-codegen/v2/internal/test/parameters/roundtrip/echo/gen"
	echov5params "github.com/oapi-codegen/oapi-codegen/v2/internal/test/parameters/roundtrip/echov5"
	echov5gen "github.com/oapi-codegen/oapi-codegen/v2/internal/test/parameters/roundtrip/echov5/gen"
	fiberparams "github.com/oapi-codegen/oapi-codegen/v2/internal/test/parameters/roundtrip/fiber"
	fibergen "github.com/oapi-codegen/oapi-codegen/v2/internal/test/parameters/roundtrip/fiber/gen"
	fiberv3params "github.com/oapi-codegen/oapi-codegen/v2/internal/test/parameters/roundtrip/fiberv3"
	fiberv3gen "github.com/oapi-codegen/oapi-codegen/v2/internal/test/parameters/roundtrip/fiberv3/gen"
	ginparams "github.com/oapi-codegen/oapi-codegen/v2/internal/test/parameters/roundtrip/gin"
	gingen "github.com/oapi-codegen/oapi-codegen/v2/internal/test/parameters/roundtrip/gin/gen"
	gorillaparams "github.com/oapi-codegen/oapi-codegen/v2/internal/test/parameters/roundtrip/gorilla"
	gorillgen "github.com/oapi-codegen/oapi-codegen/v2/internal/test/parameters/roundtrip/gorilla/gen"
	irisparams "github.com/oapi-codegen/oapi-codegen/v2/internal/test/parameters/roundtrip/iris"
	irisgen "github.com/oapi-codegen/oapi-codegen/v2/internal/test/parameters/roundtrip/iris/gen"
	stdhttpparams "github.com/oapi-codegen/oapi-codegen/v2/internal/test/parameters/roundtrip/stdhttp"
	stdhttpgen "github.com/oapi-codegen/oapi-codegen/v2/internal/test/parameters/roundtrip/stdhttp/gen"
)

// From issue-994: an array sent on several header lines was rejected with
// "Expected one value". The lines of a header carry one list, the same as a
// single line with commas between its members (RFC 9110, section 5.3), so
// every server binds them all. A header parameter of any other type still
// has to arrive on exactly one line.

func TestEchoHeaderLines(t *testing.T) {
	var s echoparams.Server
	e := echo.New()
	echogen.RegisterHandlers(e, &s)
	testHeaderLines(t, e)
}

func TestEchoV5HeaderLines(t *testing.T) {
	var s echov5params.Server
	e := echov5.New()
	echov5gen.RegisterHandlers(e, &s)
	testHeaderLines(t, e)
}

func TestChiHeaderLines(t *testing.T) {
	var s chiparams.Server
	testHeaderLines(t, chigen.HandlerFromMux(&s, chi.NewRouter()))
}

func TestGinHeaderLines(t *testing.T) {
	var s ginparams.Server
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	gingen.RegisterHandlers(r, &s)
	testHeaderLines(t, r)
}

func TestGorillaHeaderLines(t *testing.T) {
	var s gorillaparams.Server
	testHeaderLines(t, gorillgen.HandlerFromMux(&s, mux.NewRouter()))
}

func TestIrisHeaderLines(t *testing.T) {
	var s irisparams.Server
	app := iris.New()
	irisgen.RegisterHandlers(app, &s)
	testHeaderLines(t, app)
}

// Fiber v2 is served through app.Test, which writes the request out as a
// client would. Its net/http adaptor copies each header line with Set, so
// only the last of several lines would reach the app.
func TestFiberHeaderLines(t *testing.T) {
	var s fiberparams.Server
	app := fiber.New()
	fibergen.RegisterHandlers(app, &s)
	testHeaderLines(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp, err := app.Test(r)
		require.NoError(t, err)
		defer func() { _ = resp.Body.Close() }()
		w.WriteHeader(resp.StatusCode)
		_, err = io.Copy(w, resp.Body)
		require.NoError(t, err)
	}))
}

func TestFiberV3HeaderLines(t *testing.T) {
	var s fiberv3params.Server
	app := fiberv3.New()
	fiberv3gen.RegisterHandlers(app, &s)
	testHeaderLines(t, adaptorv3.FiberApp(app))
}

// The full stdhttp registration panics on the digit-leading "1param" route
// (#2306), so only the route under test is registered.
func TestStdHttpHeaderLines(t *testing.T) {
	var s stdhttpparams.Server
	wrapper := stdhttpgen.ServerInterfaceWrapper{
		Handler: &s,
		ErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			http.Error(w, err.Error(), http.StatusBadRequest)
		},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /header", wrapper.GetHeader)
	testHeaderLines(t, mux)
}

// headerLine is one header line of a request: a name and a value.
type headerLine [2]string

func testHeaderLines(t *testing.T, handler http.Handler) {
	t.Helper()

	// send requests GET /header with each of the lines as a header line of
	// its own.
	send := func(t *testing.T, lines []headerLine) *httptest.ResponseRecorder {
		t.Helper()
		req, err := paramclient.NewGetHeaderRequest("http://example.com", nil)
		require.NoError(t, err)
		for _, line := range lines {
			req.Header.Add(line[0], line[1])
		}
		// Fiber's adaptor routes on RequestURI, which http.NewRequest leaves empty.
		req.RequestURI = req.URL.RequestURI()
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	t.Run("an array binds every line", func(t *testing.T) {
		for name, lines := range map[string][]headerLine{
			"one member a line":       {{"X-Array", "3"}, {"X-Array", "4"}, {"X-Array", "5"}},
			"lines that hold lists":   {{"X-Array", "3,4"}, {"X-Array", "5"}},
			"one line":                {{"X-Array", "3,4,5"}},
			"exploded, several lines": {{"X-Array-Exploded", "3"}, {"X-Array-Exploded", "4,5"}},
			// Whitespace around the commas is not part of the members (runtime
			// v1.11.1). A proxy that folds the lines into one joins them with ", ".
			"spaces after the commas": {{"X-Array", "3, 4"}, {"X-Array", "5"}},
			"one line, folded":        {{"X-Array", "3, 4, 5"}},
		} {
			t.Run(name, func(t *testing.T) {
				rec := send(t, lines)
				require.Equal(t, http.StatusOK, rec.Code, "body: %s", rec.Body.String())
				var got paramclient.GetHeaderParams
				require.NoError(t, json.NewDecoder(rec.Body).Decode(&got))
				bound := got.XArray
				if lines[0][0] == "X-Array-Exploded" {
					bound = got.XArrayExploded
				}
				require.NotNil(t, bound)
				assert.Equal(t, []int32{3, 4, 5}, *bound)
			})
		}
	})

	t.Run("a bad member on a later line is rejected", func(t *testing.T) {
		rec := send(t, []headerLine{{"X-Array", "3"}, {"X-Array", "four"}})
		assert.Equal(t, http.StatusBadRequest, rec.Code, "body: %s", rec.Body.String())
	})

	t.Run("other types take one line", func(t *testing.T) {
		for name, lines := range map[string][]headerLine{
			"primitive":    {{"X-Primitive", "5"}, {"X-Primitive", "6"}},
			"object":       {{"X-Object", "role,admin"}, {"X-Object", "firstName,Alex"}},
			"JSON content": {{"X-Complex-Object", `{"Id":1}`}, {"X-Complex-Object", `{"Id":2}`}},
			"pass-through": {{"X-Pass-Through", "a"}, {"X-Pass-Through", "b"}},
		} {
			t.Run(name, func(t *testing.T) {
				rec := send(t, lines)
				assert.Equal(t, http.StatusBadRequest, rec.Code, "body: %s", rec.Body.String())
			})
		}
	})
}
