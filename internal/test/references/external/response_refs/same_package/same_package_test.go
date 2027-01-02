package same_package

import (
	"net/http/httptest"
	"strings"
	"testing"
)

// The self import mapping shares the envelope's unqualified Go name. With a
// same-key local response the declaration comes from the root document; its
// x-go-name changes the model name but not the envelope name (issue #2779).
func TestSamePackageResponseEnvelopeUsesComponentName(t *testing.T) {
	resp := ListThings400JSONResponse{BadRequestJSONResponse: "invalid"}
	recorder := httptest.NewRecorder()
	if err := resp.VisitListThingsResponse(recorder); err != nil {
		t.Fatal(err)
	}
	if recorder.Code != 400 || strings.TrimSpace(recorder.Body.String()) != `"invalid"` {
		t.Fatalf("response = %d %q, want 400 invalid", recorder.Code, recorder.Body.String())
	}
}
