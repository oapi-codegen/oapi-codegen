package serversstrictmultipartwildcard

import (
	"context"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
)

type contentTypeStrictServer struct {
	strictServer
	wildcardContentType    string
	fixedStatusContentType string
}

func (s contentTypeStrictServer) GetWildcardMultipart(context.Context, GetWildcardMultipartRequestObject) (GetWildcardMultipartResponseObject, error) {
	return GetWildcardMultipartdefaultMultipartResponse{
		Body:        writeJSONPart,
		StatusCode:  200,
		ContentType: s.wildcardContentType,
	}, nil
}

func (s contentTypeStrictServer) GetWildcardMultipartFixedStatus(context.Context, GetWildcardMultipartFixedStatusRequestObject) (GetWildcardMultipartFixedStatusResponseObject, error) {
	return GetWildcardMultipartFixedStatus200MultipartResponse{
		Body:        writeJSONPart,
		ContentType: s.fixedStatusContentType,
	}, nil
}

func TestStrictMultipartContentType(t *testing.T) {
	handler := Handler(NewStrictHandler(strictServer{}, nil))

	tests := []struct {
		name          string
		path          string
		wantMediaType string
	}{
		{name: "wildcard default status uses handler ContentType", path: "/wildcard", wantMediaType: "multipart/baz"},
		{name: "wildcard fixed status keeps a concrete multipart type", path: "/wildcard-fixed-status", wantMediaType: "multipart/baz"},
		{name: "fixed multipart/form-data", path: "/form-data", wantMediaType: "multipart/form-data"},
		{name: "fixed multipart/mixed", path: "/mixed", wantMediaType: "multipart/mixed"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertMultipartResponse(t, handler, tt.path, tt.wantMediaType, nil)
		})
	}
}

func TestStrictMultipartWildcardContentTypeFallbacks(t *testing.T) {
	tests := []struct {
		name          string
		contentType   string
		wantMediaType string
		wantParams    map[string]string
	}{
		{
			name:          "empty ContentType falls back to the spec media type",
			contentType:   "",
			wantMediaType: "multipart/*",
		},
		{
			name:          "parameterized ContentType keeps media-type parameters",
			contentType:   `multipart/related; type="application/json"`,
			wantMediaType: "multipart/related",
			wantParams:    map[string]string{"type": "application/json"},
		},
		{
			name:          "invalid ContentType falls back to the spec media type",
			contentType:   `multipart/related; type="application/json`,
			wantMediaType: "multipart/*",
		},
	}

	paths := []string{"/wildcard", "/wildcard-fixed-status"}
	for _, tt := range tests {
		for _, path := range paths {
			t.Run(tt.name+" "+path, func(t *testing.T) {
				handler := Handler(NewStrictHandler(contentTypeStrictServer{
					wildcardContentType:    tt.contentType,
					fixedStatusContentType: tt.contentType,
				}, nil))
				assertMultipartResponse(t, handler, path, tt.wantMediaType, tt.wantParams)
			})
		}
	}
}

func assertMultipartResponse(t *testing.T, handler http.Handler, path, wantMediaType string, wantParams map[string]string) {
	t.Helper()

	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusOK)
	}

	rawContentType := w.Header().Get("Content-Type")
	mediaType, params, err := mime.ParseMediaType(rawContentType)
	if err != nil {
		t.Fatalf("parse Content-Type %q: %v", rawContentType, err)
	}
	if mediaType != wantMediaType {
		t.Errorf("media type = %q, want %q (raw Content-Type %q)", mediaType, wantMediaType, rawContentType)
	}
	if params["boundary"] == "" {
		t.Fatalf("missing multipart boundary in Content-Type %q", rawContentType)
	}
	for key, want := range wantParams {
		if params[key] != want {
			t.Errorf("Content-Type parameter %q = %q, want %q (raw Content-Type %q)", key, params[key], want, rawContentType)
		}
	}

	reader := multipart.NewReader(w.Body, params["boundary"])
	part, err := reader.NextPart()
	if err != nil {
		t.Fatalf("read first part: %v", err)
	}
	body, err := io.ReadAll(part)
	if err != nil {
		t.Fatalf("read part body: %v", err)
	}
	if string(body) != `{"ok":true}` {
		t.Errorf("part body = %q, want %q", body, `{"ok":true}`)
	}
	if _, err := reader.NextPart(); err != io.EOF {
		t.Errorf("expected a single part, next error = %v", err)
	}
}
