package jsonwildcard

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/adaptor"
	"github.com/kataras/iris/v12"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/oapi-codegen/oapi-codegen/v2/internal/test/servers/strict/json_wildcard/common"
	fiberAPI "github.com/oapi-codegen/oapi-codegen/v2/internal/test/servers/strict/json_wildcard/fiber"
	irisAPI "github.com/oapi-codegen/oapi-codegen/v2/internal/test/servers/strict/json_wildcard/iris"
	"github.com/oapi-codegen/oapi-codegen/v2/internal/test/servers/strict/json_wildcard/stdhttp"
	"github.com/oapi-codegen/testutil"
)

const (
	documentType = "application/hal+json"
	schemaType   = "application/vnd.example+json"
	timeType     = "application/vnd.acme.time"
)

func document() common.Document {
	d := common.Document{Name: "example"}
	d.Set("extra", true)
	return d
}

func timestamp() time.Time {
	return time.Date(2026, 4, 1, 12, 0, 0, 0, time.UTC)
}

func TestWildcardJSON(t *testing.T) {
	for _, server := range []struct {
		name     string
		handler  func(string) http.Handler
		fallback string
	}{
		{"stdhttp", func(contentType string) http.Handler {
			return stdhttp.Handler(stdhttp.NewStrictHandler(stdServer{contentType}, nil))
		}, ""},
		{"fiber", func(contentType string) http.Handler {
			app := fiber.New()
			fiberAPI.RegisterHandlers(app, fiberAPI.NewStrictHandler(fiberServer{contentType}, nil))
			return adaptor.FiberApp(app)
		}, "application/json"},
		{"iris", func(contentType string) http.Handler {
			app := iris.New()
			irisAPI.RegisterHandlers(app, irisAPI.NewStrictHandler(irisServer{contentType}, nil))
			return app
		}, "application/json; charset=utf-8"},
	} {
		t.Run(server.name, func(t *testing.T) {
			for _, tt := range []struct {
				name, path, contentType, wantType, wantBody string
			}{
				{"inline", "/document", documentType, documentType, `{"name":"example"}`},
				{"schema", "/document", schemaType, schemaType, `{"name":"example","extra":true}`},
				{"custom JSON", "/document", timeType, timeType, `"2026-04-01T12:00:00Z"`},
				{"local response", "/local", documentType, documentType, `{"name":"example","extra":true}`},
				{"external response", "/external", documentType, documentType, `{"name":"example","extra":true}`},
				{"empty content type", "/document", "", server.fallback, `{"name":"example"}`},
			} {
				t.Run(tt.name, func(t *testing.T) {
					rr := testutil.NewRequest().Get(tt.path).GoWithHTTPHandler(t, server.handler(tt.contentType)).Recorder
					require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
					assert.Equal(t, tt.wantType, rr.Header().Get("Content-Type"))
					assert.JSONEq(t, tt.wantBody, rr.Body.String())
				})
			}
		})
	}
}

type stdServer struct{ contentType string }

func (s stdServer) GetDocument(context.Context, stdhttp.GetDocumentRequestObject) (stdhttp.GetDocumentResponseObject, error) {
	switch s.contentType {
	case schemaType:
		return stdhttp.GetDocument200ApplicationVndWildcardPlusJSONResponse{Body: document(), ContentType: s.contentType}, nil
	case timeType:
		return stdhttp.GetDocument200VendorResponse{Body: timestamp(), ContentType: s.contentType}, nil
	default:
		r := stdhttp.GetDocument200ApplicationWildcardPlusJSONResponse{ContentType: s.contentType}
		r.Body.Name = "example"
		return r, nil
	}
}

func (s stdServer) GetLocal(context.Context, stdhttp.GetLocalRequestObject) (stdhttp.GetLocalResponseObject, error) {
	var r stdhttp.GetLocal200ApplicationWildcardPlusJSONResponse
	r.Body, r.ContentType = document(), s.contentType
	return r, nil
}

func (s stdServer) GetExternal(context.Context, stdhttp.GetExternalRequestObject) (stdhttp.GetExternalResponseObject, error) {
	var r stdhttp.GetExternal200ApplicationWildcardPlusJSONResponse
	r.Body, r.ContentType = document(), s.contentType
	return r, nil
}

type fiberServer struct{ contentType string }

func (s fiberServer) GetDocument(context.Context, fiberAPI.GetDocumentRequestObject) (fiberAPI.GetDocumentResponseObject, error) {
	switch s.contentType {
	case schemaType:
		return fiberAPI.GetDocument200ApplicationVndWildcardPlusJSONResponse{Body: document(), ContentType: s.contentType}, nil
	case timeType:
		return fiberAPI.GetDocument200VendorResponse{Body: timestamp(), ContentType: s.contentType}, nil
	default:
		r := fiberAPI.GetDocument200ApplicationWildcardPlusJSONResponse{ContentType: s.contentType}
		r.Body.Name = "example"
		return r, nil
	}
}

func (s fiberServer) GetLocal(context.Context, fiberAPI.GetLocalRequestObject) (fiberAPI.GetLocalResponseObject, error) {
	var r fiberAPI.GetLocal200ApplicationWildcardPlusJSONResponse
	r.Body, r.ContentType = document(), s.contentType
	return r, nil
}

func (s fiberServer) GetExternal(context.Context, fiberAPI.GetExternalRequestObject) (fiberAPI.GetExternalResponseObject, error) {
	var r fiberAPI.GetExternal200ApplicationWildcardPlusJSONResponse
	r.Body, r.ContentType = document(), s.contentType
	return r, nil
}

type irisServer struct{ contentType string }

func (s irisServer) GetDocument(context.Context, irisAPI.GetDocumentRequestObject) (irisAPI.GetDocumentResponseObject, error) {
	switch s.contentType {
	case schemaType:
		return irisAPI.GetDocument200ApplicationVndWildcardPlusJSONResponse{Body: document(), ContentType: s.contentType}, nil
	case timeType:
		return irisAPI.GetDocument200VendorResponse{Body: timestamp(), ContentType: s.contentType}, nil
	default:
		r := irisAPI.GetDocument200ApplicationWildcardPlusJSONResponse{ContentType: s.contentType}
		r.Body.Name = "example"
		return r, nil
	}
}

func (s irisServer) GetLocal(context.Context, irisAPI.GetLocalRequestObject) (irisAPI.GetLocalResponseObject, error) {
	var r irisAPI.GetLocal200ApplicationWildcardPlusJSONResponse
	r.Body, r.ContentType = document(), s.contentType
	return r, nil
}

func (s irisServer) GetExternal(context.Context, irisAPI.GetExternalRequestObject) (irisAPI.GetExternalResponseObject, error) {
	var r irisAPI.GetExternal200ApplicationWildcardPlusJSONResponse
	r.Body, r.ContentType = document(), s.contentType
	return r, nil
}
