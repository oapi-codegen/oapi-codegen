package defaultnullable

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type testServer struct {
	getItems func(ctx context.Context, req GetItemsRequestObject) (GetItemsResponseObject, error)
}

func (s *testServer) GetItems(ctx context.Context, req GetItemsRequestObject) (GetItemsResponseObject, error) {
	return s.getItems(ctx, req)
}

func newTestServer(t *testing.T, fn func(context.Context, GetItemsRequestObject) (GetItemsResponseObject, error)) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	HandlerFromMux(NewStrictHandler(&testServer{getItems: fn}, nil), mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestRequiredNullableJSONHeader_DefaultPointer_NilEmitsNull(t *testing.T) {
	skipID := "skip-1"
	srv := newTestServer(t, func(ctx context.Context, req GetItemsRequestObject) (GetItemsResponseObject, error) {
		var resp GetItems200JSONResponse
		// XRequiredNullableMeta is nil (*T) -> required nullable JSON header must emit "null".
		// XOptionalNullableMeta is nil (*T) -> optional nullable JSON header is omitted.
		// XRequiredNullableStyled is nil (*string) -> styled header remains nil-guarded.
		resp.Headers.XRequiredNullableSkipPtr = struct {
			Id *string `json:"id,omitempty"`
		}{Id: &skipID}
		resp.Headers.XRequiredText = "plain-ok"
		return resp, nil
	})

	client, err := NewClientWithResponses(srv.URL)
	require.NoError(t, err)

	rsp, err := client.GetItemsWithResponse(context.Background())
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, rsp.StatusCode())
	require.NotNil(t, rsp.Headers200)

	// Required nullable JSON header is present on the wire with JSON "null".
	assert.Equal(t, []string{"null"}, rsp.HTTPResponse.Header.Values("X-Required-Nullable-Meta"))
	assert.Nil(t, rsp.Headers200.XRequiredNullableMeta)

	// Optional nullable JSON header is omitted when nil.
	assert.Empty(t, rsp.HTTPResponse.Header.Values("X-Optional-Nullable-Meta"))
	assert.Nil(t, rsp.Headers200.XOptionalNullableMeta)

	// Required nullable styled header stays nil-guarded and does not panic.
	assert.Empty(t, rsp.HTTPResponse.Header.Values("X-Required-Nullable-Styled"))
	assert.Nil(t, rsp.Headers200.XRequiredNullableStyled)

	// Required nullable with x-go-type-skip-optional-pointer: true and PassThrough round-trip.
	assert.JSONEq(t, `{"id":"skip-1"}`, rsp.HTTPResponse.Header.Get("X-Required-Nullable-Skip-Ptr"))
	require.NotNil(t, rsp.Headers200.XRequiredNullableSkipPtr.Id)
	assert.Equal(t, "skip-1", *rsp.Headers200.XRequiredNullableSkipPtr.Id)
	assert.Equal(t, "plain-ok", rsp.HTTPResponse.Header.Get("X-Required-Text"))
	assert.Equal(t, "plain-ok", rsp.Headers200.XRequiredText)
}

func TestRequiredNullableJSONHeader_DefaultPointer_NonNilRoundTrip(t *testing.T) {
	reqID := "req-1"
	optID := "opt-1"
	skipID := "skip-2"
	styled := "styled-val"

	srv := newTestServer(t, func(ctx context.Context, req GetItemsRequestObject) (GetItemsResponseObject, error) {
		var resp GetItems200JSONResponse
		resp.Headers.XRequiredNullableMeta = &struct {
			Id *string `json:"id,omitempty"`
		}{Id: &reqID}
		resp.Headers.XOptionalNullableMeta = &struct {
			Id *string `json:"id,omitempty"`
		}{Id: &optID}
		resp.Headers.XRequiredNullableSkipPtr = struct {
			Id *string `json:"id,omitempty"`
		}{Id: &skipID}
		resp.Headers.XRequiredNullableStyled = &styled
		resp.Headers.XRequiredText = "plain-ok"
		return resp, nil
	})

	client, err := NewClientWithResponses(srv.URL)
	require.NoError(t, err)

	rsp, err := client.GetItemsWithResponse(context.Background())
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, rsp.StatusCode())
	require.NotNil(t, rsp.Headers200)

	assert.JSONEq(t, `{"id":"req-1"}`, rsp.HTTPResponse.Header.Get("X-Required-Nullable-Meta"))
	require.NotNil(t, rsp.Headers200.XRequiredNullableMeta)
	require.NotNil(t, rsp.Headers200.XRequiredNullableMeta.Id)
	assert.Equal(t, "req-1", *rsp.Headers200.XRequiredNullableMeta.Id)

	assert.JSONEq(t, `{"id":"opt-1"}`, rsp.HTTPResponse.Header.Get("X-Optional-Nullable-Meta"))
	require.NotNil(t, rsp.Headers200.XOptionalNullableMeta)
	require.NotNil(t, rsp.Headers200.XOptionalNullableMeta.Id)
	assert.Equal(t, "opt-1", *rsp.Headers200.XOptionalNullableMeta.Id)

	assert.Equal(t, "styled-val", rsp.HTTPResponse.Header.Get("X-Required-Nullable-Styled"))
	require.NotNil(t, rsp.Headers200.XRequiredNullableStyled)
	assert.Equal(t, "styled-val", *rsp.Headers200.XRequiredNullableStyled)
}
