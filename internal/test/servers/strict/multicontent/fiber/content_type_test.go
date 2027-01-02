package serversstrictmulticontentfiber

import (
	"context"
	"net/http"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/adaptor"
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
// response declared as application/json is left as Fiber sends it.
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
			want:   "application/json",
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
			want: "application/json",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			app := fiber.New()
			RegisterHandlers(app, NewStrictHandler(tt.server, nil))

			rr := testutil.NewRequest().Get(tt.path).GoWithHTTPHandler(t, adaptor.FiberApp(app)).Recorder
			require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
			assert.Equal(t, tt.want, rr.Header().Get("Content-Type"))
			assert.JSONEq(t, `{"name":"value"}`, rr.Body.String())
		})
	}
}
