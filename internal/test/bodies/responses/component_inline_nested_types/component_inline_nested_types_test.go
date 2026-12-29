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
	listThings ListThingsResponseObject
	getRenamed GetRenamedResponseObject
}

func (s strictServer) ListThings(context.Context, ListThingsRequestObject) (ListThingsResponseObject, error) {
	return s.listThings, nil
}

func (s strictServer) GetRenamed(context.Context, GetRenamedRequestObject) (GetRenamedResponseObject, error) {
	return s.getRenamed, nil
}

func newClient(t *testing.T, server strictServer) *ClientWithResponses {
	t.Helper()
	srv := httptest.NewServer(Handler(NewStrictHandler(server, nil)))
	t.Cleanup(srv.Close)

	client, err := NewClientWithResponses(srv.URL)
	require.NoError(t, err)
	return client
}

func listThings(t *testing.T, response ListThingsResponseObject) *ListThingsResponse {
	t.Helper()
	resp, err := newClient(t, strictServer{listThings: response}).ListThingsWithResponse(context.Background())
	require.NoError(t, err)
	return resp
}

func getRenamed(t *testing.T, response GetRenamedResponseObject) *GetRenamedResponse {
	t.Helper()
	resp, err := newClient(t, strictServer{getRenamed: response}).GetRenamedWithResponse(context.Background())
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
	resp := listThings(t, ListThings409JSONResponse{RejectedJSONResponse{Reason: Locked}})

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

// From issue-2747: x-go-name on a component response renames its model type
// (ConflictDetails), and the strict envelopes keep the component's own name
// (ConflictJSONResponse). The operation embeds the envelope under that name.
func TestRenamedComponentResponse(t *testing.T) {
	resp := getRenamed(t, GetRenamed409JSONResponse{ConflictJSONResponse{Resource: "thing"}})

	assert.Equal(t, http.StatusConflict, resp.StatusCode())
	assert.JSONEq(t, `{"resource":"thing"}`, string(resp.Body))
	require.NotNil(t, resp.JSON409)
	assert.Equal(t, ConflictDetails{Resource: "thing"}, *resp.JSON409)
}

// The same holds for a response without content, which the operation aliases.
func TestRenamedComponentResponseWithoutContent(t *testing.T) {
	resp := getRenamed(t, GetRenamed204Response(NoContentResponse{}))

	assert.Equal(t, http.StatusNoContent, resp.StatusCode())
	assert.Empty(t, resp.Body)
}

// A default response declares an envelope of its own, and takes the type of
// its headers from the component.
func TestRenamedComponentResponseAsDefault(t *testing.T) {
	envelope := GetRenameddefaultJSONResponse{
		Headers:    FailureResponseHeaders{XRequestId: "req-2"},
		StatusCode: http.StatusServiceUnavailable,
	}
	envelope.Body.Message = "try again"
	resp := getRenamed(t, envelope)

	assert.Equal(t, http.StatusServiceUnavailable, resp.StatusCode())
	assert.Equal(t, "req-2", resp.HTTPResponse.Header.Get("X-Request-Id"))
	require.NotNil(t, resp.JSONDefault)
	assert.Equal(t, FailureDetails{Message: "try again"}, *resp.JSONDefault)
}
