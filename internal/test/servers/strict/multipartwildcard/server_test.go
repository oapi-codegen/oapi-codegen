package serversstrictmultipartwildcard

import (
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
)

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
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, tt.path, nil))
			if w.Code != http.StatusOK {
				t.Fatalf("status = %d, want %d", w.Code, http.StatusOK)
			}

			mediaType, params, err := mime.ParseMediaType(w.Header().Get("Content-Type"))
			if err != nil {
				t.Fatalf("parse Content-Type %q: %v", w.Header().Get("Content-Type"), err)
			}
			if mediaType != tt.wantMediaType {
				t.Errorf("media type = %q, want %q (raw Content-Type %q)", mediaType, tt.wantMediaType, w.Header().Get("Content-Type"))
			}
			if params["boundary"] == "" {
				t.Fatalf("missing multipart boundary in Content-Type %q", w.Header().Get("Content-Type"))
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
		})
	}
}
