package pkg1_test

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/oapi-codegen/oapi-codegen/v2/internal/test/references/external/response_refs/pkg1"
	"github.com/oapi-codegen/oapi-codegen/v2/internal/test/references/external/response_refs/pkg2"
)

// Regression test for https://github.com/oapi-codegen/oapi-codegen/issues/2779.
//
// The root spec declares a BadRequest response renamed via x-go-name, while an
// operation references an external BadRequest response with the same component
// key. The external ref must keep the imported package's component name for the
// strict-server envelope, not take the root spec's x-go-name.
func TestExternalResponseEnvelopeIgnoresRootXGoName(t *testing.T) {
	message := "bad request"
	response := pkg1.ListThings400JSONResponse{
		BadRequestJSONResponse: pkg2.BadRequestJSONResponse{Message: &message},
	}

	recorder := httptest.NewRecorder()
	if err := response.VisitListThingsResponse(recorder); err != nil {
		t.Fatalf("VisitListThingsResponse: %v", err)
	}
	if recorder.Code != 400 {
		t.Fatalf("status = %d, want 400", recorder.Code)
	}
	if body := recorder.Body.String(); !strings.Contains(body, `"message":"bad request"`) {
		t.Fatalf("body = %q, want it to contain the response message", body)
	}
}
