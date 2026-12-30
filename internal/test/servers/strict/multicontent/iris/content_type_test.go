package serversstrictmulticontentiris

import (
	"context"
	"net/http"
	"testing"

	"github.com/kataras/iris/v12"
	iriscontext "github.com/kataras/iris/v12/context"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/oapi-codegen/testutil"
)

// contentTypeServer answers /test and /document with the responses a test
// gives it.
type contentTypeServer struct {
	StrictServerInterface

	test     TestResponseObject
	document GetDocumentResponseObject
}

func (s contentTypeServer) Test(context.Context, TestRequestObject) (TestResponseObject, error) {
	return s.test, nil
}

func (s contentTypeServer) GetDocument(context.Context, GetDocumentRequestObject) (GetDocumentResponseObject, error) {
	return s.document, nil
}

// From issue-2764: ctx.JSON sets Content-Type to application/json, so a JSON
// response declared in another media type has to have its own put back. A
// response declared as application/json is left as Iris sends it, with the application's charset.
func TestJSONResponseContentType(t *testing.T) {
	body := Test{"name": "value"}
	for _, tt := range []struct {
		name   string
		server contentTypeServer
		path   string
		want   string
	}{
		{
			name:   "application/json",
			server: contentTypeServer{test: Test200JSONResponse(body)},
			path:   "/test",
			want:   "application/json; charset=utf-8",
		},
		{
			name:   "media type with a parameter",
			server: contentTypeServer{test: Test200ApplicationJSONProfileFooResponse(body)},
			path:   "/test",
			want:   `application/json; profile="Foo"`,
		},
		{
			name: "range, with the type the handler chose",
			server: contentTypeServer{document: GetDocumentdefaultApplicationWildcardPlusJSONResponse{
				Body: body, StatusCode: http.StatusOK, ContentType: "application/hal+json",
			}},
			path: "/document",
			want: "application/hal+json",
		},
		{
			// With no type from the handler there is nothing to put back.
			name: "range, with no type from the handler",
			server: contentTypeServer{document: GetDocumentdefaultApplicationWildcardPlusJSONResponse{
				Body: body, StatusCode: http.StatusOK,
			}},
			path: "/document",
			want: "application/json; charset=utf-8",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			app := iris.New()
			RegisterHandlers(app, NewStrictHandler(tt.server, nil))

			rr := testutil.NewRequest().Get(tt.path).GoWithHTTPHandler(t, app).Recorder
			require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
			assert.Equal(t, tt.want, rr.Header().Get("Content-Type"))
			assert.JSONEq(t, `{"name":"value"}`, rr.Body.String())
		})
	}
}

// From issue-2764: the declared Content-Type is put back after ctx.JSON, so
// the response is still written by Iris, with the options it is set up with.
func TestJSONResponseIsWrittenByIris(t *testing.T) {
	options := iriscontext.DefaultJSONOptions
	iriscontext.DefaultJSONOptions = iriscontext.JSON{Indent: "  "}
	t.Cleanup(func() { iriscontext.DefaultJSONOptions = options })

	app := iris.New()
	RegisterHandlers(app, NewStrictHandler(contentTypeServer{
		test: Test200ApplicationJSONProfileFooResponse(Test{"name": "value"}),
	}, nil))

	rr := testutil.NewRequest().Get("/test").GoWithHTTPHandler(t, app).Recorder
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	assert.Equal(t, `application/json; profile="Foo"`, rr.Header().Get("Content-Type"))
	assert.Equal(t, "{\n  \"name\": \"value\"\n}\n", rr.Body.String())
}
