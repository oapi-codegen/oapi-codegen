package parametersroundtrip_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/go-chi/chi/v5"
	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/adaptor"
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
	"github.com/oapi-codegen/runtime"
)

func TestEchoParameterRoundTrip(t *testing.T) {
	var s echoparams.Server
	e := echo.New()
	echogen.RegisterHandlers(e, &s)
	testImpl(t, e, true)
	testMalformedContentPath(t, e)
}

func TestEchoV5ParameterRoundTrip(t *testing.T) {
	var s echov5params.Server
	e := echov5.New()
	echov5gen.RegisterHandlers(e, &s)
	testImpl(t, e, true)
	testMalformedContentPath(t, e)
}

func TestChiParameterRoundTrip(t *testing.T) {
	var s chiparams.Server
	r := chi.NewRouter()
	handler := chigen.HandlerFromMux(&s, r)
	testImpl(t, handler, true)
	testMalformedContentPath(t, handler)
}

func TestGinParameterRoundTrip(t *testing.T) {
	var s ginparams.Server
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	gingen.RegisterHandlers(r, &s)
	testImpl(t, r, false)
}

func TestGorillaParameterRoundTrip(t *testing.T) {
	var s gorillaparams.Server
	r := mux.NewRouter()
	handler := gorillgen.HandlerFromMux(&s, r)
	testImpl(t, handler, false)
}

func TestIrisParameterRoundTrip(t *testing.T) {
	var s irisparams.Server
	app := iris.New()
	irisgen.RegisterHandlers(app, &s)
	testImpl(t, app, false)
}

func TestFiberParameterRoundTrip(t *testing.T) {
	var s fiberparams.Server
	app := fiber.New()
	fibergen.RegisterHandlers(app, &s)
	testImpl(t, adaptor.FiberApp(app), true)
	testMalformedContentPath(t, adaptor.FiberApp(app))
}

func TestFiberV3ParameterRoundTrip(t *testing.T) {
	var s fiberv3params.Server
	app := fiberv3.New()
	fiberv3gen.RegisterHandlers(app, &s)
	testImpl(t, adaptorv3.FiberApp(app), true)
	testMalformedContentPath(t, adaptorv3.FiberApp(app))
}

func TestStdHttpParameterRoundTrip(t *testing.T) {
	// The OpenAPI spec includes a path parameter named "1param" which starts
	// with a digit. Go's stdlib ServeMux requires wildcard names to be valid
	// Go identifiers, so registering this route panics. This is a known
	// stdhttp panics because net/http.ServeMux rejects wildcard names
	// starting with a digit ("1param"). Skip until codegen sanitizes the name.
	t.Skip("stdhttp panics on path param name starting with digit (1param) — see #2306")
	var s stdhttpparams.Server
	handler := stdhttpgen.Handler(&s)
	testImpl(t, handler, true)
}

