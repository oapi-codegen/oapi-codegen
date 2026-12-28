package jsonpatchprefix

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type recordingServer struct {
	got *PostThingRequestObject
}

func (s *recordingServer) PostThing(_ context.Context, request PostThingRequestObject) (PostThingResponseObject, error) {
	s.got = &request
	return PostThing204Response{}, nil
}

func postWithContentType(t *testing.T, contentType, body string) (*recordingServer, int) {
	t.Helper()
	srv := &recordingServer{}
	h := Handler(NewStrictHandler(srv, nil))
	req := httptest.NewRequest(http.MethodPost, "/thing", strings.NewReader(body))
	req.Header.Set("Content-Type", contentType)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return srv, rec.Code
}

// Before the fix, a JSON Patch request matched the application/json branch
// (a bare prefix check), tried to decode an array into an object, and failed
// with 400 before the handler ran.
func TestJSONPatchRequestRoutesToPatchBody(t *testing.T) {
	srv, code := postWithContentType(t, "application/json-patch+json", `[{"op":"add","path":"/a","value":1}]`)
	if code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", code, http.StatusNoContent)
	}
	if srv.got == nil {
		t.Fatal("handler was not called")
	}
	if srv.got.JSONBody != nil {
		t.Errorf("JSONBody set for application/json-patch+json request")
	}
	if srv.got.ApplicationJSONPatchPlusJSONBody == nil {
		t.Errorf("ApplicationJSONPatchPlusJSONBody not set for application/json-patch+json request")
	}
}

func TestJSONRequestRoutesToJSONBody(t *testing.T) {
	for _, ct := range []string{"application/json", "application/json; charset=utf-8"} {
		srv, code := postWithContentType(t, ct, `{"name":"x"}`)
		if code != http.StatusNoContent {
			t.Fatalf("%s: status = %d, want %d", ct, code, http.StatusNoContent)
		}
		if srv.got == nil || srv.got.JSONBody == nil {
			t.Errorf("%s: JSONBody not set", ct)
		}
		if srv.got != nil && srv.got.ApplicationJSONPatchPlusJSONBody != nil {
			t.Errorf("%s: ApplicationJSONPatchPlusJSONBody set", ct)
		}
	}
}
