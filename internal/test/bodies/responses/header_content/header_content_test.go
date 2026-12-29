package responseheadercontent

import (
	"bytes"
	"context"
	"io"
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

func makeHTTPResponse(status int, headers map[string]string, body string) *http.Response {
	h := http.Header{}
	h.Set("Content-Type", "application/json")
	for k, v := range headers {
		h.Set(k, v)
	}
	return &http.Response{
		StatusCode: status,
		Header:     h,
		Body:       io.NopCloser(bytes.NewBufferString(body)),
	}
}

func TestStrictServerAndClientRoundTripContentHeaders(t *testing.T) {
	count := 7
	note := "nullable-note"
	extraID := "ext-1"
	rawText := "hello, world; a=b"
	multiText := "opaque,raw"
	refText := "from-component-header"
	schemaCount := 99
	okVal := true

	var unionVal GetItems200ResponseHeadersXUnionMeta
	require.NoError(t, unionVal.FromCursor(Cursor{Next: "page-2"}))

	srv := newTestServer(t, func(ctx context.Context, req GetItemsRequestObject) (GetItemsResponseObject, error) {
		var resp GetItems200JSONResponse
		resp.Body.Ok = &okVal
		resp.Headers.XMeta = &Meta{Id: "m1", Count: &count}
		resp.Headers.XRequiredMeta = Meta{Id: "req-1"}
		resp.Headers.XNullableMeta.Set(struct {
			Note *string `json:"note,omitempty"`
		}{Note: &note})
		resp.Headers.XRequiredNullableMeta.Set(struct {
			Note *string `json:"note,omitempty"`
		}{Note: &note})
		resp.Headers.XVendorMeta = &Meta{Id: "v1"}
		resp.Headers.XInlineMeta = &struct {
			State GetItems200ResponseHeadersXInlineMetaState `json:"state"`
		}{State: Active}
		resp.Headers.XUnionMeta = &unionVal
		resp.Headers.XExtraMeta = &GetItems200ResponseHeadersXExtraMeta{
			Id:                   &extraID,
			AdditionalProperties: map[string]string{"env": "prod"},
		}
		resp.Headers.XRawText = &rawText
		resp.Headers.XRequiredText = "req-text,with,commas"
		resp.Headers.XMultiContent = &multiText
		resp.Headers.XRefJsonHeader = &Cursor{Next: "ref-cursor"}
		resp.Headers.XRefTextHeader = &refText
		resp.Headers.XPointerMeta = &PointerJSONHeader{Value: "hello"}
		resp.Headers.XRequiredPointerMeta = PointerJSONHeader{Value: "req-hello"}
		resp.Headers.XSchemaCount = &schemaCount
		return resp, nil
	})

	client, err := NewClientWithResponses(srv.URL)
	require.NoError(t, err)

	rsp, err := client.GetItemsWithResponse(context.Background())
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, rsp.StatusCode())
	require.NotNil(t, rsp.Headers200)

	// Verify wire format produced by the strict server.
	assert.JSONEq(t, `{"id":"m1","count":7}`, rsp.HTTPResponse.Header.Get("X-Meta"))
	assert.JSONEq(t, `{"id":"req-1"}`, rsp.HTTPResponse.Header.Get("X-Required-Meta"))
	assert.JSONEq(t, `{"note":"nullable-note"}`, rsp.HTTPResponse.Header.Get("X-Nullable-Meta"))
	assert.JSONEq(t, `{"note":"nullable-note"}`, rsp.HTTPResponse.Header.Get("X-Required-Nullable-Meta"))
	assert.JSONEq(t, `{"id":"v1"}`, rsp.HTTPResponse.Header.Get("X-Vendor-Meta"))
	assert.JSONEq(t, `{"state":"active"}`, rsp.HTTPResponse.Header.Get("X-Inline-Meta"))
	assert.JSONEq(t, `{"next":"page-2"}`, rsp.HTTPResponse.Header.Get("X-Union-Meta"))
	assert.JSONEq(t, `{"id":"ext-1","env":"prod"}`, rsp.HTTPResponse.Header.Get("X-Extra-Meta"))
	assert.Equal(t, rawText, rsp.HTTPResponse.Header.Get("X-Raw-Text"))
	assert.Equal(t, "req-text,with,commas", rsp.HTTPResponse.Header.Get("X-Required-Text"))
	assert.Equal(t, multiText, rsp.HTTPResponse.Header.Get("X-Multi-Content"))
	assert.JSONEq(t, `{"next":"ref-cursor"}`, rsp.HTTPResponse.Header.Get("X-Ref-Json-Header"))
	assert.Equal(t, refText, rsp.HTTPResponse.Header.Get("X-Ref-Text-Header"))
	assert.Equal(t, `"ptr:hello"`, rsp.HTTPResponse.Header.Get("X-Pointer-Meta"))
	assert.Equal(t, `"ptr:req-hello"`, rsp.HTTPResponse.Header.Get("X-Required-Pointer-Meta"))
	assert.Equal(t, "99", rsp.HTTPResponse.Header.Get("X-Schema-Count"))

	// Verify parsed typed headers on the client.
	h := rsp.Headers200
	require.NotNil(t, h.XMeta)
	assert.Equal(t, "m1", h.XMeta.Id)
	require.NotNil(t, h.XMeta.Count)
	assert.Equal(t, 7, *h.XMeta.Count)

	assert.Equal(t, "req-1", h.XRequiredMeta.Id)

	require.True(t, h.XNullableMeta.IsSpecified())
	assert.False(t, h.XNullableMeta.IsNull())
	require.NotNil(t, h.XNullableMeta.MustGet().Note)
	assert.Equal(t, "nullable-note", *h.XNullableMeta.MustGet().Note)

	require.True(t, h.XRequiredNullableMeta.IsSpecified())
	assert.False(t, h.XRequiredNullableMeta.IsNull())
	require.NotNil(t, h.XRequiredNullableMeta.MustGet().Note)
	assert.Equal(t, "nullable-note", *h.XRequiredNullableMeta.MustGet().Note)

	require.NotNil(t, h.XVendorMeta)
	assert.Equal(t, "v1", h.XVendorMeta.Id)

	require.NotNil(t, h.XInlineMeta)
	assert.Equal(t, Active, h.XInlineMeta.State)

	require.NotNil(t, h.XUnionMeta)
	gotCursor, err := h.XUnionMeta.AsCursor()
	require.NoError(t, err)
	assert.Equal(t, "page-2", gotCursor.Next)

	require.NotNil(t, h.XExtraMeta)
	require.NotNil(t, h.XExtraMeta.Id)
	assert.Equal(t, "ext-1", *h.XExtraMeta.Id)
	assert.Equal(t, map[string]string{"env": "prod"}, h.XExtraMeta.AdditionalProperties)

	require.NotNil(t, h.XRawText)
	assert.Equal(t, rawText, *h.XRawText)
	assert.Equal(t, "req-text,with,commas", h.XRequiredText)

	require.NotNil(t, h.XMultiContent)
	assert.Equal(t, multiText, *h.XMultiContent)

	require.NotNil(t, h.XRefJsonHeader)
	assert.Equal(t, "ref-cursor", h.XRefJsonHeader.Next)

	require.NotNil(t, h.XRefTextHeader)
	assert.Equal(t, refText, *h.XRefTextHeader)

	require.NotNil(t, h.XPointerMeta)
	assert.Equal(t, "hello", h.XPointerMeta.Value)
	assert.Equal(t, "req-hello", h.XRequiredPointerMeta.Value)

	require.NotNil(t, h.XSchemaCount)
	assert.Equal(t, 99, *h.XSchemaCount)
}