// testImpl runs the full parameter roundtrip test suite against any http.Handler.
// The generated client serializes Go values into an HTTP request, the server
// deserializes them and echoes them back as JSON, and we compare the response
// body against the original values.
func testImpl(t *testing.T, handler http.Handler, routesEncodedSlash bool) {
	t.Helper()

	server := "http://example.com"

	expectedObject := paramclient.Object{
		FirstName: "Alex",
		Role:      "admin",
	}

	expectedComplexObject := paramclient.ComplexObject{
		Object:  expectedObject,
		Id:      12345,
		IsAdmin: true,
	}

	expectedArray := []int32{3, 4, 5}

	var expectedPrimitive int32 = 5

	// doRoundTrip sends a request to the handler, asserts 200, and decodes the JSON response.
	doRoundTrip := func(t *testing.T, req *http.Request, target interface{}) {
		t.Helper()
		// The generated client produces requests via http.NewRequest which
		// leaves RequestURI empty. Some adapters (notably Fiber) need it
		// set to route correctly.
		req.RequestURI = req.URL.RequestURI()
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if !assert.Equal(t, http.StatusOK, rec.Code, "server returned %d; body: %s", rec.Code, rec.Body.String()) {
			return
		}
		if target != nil {
			require.NoError(t, json.NewDecoder(rec.Body).Decode(target), "failed to decode response body")
		}
	}

	// =========================================================================
	// Path Parameters
	// =========================================================================
	t.Run("path", func(t *testing.T) {
		t.Run("simple", func(t *testing.T) {
			t.Run("primitive", func(t *testing.T) {
				req, err := paramclient.NewGetSimplePrimitiveRequest(server, expectedPrimitive)
				require.NoError(t, err)
				var got int32
				doRoundTrip(t, req, &got)
				assert.Equal(t, expectedPrimitive, got)
			})

			t.Run("primitive explode", func(t *testing.T) {
				req, err := paramclient.NewGetSimpleExplodePrimitiveRequest(server, expectedPrimitive)
				require.NoError(t, err)
				var got int32
				doRoundTrip(t, req, &got)
				assert.Equal(t, expectedPrimitive, got)
			})

			t.Run("array noExplode", func(t *testing.T) {
				req, err := paramclient.NewGetSimpleNoExplodeArrayRequest(server, expectedArray)
				require.NoError(t, err)
				var got []int32
				doRoundTrip(t, req, &got)
				assert.Equal(t, expectedArray, got)
			})

			t.Run("array explode", func(t *testing.T) {
				req, err := paramclient.NewGetSimpleExplodeArrayRequest(server, expectedArray)
				require.NoError(t, err)
				var got []int32
				doRoundTrip(t, req, &got)
				assert.Equal(t, expectedArray, got)
			})

			t.Run("object noExplode", func(t *testing.T) {
				req, err := paramclient.NewGetSimpleNoExplodeObjectRequest(server, expectedObject)
				require.NoError(t, err)
				var got paramclient.Object
				doRoundTrip(t, req, &got)
				assert.Equal(t, expectedObject, got)
			})

			t.Run("object explode", func(t *testing.T) {
				req, err := paramclient.NewGetSimpleExplodeObjectRequest(server, expectedObject)
				require.NoError(t, err)
				var got paramclient.Object
				doRoundTrip(t, req, &got)
				assert.Equal(t, expectedObject, got)
			})
		})

		t.Run("label", func(t *testing.T) {
			t.Run("primitive", func(t *testing.T) {
				req, err := paramclient.NewGetLabelPrimitiveRequest(server, expectedPrimitive)
				require.NoError(t, err)
				var got int32
				doRoundTrip(t, req, &got)
				assert.Equal(t, expectedPrimitive, got)
			})

			t.Run("primitive explode", func(t *testing.T) {
				req, err := paramclient.NewGetLabelExplodePrimitiveRequest(server, expectedPrimitive)
				require.NoError(t, err)
				var got int32
				doRoundTrip(t, req, &got)
				assert.Equal(t, expectedPrimitive, got)
			})

			t.Run("array noExplode", func(t *testing.T) {
				req, err := paramclient.NewGetLabelNoExplodeArrayRequest(server, expectedArray)
				require.NoError(t, err)
				var got []int32
				doRoundTrip(t, req, &got)
				assert.Equal(t, expectedArray, got)
			})

			t.Run("array explode", func(t *testing.T) {
				req, err := paramclient.NewGetLabelExplodeArrayRequest(server, expectedArray)
				require.NoError(t, err)
				var got []int32
				doRoundTrip(t, req, &got)
				assert.Equal(t, expectedArray, got)
			})

			t.Run("object noExplode", func(t *testing.T) {
				req, err := paramclient.NewGetLabelNoExplodeObjectRequest(server, expectedObject)
				require.NoError(t, err)
				var got paramclient.Object
				doRoundTrip(t, req, &got)
				assert.Equal(t, expectedObject, got)
			})

			t.Run("object explode", func(t *testing.T) {
				req, err := paramclient.NewGetLabelExplodeObjectRequest(server, expectedObject)
				require.NoError(t, err)
				var got paramclient.Object
				doRoundTrip(t, req, &got)
				assert.Equal(t, expectedObject, got)
			})
		})

		t.Run("matrix", func(t *testing.T) {
			t.Run("primitive", func(t *testing.T) {
				req, err := paramclient.NewGetMatrixPrimitiveRequest(server, expectedPrimitive)
				require.NoError(t, err)
				var got int32
				doRoundTrip(t, req, &got)
				assert.Equal(t, expectedPrimitive, got)
			})

			t.Run("primitive explode", func(t *testing.T) {
				req, err := paramclient.NewGetMatrixExplodePrimitiveRequest(server, expectedPrimitive)
				require.NoError(t, err)
				var got int32
				doRoundTrip(t, req, &got)
				assert.Equal(t, expectedPrimitive, got)
			})

			t.Run("array noExplode", func(t *testing.T) {
				req, err := paramclient.NewGetMatrixNoExplodeArrayRequest(server, expectedArray)
				require.NoError(t, err)
				var got []int32
				doRoundTrip(t, req, &got)
				assert.Equal(t, expectedArray, got)
			})

			t.Run("array explode", func(t *testing.T) {
				req, err := paramclient.NewGetMatrixExplodeArrayRequest(server, expectedArray)
				require.NoError(t, err)
				var got []int32
				doRoundTrip(t, req, &got)
				assert.Equal(t, expectedArray, got)
			})

			t.Run("object noExplode", func(t *testing.T) {
				req, err := paramclient.NewGetMatrixNoExplodeObjectRequest(server, expectedObject)
				require.NoError(t, err)
				var got paramclient.Object
				doRoundTrip(t, req, &got)
				assert.Equal(t, expectedObject, got)
			})

			t.Run("object explode", func(t *testing.T) {
				req, err := paramclient.NewGetMatrixExplodeObjectRequest(server, expectedObject)
				require.NoError(t, err)
				var got paramclient.Object
				doRoundTrip(t, req, &got)
				assert.Equal(t, expectedObject, got)
			})
		})

		t.Run("string escaping", func(t *testing.T) {
			testStringEscaping(t, handler, routesEncodedSlash)
		})

		t.Run("content escaping", func(t *testing.T) {
			testContentPathEscaping(t, handler, routesEncodedSlash)
		})

		t.Run("content-based", func(t *testing.T) {
			t.Run("json complex object", func(t *testing.T) {
				req, err := paramclient.NewGetContentObjectRequest(server, expectedComplexObject)
				require.NoError(t, err)
				var got paramclient.ComplexObject
				doRoundTrip(t, req, &got)
				assert.Equal(t, expectedComplexObject, got)
			})

			t.Run("passthrough string", func(t *testing.T) {
				req, err := paramclient.NewGetPassThroughRequest(server, "hello world")
				require.NoError(t, err)
				var got string
				doRoundTrip(t, req, &got)
				assert.Equal(t, "hello world", got)
			})

			// The same parameter, declared in components and referenced.
			t.Run("passthrough string by reference", func(t *testing.T) {
				req, err := paramclient.NewGetRefPassThroughPathRequest(server, "hello world")
				require.NoError(t, err)
				var got string
				doRoundTrip(t, req, &got)
				assert.Equal(t, "hello world", got)
			})
		})
	})

	// =========================================================================
	// Query Parameters
	// =========================================================================
	t.Run("query", func(t *testing.T) {
		t.Run("content only", func(t *testing.T) {
			note := "50% & more"
			params := paramclient.GetQueryContentParams{Co: expectedComplexObject, Note: &note}
			req, err := paramclient.NewGetQueryContentRequest(server, &params)
			require.NoError(t, err)
			var got paramclient.GetQueryContentParams
			doRoundTrip(t, req, &got)
			assert.Equal(t, params, got)
		})

		t.Run("form", func(t *testing.T) {
			expectedArray2 := []int32{6, 7, 8}
			expectedObject2 := paramclient.Object{FirstName: "Marcin", Role: "annoyed_at_swagger"}
			var expectedPrimitive2 int32 = 100
			var expectedPrimitiveString = "123;456"
			var expectedN1s = "111"

			t.Run("all params at once", func(t *testing.T) {
				params := paramclient.GetQueryFormParams{
					Ea:  &expectedArray,
					A:   &expectedArray2,
					Eo:  &expectedObject,
					O:   &expectedObject2,
					Ep:  &expectedPrimitive,
					P:   &expectedPrimitive2,
					Ps:  &expectedPrimitiveString,
					Co:  &expectedComplexObject,
					N1s: &expectedN1s,
				}
				req, err := paramclient.NewGetQueryFormRequest(server, &params)
				require.NoError(t, err)
				var got paramclient.GetQueryFormParams
				doRoundTrip(t, req, &got)
				assert.EqualValues(t, params, got)
			})

			t.Run("exploded array only", func(t *testing.T) {
				params := paramclient.GetQueryFormParams{Ea: &expectedArray}
				req, err := paramclient.NewGetQueryFormRequest(server, &params)
				require.NoError(t, err)
				var got paramclient.GetQueryFormParams
				doRoundTrip(t, req, &got)
				require.NotNil(t, got.Ea)
				assert.Equal(t, expectedArray, *got.Ea)
			})

			t.Run("unexploded array only", func(t *testing.T) {
				params := paramclient.GetQueryFormParams{A: &expectedArray}
				req, err := paramclient.NewGetQueryFormRequest(server, &params)
				require.NoError(t, err)
				var got paramclient.GetQueryFormParams
				doRoundTrip(t, req, &got)
				require.NotNil(t, got.A)
				assert.Equal(t, expectedArray, *got.A)
			})

			t.Run("exploded object only", func(t *testing.T) {
				params := paramclient.GetQueryFormParams{Eo: &expectedObject}
				req, err := paramclient.NewGetQueryFormRequest(server, &params)
				require.NoError(t, err)
				var got paramclient.GetQueryFormParams
				doRoundTrip(t, req, &got)
				require.NotNil(t, got.Eo)
				assert.Equal(t, expectedObject, *got.Eo)
			})

			t.Run("unexploded object only", func(t *testing.T) {
				params := paramclient.GetQueryFormParams{O: &expectedObject}
				req, err := paramclient.NewGetQueryFormRequest(server, &params)
				require.NoError(t, err)
				var got paramclient.GetQueryFormParams
				doRoundTrip(t, req, &got)
				require.NotNil(t, got.O)
				assert.Equal(t, expectedObject, *got.O)
			})

			t.Run("primitive with semicolon", func(t *testing.T) {
				params := paramclient.GetQueryFormParams{Ps: &expectedPrimitiveString}
				req, err := paramclient.NewGetQueryFormRequest(server, &params)
				require.NoError(t, err)
				var got paramclient.GetQueryFormParams
				doRoundTrip(t, req, &got)
				require.NotNil(t, got.Ps)
				assert.Equal(t, expectedPrimitiveString, *got.Ps)
			})
		})

		t.Run("deepObject", func(t *testing.T) {
			params := paramclient.GetDeepObjectParams{DeepObj: expectedComplexObject}
			req, err := paramclient.NewGetDeepObjectRequest(server, &params)
			require.NoError(t, err)
			var got paramclient.GetDeepObjectParams
			doRoundTrip(t, req, &got)
			assert.Equal(t, expectedComplexObject, got.DeepObj)
		})

		// Regression for oapi-codegen/runtime#131: with the v2.7.0 client
		// no longer re-encoding query fragments, the runtime marshaller must
		// percent-encode reserved URI characters and non-ASCII bytes inside
		// deepObject values. Without the fix, '&' splits the value into two
		// query params (silent corruption) and non-ASCII bytes produce
		// invalid URIs that strict servers reject.
		t.Run("deepObject with unicode and reserved chars", func(t *testing.T) {
			adversarial := paramclient.ComplexObject{
				Object: paramclient.Object{
					FirstName: "filter&q=こんにちは",
					Role:      "admin role+with spaces",
				},
				Id:      12345,
				IsAdmin: true,
			}
			params := paramclient.GetDeepObjectParams{DeepObj: adversarial}
			req, err := paramclient.NewGetDeepObjectRequest(server, &params)
			require.NoError(t, err)
			var got paramclient.GetDeepObjectParams
			doRoundTrip(t, req, &got)
			assert.Equal(t, adversarial, got.DeepObj)
		})

		t.Run("spaceDelimited", func(t *testing.T) {
		})

		t.Run("pipeDelimited", func(t *testing.T) {
		})
	})

	// =========================================================================
	// Header Parameters
	// =========================================================================
	t.Run("header", func(t *testing.T) {
		expectedArray2 := []int32{6, 7, 8}
		expectedObject2 := paramclient.Object{FirstName: "Marcin", Role: "annoyed_at_swagger"}
		var expectedPrimitive2 int32 = 100
		var expectedN1s = "111"
		var expectedPassThrough = "raw header value"

		t.Run("all params at once", func(t *testing.T) {
			params := paramclient.GetHeaderParams{
				XPrimitive:           &expectedPrimitive2,
				XPrimitiveExploded:   &expectedPrimitive,
				XArrayExploded:       &expectedArray,
				XArray:               &expectedArray2,
				XObjectExploded:      &expectedObject,
				XObject:              &expectedObject2,
				XComplexObject:       &expectedComplexObject,
				XPassThrough:         &expectedPassThrough,
				N1StartingWithNumber: &expectedN1s,
			}
			req, err := paramclient.NewGetHeaderRequest(server, &params)
			require.NoError(t, err)
			var got paramclient.GetHeaderParams
			doRoundTrip(t, req, &got)
			assert.EqualValues(t, params, got)
		})

		t.Run("primitive only", func(t *testing.T) {
			params := paramclient.GetHeaderParams{XPrimitive: &expectedPrimitive}
			req, err := paramclient.NewGetHeaderRequest(server, &params)
			require.NoError(t, err)
			var got paramclient.GetHeaderParams
			doRoundTrip(t, req, &got)
			require.NotNil(t, got.XPrimitive)
			assert.Equal(t, expectedPrimitive, *got.XPrimitive)
		})

		t.Run("array only", func(t *testing.T) {
			params := paramclient.GetHeaderParams{XArray: &expectedArray}
			req, err := paramclient.NewGetHeaderRequest(server, &params)
			require.NoError(t, err)
			var got paramclient.GetHeaderParams
			doRoundTrip(t, req, &got)
			require.NotNil(t, got.XArray)
			assert.Equal(t, expectedArray, *got.XArray)
		})

		t.Run("object only", func(t *testing.T) {
			params := paramclient.GetHeaderParams{XObject: &expectedObject}
			req, err := paramclient.NewGetHeaderRequest(server, &params)
			require.NoError(t, err)
			var got paramclient.GetHeaderParams
			doRoundTrip(t, req, &got)
			require.NotNil(t, got.XObject)
			assert.Equal(t, expectedObject, *got.XObject)
		})

		// Regression: pass-through (non-JSON content) header params used to be
		// clobbered with the zero value by the wrapper templates' trailing
		// assignment, so the handler always saw "".
		t.Run("pass-through only", func(t *testing.T) {
			params := paramclient.GetHeaderParams{XPassThrough: &expectedPassThrough}
			req, err := paramclient.NewGetHeaderRequest(server, &params)
			require.NoError(t, err)
			var got paramclient.GetHeaderParams
			doRoundTrip(t, req, &got)
			require.NotNil(t, got.XPassThrough)
			assert.Equal(t, expectedPassThrough, *got.XPassThrough)
		})
	})

	// =========================================================================
	// Cookie Parameters
	// =========================================================================
	t.Run("cookie", func(t *testing.T) {
		expectedArray2 := []int32{6, 7, 8}
		expectedObject2 := paramclient.Object{FirstName: "Marcin", Role: "annoyed_at_swagger"}
		var expectedPrimitive2 int32 = 100
		var expectedN1s = "111"

		t.Run("all params at once", func(t *testing.T) {
			params := paramclient.GetCookieParams{
				P:   &expectedPrimitive2,
				Ep:  &expectedPrimitive,
				Ea:  &expectedArray,
				A:   &expectedArray2,
				Eo:  &expectedObject,
				O:   &expectedObject2,
				Co:  &expectedComplexObject,
				N1s: &expectedN1s,
			}
			req, err := paramclient.NewGetCookieRequest(server, &params)
			require.NoError(t, err)
			var got paramclient.GetCookieParams
			doRoundTrip(t, req, &got)
			assert.EqualValues(t, params, got)
		})

		t.Run("primitive only", func(t *testing.T) {
			params := paramclient.GetCookieParams{P: &expectedPrimitive}
			req, err := paramclient.NewGetCookieRequest(server, &params)
			require.NoError(t, err)
			var got paramclient.GetCookieParams
			doRoundTrip(t, req, &got)
			require.NotNil(t, got.P)
			assert.Equal(t, expectedPrimitive, *got.P)
		})

		t.Run("array only", func(t *testing.T) {
			params := paramclient.GetCookieParams{A: &expectedArray}
			req, err := paramclient.NewGetCookieRequest(server, &params)
			require.NoError(t, err)
			var got paramclient.GetCookieParams
			doRoundTrip(t, req, &got)
			require.NotNil(t, got.A)
			assert.Equal(t, expectedArray, *got.A)
		})

		t.Run("object only", func(t *testing.T) {
			params := paramclient.GetCookieParams{O: &expectedObject}
			req, err := paramclient.NewGetCookieRequest(server, &params)
			require.NoError(t, err)
			var got paramclient.GetCookieParams
			doRoundTrip(t, req, &got)
			require.NotNil(t, got.O)
			assert.Equal(t, expectedObject, *got.O)
		})
	})

	// =========================================================================
	// Referenced pass-through parameters
	// =========================================================================
	// A parameter whose content is not JSON is bound as the raw string. Each of
	// these is a $ref to components/parameters, which names a Go type for it;
	// the types file and the server are generated separately here, so they
	// have to agree on the type of each field (issue #2731).
	t.Run("pass-through by reference", func(t *testing.T) {
		note := "50% & more"
		multi := `{"firstName":"Alex"}`
		header := "raw header value"
		cookie := "raw-cookie-value"

		t.Run("all params at once", func(t *testing.T) {
			params := paramclient.GetRefPassThroughParams{
				RefNote:         &note,
				RefNoteRequired: "a=b&c",
				RefMulti:        &multi,
				XRefPassThrough: &header,
				RefCookie:       &cookie,
			}
			req, err := paramclient.NewGetRefPassThroughRequest(server, &params)
			require.NoError(t, err)
			var got paramclient.GetRefPassThroughParams
			doRoundTrip(t, req, &got)
			assert.Equal(t, params, got)
		})

		t.Run("required only", func(t *testing.T) {
			params := paramclient.GetRefPassThroughParams{RefNoteRequired: "only"}
			req, err := paramclient.NewGetRefPassThroughRequest(server, &params)
			require.NoError(t, err)
			var got paramclient.GetRefPassThroughParams
			doRoundTrip(t, req, &got)
			assert.Equal(t, params, got)
		})

		t.Run("required missing", func(t *testing.T) {
			req, err := http.NewRequest(http.MethodGet, server+"/refPassThrough?refNote=x", nil)
			require.NoError(t, err)
			req.RequestURI = req.URL.RequestURI()
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			assert.Equal(t, http.StatusBadRequest, rec.Code, "body: %s", rec.Body.String())
		})
	})

	// A JSON media type other than application/json, such as
	// application/vnd.api+json, is decoded as JSON too, into the type of the
	// parameter's schema. It used to be typed as a string, which only a JSON
	// string could be decoded into (issue #2732).
	t.Run("vendor JSON content", func(t *testing.T) {
		t.Run("path", func(t *testing.T) {
			req, err := paramclient.NewGetVendorJsonPathRequest(server, expectedComplexObject)
			require.NoError(t, err)
			var got paramclient.ComplexObject
			doRoundTrip(t, req, &got)
			assert.Equal(t, expectedComplexObject, got)
		})

		t.Run("all params at once", func(t *testing.T) {
			params := paramclient.GetVendorJsonParams{
				Vj:          &expectedComplexObject,
				VjRequired:  expectedComplexObject,
				XVendorJson: &expectedComplexObject,
				VjCookie:    &expectedComplexObject,
			}
			req, err := paramclient.NewGetVendorJsonRequest(server, &params)
			require.NoError(t, err)
			var got paramclient.GetVendorJsonParams
			doRoundTrip(t, req, &got)
			assert.Equal(t, params, got)
		})

		t.Run("required only", func(t *testing.T) {
			params := paramclient.GetVendorJsonParams{VjRequired: expectedComplexObject}
			req, err := paramclient.NewGetVendorJsonRequest(server, &params)
			require.NoError(t, err)
			var got paramclient.GetVendorJsonParams
			doRoundTrip(t, req, &got)
			assert.Equal(t, params, got)
		})

		t.Run("not JSON", func(t *testing.T) {
			req, err := http.NewRequest(http.MethodGet, server+"/vendorJson?vjRequired=notjson", nil)
			require.NoError(t, err)
			req.RequestURI = req.URL.RequestURI()
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			assert.Equal(t, http.StatusBadRequest, rec.Code, "body: %s", rec.Body.String())
		})
	})

	t.Run("JSON codec", func(t *testing.T) {
		testJSONCodec(t, handler)
	})
}

