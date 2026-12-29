// Package callbacks tests OpenAPI callback codegen end-to-end. Spec is
// OpenAPI 3.0 to verify callbacks aren't accidentally gated on 3.1.
package eventscallbacks

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeReceiver struct {
	gotMethod      string
	gotContentType string
	gotResult      TreePlantingResult
	gotRawQuery    string
	gotParams      TreeInspectedParams
	called         bool
}

func (f *fakeReceiver) HandleTreeInspectedCallback(w http.ResponseWriter, r *http.Request, params TreeInspectedParams) {
	f.called = true
	f.gotMethod = r.Method
	f.gotRawQuery = r.URL.RawQuery
	f.gotParams = params
	w.WriteHeader(http.StatusNoContent)
}

func (f *fakeReceiver) HandleTreePlantedCallback(w http.ResponseWriter, r *http.Request) {
	f.called = true
	f.gotMethod = r.Method
	f.gotContentType = r.Header.Get("Content-Type")
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	defer func() { _ = r.Body.Close() }()
	if err := json.Unmarshal(body, &f.gotResult); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func TestCallbackRoundTrip(t *testing.T) {
	receiver := &fakeReceiver{}

	mux := http.NewServeMux()
	mux.Handle("POST /tree-planted", TreePlantedCallbackHandler(receiver, nil))
	srv := httptest.NewServer(mux)
	defer srv.Close()

	initiator, err := NewCallbackInitiator()
	require.NoError(t, err)

	result := TreePlantingResult{
		Id:      "tree-42",
		Success: true,
	}

	resp, err := initiator.TreePlanted(context.Background(), srv.URL+"/tree-planted", result)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	require.Equal(t, http.StatusNoContent, resp.StatusCode)
	require.True(t, receiver.called, "callback handler should have been called")
	assert.Equal(t, "POST", receiver.gotMethod)
	assert.Equal(t, "application/json", receiver.gotContentType)
	assert.Equal(t, result, receiver.gotResult)
}

// TestCallbackInitiatorQueryParams verifies the query string the initiator
// builds from styled parameters, both on the wire and as bound by the
// receiver. Each styled parameter contributes one fragment, and the
// fragments are joined with '&'. An exploded array is a single fragment
// which already contains '&' between its elements, and a '&' inside a
// value has to stay escaped so that it isn't taken for a separator.
func TestCallbackInitiatorQueryParams(t *testing.T) {
	note := "moss & lichen"

	testCases := []struct {
		name      string
		targetURL string
		params    TreeInspectedParams
		wantQuery string
	}{
		{
			name: "all params",
			params: TreeInspectedParams{
				Tags: []string{"oak", "tall&old"},
				Ids:  &[]int32{1, 2, 3},
				Note: &note,
			},
			// A space is %20: runtime v1.10.0 changed the default from '+'.
			wantQuery: "tags=oak&tags=tall%26old&ids=1,2,3&note=moss%20%26%20lichen",
		},
		{
			name: "exploded array only",
			params: TreeInspectedParams{
				Tags: []string{"oak", "elm", "ash"},
			},
			wantQuery: "tags=oak&tags=elm&tags=ash",
		},
		{
			name: "single element",
			params: TreeInspectedParams{
				Tags: []string{"oak"},
			},
			wantQuery: "tags=oak",
		},
		{
			// A query already present on the target URL goes after the
			// styled parameters.
			name:      "target URL with a query",
			targetURL: "?token=abc",
			params: TreeInspectedParams{
				Tags: []string{"oak", "elm"},
				Ids:  &[]int32{7},
			},
			wantQuery: "tags=oak&tags=elm&ids=7&token=abc",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			receiver := &fakeReceiver{}

			mux := http.NewServeMux()
			mux.Handle("GET /tree-inspected", TreeInspectedCallbackHandler(receiver, nil))
			srv := httptest.NewServer(mux)
			defer srv.Close()

			initiator, err := NewCallbackInitiator()
			require.NoError(t, err)

			resp, err := initiator.TreeInspected(context.Background(), srv.URL+"/tree-inspected"+tc.targetURL, &tc.params)
			require.NoError(t, err)
			defer func() { _ = resp.Body.Close() }()

			require.Equal(t, http.StatusNoContent, resp.StatusCode)
			require.True(t, receiver.called, "callback handler should have been called")
			assert.Equal(t, "GET", receiver.gotMethod)
			assert.Equal(t, tc.wantQuery, receiver.gotRawQuery)
			assert.Equal(t, tc.params, receiver.gotParams)
		})
	}
}

// TestCallbackInitiatorRequestEditor verifies WithCallbackRequestEditorFn
// composes onto every outgoing request, mirroring the path Client and
// the WebhookInitiator behavior.
func TestCallbackInitiatorRequestEditor(t *testing.T) {
	const sigHeader = "X-Callback-Signature"
	const sigValue = "t=1,v1=abc"

	receiver := &capturingReceiver{}
	mux := http.NewServeMux()
	mux.Handle("POST /cb", TreePlantedCallbackHandler(receiver, nil))
	srv := httptest.NewServer(mux)
	defer srv.Close()

	initiator, err := NewCallbackInitiator(
		WithCallbackRequestEditorFn(func(ctx context.Context, req *http.Request) error {
			req.Header.Set(sigHeader, sigValue)
			return nil
		}),
	)
	require.NoError(t, err)

	resp, err := initiator.TreePlanted(context.Background(), srv.URL+"/cb", TreePlantingResult{
		Id:      "x",
		Success: false,
	})
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	assert.Equal(t, sigValue, receiver.gotHeaders.Get(sigHeader))
}

type capturingReceiver struct {
	gotHeaders http.Header
}

func (c *capturingReceiver) HandleTreePlantedCallback(w http.ResponseWriter, r *http.Request) {
	c.gotHeaders = r.Header.Clone()
	w.WriteHeader(http.StatusNoContent)
}

func (c *capturingReceiver) HandleTreeInspectedCallback(w http.ResponseWriter, r *http.Request, params TreeInspectedParams) {
	w.WriteHeader(http.StatusNoContent)
}