func TestStrictServerAndClientRoundTripComponentResponseContentHeaders(t *testing.T) {
	msg := "not found"
	note := "plain error note"

	srv := newTestServer(t, func(ctx context.Context, req GetItemsRequestObject) (GetItemsResponseObject, error) {
		var resp GetItems404JSONResponse
		resp.Body.Message = &msg
		resp.Headers.XErrorDetail = &struct {
			Reason NotFoundResponseHeadersXErrorDetailReason `json:"reason"`
		}{Reason: NotFoundResponseHeadersXErrorDetailReasonDeleted}
		resp.Headers.XErrorNote = &note
		return resp, nil
	})

	client, err := NewClientWithResponses(srv.URL)
	require.NoError(t, err)

	rsp, err := client.GetItemsWithResponse(context.Background())
	require.NoError(t, err)
	require.Equal(t, http.StatusNotFound, rsp.StatusCode())
	require.NotNil(t, rsp.Headers404)

	require.NotNil(t, rsp.Headers404.XErrorDetail)
	assert.Equal(t, Deleted, rsp.Headers404.XErrorDetail.Reason)
	require.NotNil(t, rsp.Headers404.XErrorNote)
	assert.Equal(t, note, *rsp.Headers404.XErrorNote)
}

func TestStrictServerAndClientNullableJSONHeaderNullValue(t *testing.T) {
	srv := newTestServer(t, func(ctx context.Context, req GetItemsRequestObject) (GetItemsResponseObject, error) {
		var resp GetItems200JSONResponse
		resp.Headers.XRequiredMeta = Meta{Id: "req"}
		resp.Headers.XRequiredText = "ok"
		resp.Headers.XRequiredPointerMeta = PointerJSONHeader{Value: "null-case"}
		resp.Headers.XNullableMeta.SetNull()
		resp.Headers.XRequiredNullableMeta.SetNull()
		return resp, nil
	})

	client, err := NewClientWithResponses(srv.URL)
	require.NoError(t, err)

	rsp, err := client.GetItemsWithResponse(context.Background())
	require.NoError(t, err)
	require.NotNil(t, rsp.Headers200)
	assert.Equal(t, "null", rsp.HTTPResponse.Header.Get("X-Nullable-Meta"))
	assert.True(t, rsp.Headers200.XNullableMeta.IsSpecified())
	assert.True(t, rsp.Headers200.XNullableMeta.IsNull())
	assert.Equal(t, "null", rsp.HTTPResponse.Header.Get("X-Required-Nullable-Meta"))
	assert.True(t, rsp.Headers200.XRequiredNullableMeta.IsSpecified())
	assert.True(t, rsp.Headers200.XRequiredNullableMeta.IsNull())
	assert.Equal(t, "null-case", rsp.Headers200.XRequiredPointerMeta.Value)
}