// countingCodec counts the calls that reach it.
type countingCodec struct {
	runtime.StdJSONCodec
	marshals, unmarshals int
}

func (c *countingCodec) Marshal(v any) ([]byte, error) {
	c.marshals++
	return c.StdJSONCodec.Marshal(v)
}

func (c *countingCodec) Unmarshal(data []byte, v any) error {
	c.unmarshals++
	return c.StdJSONCodec.Unmarshal(data, v)
}

// testJSONCodec verifies that JSON-valued (content: application/json)
// parameters use the codec set with runtime.SetJSONCodec in every location:
// the generated client marshals the value with it, and the generated server
// unmarshals the value with it.
func testJSONCodec(t *testing.T, handler http.Handler) {
	t.Helper()

	const server = "http://example.com"
	object := paramclient.ComplexObject{
		Object:  paramclient.Object{FirstName: "Alex", Role: "admin"},
		Id:      12345,
		IsAdmin: true,
	}

	requests := map[string]func() (*http.Request, error){
		"path": func() (*http.Request, error) {
			return paramclient.NewGetContentObjectRequest(server, object)
		},
		"query": func() (*http.Request, error) {
			return paramclient.NewGetQueryFormRequest(server, &paramclient.GetQueryFormParams{Co: &object})
		},
		"header": func() (*http.Request, error) {
			return paramclient.NewGetHeaderRequest(server, &paramclient.GetHeaderParams{XComplexObject: &object})
		},
		"cookie": func() (*http.Request, error) {
			return paramclient.NewGetCookieRequest(server, &paramclient.GetCookieParams{Co: &object})
		},
	}

	for location, newRequest := range requests {
		t.Run(location, func(t *testing.T) {
			var codec countingCodec
			runtime.SetJSONCodec(&codec)
			t.Cleanup(func() { runtime.SetJSONCodec(nil) })

			req, err := newRequest()
			require.NoError(t, err)
			assert.Equal(t, 1, codec.marshals, "client")
			assert.Zero(t, codec.unmarshals, "client")

			req.RequestURI = req.URL.RequestURI()
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			require.Equal(t, http.StatusOK, rec.Code, "body: %s", rec.Body.String())
			assert.Equal(t, 1, codec.unmarshals, "server")
		})
	}
}

