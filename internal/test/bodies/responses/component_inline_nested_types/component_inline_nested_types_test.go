package responsescomponentinlinenestedtypes

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type strictServer struct {
	response ListThingsResponseObject
}

func (s strictServer) ListThings(context.Context, ListThingsRequestObject) (ListThingsResponseObject, error) {
	return s.response, nil
}

func listThings(t *testing.T, response ListThingsResponseObject) *ListThingsResponse {
	t.Helper()
	srv := httptest.NewServer(Handler(NewStrictHandler(strictServer{response}, nil)))
	t.Cleanup(srv.Close)

	client, err := NewClientWithResponses(srv.URL)
	require.NoError(t, err)
	resp, err := client.ListThingsWithResponse(context.Background())
	require.NoError(t, err)
	return resp
}

// The server and the client use the same enum type for the property.
func TestComponentInlineEnumProperty(t *testing.T) {
	resp := listThings(t, ListThings400JSONResponse{BadRequestJSONResponse{
		Code:    BadRequestCodeInvalidId,
		Message: "not a number",
	}})

	assert.Equal(t, http.StatusBadRequest, resp.StatusCode())
	assert.JSONEq(t, `{"code":"invalid_id","message":"not a number"}`, string(resp.Body))
	require.NotNil(t, resp.JSON400)
	assert.Equal(t, BadRequestCodeInvalidId, resp.JSON400.Code)
}

// The same holds for an enum named by x-go-type-name (issue #2751).
func TestComponentInlineEnumPropertyWithTypeName(t *testing.T) {
	resp := listThings(t, ListThings409JSONResponse{ConflictJSONResponse{Reason: Locked}})

	assert.Equal(t, http.StatusConflict, resp.StatusCode())
	assert.JSONEq(t, `{"reason":"locked"}`, string(resp.Body))
	require.NotNil(t, resp.JSON409)
	assert.Equal(t, Locked, resp.JSON409.Reason)
}

// The same holds for array items and unions, and for an envelope with headers.
func TestComponentInlineNestedTypesWithHeaders(t *testing.T) {
	var detail ServiceError_Detail
	require.NoError(t, detail.FromRetryDetail(RetryDetail{RetryAfter: 30}))

	envelope := ServiceErrorJSONResponse{Headers: ServiceErrorResponseHeaders{XRequestId: "req-1"}}
	envelope.Body.Reasons = []ServiceErrorReasons{ServiceErrorReasonsTimeout, ServiceErrorReasonsOverloaded}
	envelope.Body.Detail = detail
	resp := listThings(t, ListThings422JSONResponse{envelope})

	assert.Equal(t, http.StatusUnprocessableEntity, resp.StatusCode())
	assert.Equal(t, "req-1", resp.HTTPResponse.Header.Get("X-Request-Id"))
	assert.JSONEq(t, `{"reasons":["timeout","overloaded"],"detail":{"retryAfter":30}}`, string(resp.Body))
	require.NotNil(t, resp.JSON422)
	retry, err := resp.JSON422.Detail.AsRetryDetail()
	require.NoError(t, err)
	assert.Equal(t, 30, retry.RetryAfter)
}