func TestAbsentContentHeadersLeaveZeroValues(t *testing.T) {
	rsp, err := ParseGetItemsResponse(makeHTTPResponse(200, nil, `{"ok":true}`))
	require.NoError(t, err)
	require.NotNil(t, rsp.Headers200)

	assert.Nil(t, rsp.Headers200.XMeta)
	assert.Equal(t, Meta{}, rsp.Headers200.XRequiredMeta)
	assert.False(t, rsp.Headers200.XNullableMeta.IsSpecified())
	assert.False(t, rsp.Headers200.XRequiredNullableMeta.IsSpecified())
	assert.Nil(t, rsp.Headers200.XVendorMeta)
	assert.Nil(t, rsp.Headers200.XInlineMeta)
	assert.Nil(t, rsp.Headers200.XUnionMeta)
	assert.Nil(t, rsp.Headers200.XExtraMeta)
	assert.Nil(t, rsp.Headers200.XRawText)
	assert.Equal(t, "", rsp.Headers200.XRequiredText)
	assert.Nil(t, rsp.Headers200.XMultiContent)
	assert.Nil(t, rsp.Headers200.XRefJsonHeader)
	assert.Nil(t, rsp.Headers200.XRefTextHeader)
	assert.Nil(t, rsp.Headers200.XPointerMeta)
	assert.Equal(t, PointerJSONHeader{}, rsp.Headers200.XRequiredPointerMeta)
	assert.Nil(t, rsp.Headers200.XSchemaCount)
}

func TestMalformedJSONContentHeaderReturnsError(t *testing.T) {
	_, err := ParseGetItemsResponse(makeHTTPResponse(200, map[string]string{
		"X-Meta": "not-json",
	}, `{"ok":true}`))
	assert.Error(t, err)
}