// A client may percent-encode the value of a path parameter which is declared
// with content, so that it stays one path segment: any client which is not
// generated here, and a generated one whose application chooses to (issue
// #2745). Every server has to decode such a segment before it reads the value,
// whether the value is JSON or a string that is passed through.
func testContentPathEscaping(t *testing.T, handler http.Handler, routesEncodedSlash bool) {
	for _, value := range []string{"plain", "a b", "a?b", "a#b", "100%", "a%2Fb", "a/b", "50% off/sale", "emoji🎉"} {
		wantCode := http.StatusOK
		if !routesEncodedSlash && strings.Contains(value, "/") {
			wantCode = http.StatusNotFound
		}
		object := paramclient.ComplexObject{
			Object:  paramclient.Object{FirstName: value, Role: "admin"},
			Id:      12345,
			IsAdmin: true,
		}
		objectJSON, err := json.Marshal(object)
		require.NoError(t, err)

		t.Run("json/"+value, func(t *testing.T) {
			checkContentPath(t, handler, wantCode, "/contentObject/", string(objectJSON), object)
		})
		t.Run("vendor JSON/"+value, func(t *testing.T) {
			checkContentPath(t, handler, wantCode, "/vendorJson/", string(objectJSON), object)
		})
		t.Run("passthrough/"+value, func(t *testing.T) {
			checkContentPath(t, handler, wantCode, "/passThrough/", value, value)
		})
		t.Run("passthrough by reference/"+value, func(t *testing.T) {
			checkContentPath(t, handler, wantCode, "/refPassThrough/", value, value)
		})
	}

	checkJSON := func(t *testing.T, req *http.Request, want string) {
		t.Helper()
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		require.Equal(t, http.StatusOK, rec.Code, "body: %s", rec.Body.String())
		var got paramclient.ComplexObject
		require.NoError(t, json.NewDecoder(rec.Body).Decode(&got))
		assert.Equal(t, want, got.Object.FirstName)
	}
	t.Run("generated client", func(t *testing.T) {
		testClientContentPathEncoding(t, handler, routesEncodedSlash)
	})

	t.Run("raw JSON", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, `/contentObject/{"Object":{"firstName":"Alex"}}`, nil)
		checkJSON(t, req, "Alex")
	})
	t.Run("already decoded JSON", func(t *testing.T) {
		// Without commas or slashes the segment's escaping matches URL.Path's
		// default encoding, so Echo and Chi receive the decoded JSON.
		segment := url.PathEscape(`{"Object":{"firstName":"100% a%2Fb"}}`)
		req := httptest.NewRequest(http.MethodGet, "/contentObject/"+segment, nil)
		require.Empty(t, req.URL.RawPath)
		checkJSON(t, req, "100% a%2Fb")
	})
}

// The generated client writes the JSON of a content path parameter into the
// path through the runtime's PathContentEncoder, which the application sets.
// With PercentPathContentEncoder every value arrives, except that a router
// which matches routes against the decoded path answers one with a '/' in it
// with 404. With the default the client writes what it always has (issue
// #2745).
func testClientContentPathEncoding(t *testing.T, handler http.Handler, routesEncodedSlash bool) {
	object := func(firstName string) paramclient.ComplexObject {
		return paramclient.ComplexObject{
			Object:  paramclient.Object{FirstName: firstName, Role: "admin"},
			Id:      12345,
			IsAdmin: true,
		}
	}
	builders := map[string]func(string, paramclient.ComplexObject) (*http.Request, error){
		"json":        paramclient.NewGetContentObjectRequest,
		"vendor JSON": paramclient.NewGetVendorJsonPathRequest,
	}

	t.Run("percent encoder", func(t *testing.T) {
		previous := runtime.DefaultPathContentEncoder
		runtime.DefaultPathContentEncoder = runtime.PercentPathContentEncoder{}
		t.Cleanup(func() { runtime.DefaultPathContentEncoder = previous })

		for _, value := range []string{"plain", "a b", "a?b", "a#b", "100%", "a%2Fb", "a/b", "50% off/sale", "emoji🎉"} {
			wantCode := http.StatusOK
			if !routesEncodedSlash && strings.Contains(value, "/") {
				wantCode = http.StatusNotFound
			}
			for name, build := range builders {
				t.Run(name+"/"+value, func(t *testing.T) {
					req, err := build("http://example.com", object(value))
					require.NoError(t, err)
					req.RequestURI = req.URL.RequestURI()

					// Whatever the router does with it, the client has sent
					// the value as one path segment.
					assert.Equal(t, 2, strings.Count(req.URL.EscapedPath(), "/"), "URI: %s", req.RequestURI)
					assert.Empty(t, req.URL.RawQuery)
					assert.Empty(t, req.URL.Fragment)

					rec := httptest.NewRecorder()
					handler.ServeHTTP(rec, req)
					require.Equal(t, wantCode, rec.Code, "body: %s", rec.Body.String())
					if wantCode == http.StatusOK {
						var got paramclient.ComplexObject
						require.NoError(t, json.NewDecoder(rec.Body).Decode(&got))
						assert.Equal(t, object(value), got)
					}
				})
			}
		}
	})

	t.Run("default encoder", func(t *testing.T) {
		require.IsType(t, runtime.RawPathContentEncoder{}, runtime.DefaultPathContentEncoder)

		for name, build := range builders {
			t.Run(name, func(t *testing.T) {
				// The JSON goes into the path as it is, and Go encodes the
				// URL as it does any other: the ',' stays a ','.
				req, err := build("http://example.com", object("a b"))
				require.NoError(t, err)
				assert.Contains(t, req.URL.EscapedPath(), `%22firstName%22:%22a%20b%22,%22role%22:%22admin%22`)

				// A '?' in the value still starts the query.
				req, err = build("http://example.com", object("a?b"))
				require.NoError(t, err)
				assert.NotEmpty(t, req.URL.RawQuery)
			})
		}
	})
}

// checkContentPath sends serialized, percent-encoded as one path segment, to
// the operation under path, and expects the handler to have read want.
func checkContentPath[T any](t *testing.T, handler http.Handler, wantCode int, path string, serialized string, want T) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path+url.PathEscape(serialized), nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	require.Equal(t, wantCode, rec.Code, "body: %s", rec.Body.String())
	if wantCode == http.StatusOK {
		var got T
		require.NoError(t, json.NewDecoder(rec.Body).Decode(&got))
		assert.Equal(t, want, got)
	}
}

// Echo and Chi route on RawPath when present. Fiber reads the request URI.
// Supply both directly because net/http rejects bad escapes before routing.
func testMalformedContentPath(t *testing.T, handler http.Handler) {
	for _, path := range []string{`/contentObject/{"Object":{"firstName":"bad%zz"}}`, "/passThrough/bad%zz"} {
		t.Run("malformed escape"+path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.URL.Path = path
			req.URL.RawPath = path
			req.RequestURI = path
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			assert.Equal(t, http.StatusBadRequest, rec.Code, "body: %s", rec.Body.String())
		})
	}
}

// testStringEscaping verifies that string path parameter values survive the
// round trip byte-for-byte, including values containing literal percent
// signs and characters that require percent-encoding on the wire
// (issue-2455 / runtime issue-35). The client escapes the value; the
// generated wrapper must tell the runtime whether this framework's router
// delivers the raw or the decoded form, or the value gets decoded twice.
func testStringEscaping(t *testing.T, handler http.Handler, routesEncodedSlash bool) {
	t.Helper()

	roundTrip := func(t *testing.T, value string, wantCode int) {
		t.Helper()
		req, err := paramclient.NewGetSimpleStringRequest("http://example.com", value)
		require.NoError(t, err)
		req.RequestURI = req.URL.RequestURI()
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if !assert.Equal(t, wantCode, rec.Code, "server returned %d; body: %s", rec.Code, rec.Body.String()) {
			return
		}
		if wantCode != http.StatusOK {
			return
		}
		var got string
		require.NoError(t, json.NewDecoder(rec.Body).Decode(&got))
		assert.Equal(t, value, got)
	}

	for _, value := range []string{
		"plain",
		"discount%20",
		"15%off",
		"hello world",
		"a=b&c",
		"100%",
		"emoji🎉",
	} {
		t.Run(value, func(t *testing.T) {
			roundTrip(t, value, http.StatusOK)
		})
	}

	// An encoded slash (%2F on the wire) is the one escape net/url preserves
	// in RawPath, which flips RawPath-routing frameworks (echo, chi) from
	// decoded to raw delivery on the same route — the generated wrappers
	// pass ValueIsUnescaped dynamically to cover both. Frameworks that
	// route on the decoded path (gin, gorilla, iris) see %2F as a real path
	// separator and reject the request outright; pin that as a 404 so a
	// framework change shows up here.
	t.Run("id1/id2", func(t *testing.T) {
		wantCode := http.StatusOK
		if !routesEncodedSlash {
			wantCode = http.StatusNotFound
		}
		roundTrip(t, "id1/id2", wantCode)
	})

	// The cross-term of the two hard classes: a literal percent AND an
	// encoded slash in one value, so RawPath-routing frameworks take the
	// raw branch on a value that also needs percent-unescaping.
	t.Run("50% off/sale", func(t *testing.T) {
		wantCode := http.StatusOK
		if !routesEncodedSlash {
			wantCode = http.StatusNotFound
		}
		roundTrip(t, "50% off/sale", wantCode)
	})
}
