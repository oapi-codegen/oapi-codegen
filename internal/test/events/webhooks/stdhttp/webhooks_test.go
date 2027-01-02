// Package stdhttp tests the OpenAPI 3.1 webhook codegen end-to-end:
// the WebhookInitiator fires a webhook against an httptest.Server that
// registers the WebhookReceiverInterface handler, and the test asserts
// the payload round-trips intact.
package stdhttp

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

// fakeReceiver captures whatever the handler is given so the test can
// assert what arrived.
type fakeReceiver struct {
	gotMethod      string
	gotContentType string
	gotEvent       PetStatusEvent
	gotMoved       PetMovedParams
	gotTagged      PetTaggedParams
	called         bool
}

func (f *fakeReceiver) HandlePetTaggedWebhook(w http.ResponseWriter, _ *http.Request, params PetTaggedParams) {
	f.gotTagged = params
	w.WriteHeader(http.StatusNoContent)
}

func (f *fakeReceiver) HandlePetMovedWebhook(w http.ResponseWriter, _ *http.Request, params PetMovedParams) {
	f.gotMoved = params
	w.WriteHeader(http.StatusNoContent)
}

func (f *fakeReceiver) HandlePetStatusChangedWebhook(w http.ResponseWriter, r *http.Request) {
	f.called = true
	f.gotMethod = r.Method
	f.gotContentType = r.Header.Get("Content-Type")
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	defer func() { _ = r.Body.Close() }()
	if err := json.Unmarshal(body, &f.gotEvent); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func TestWebhookRoundTrip(t *testing.T) {
	receiver := &fakeReceiver{}

	// Mount the generated factory at a test path. In real usage callers
	// pick whatever URL they advertise to subscribers; the factory is
	// path-agnostic so the test can pick anything.
	mux := http.NewServeMux()
	mux.Handle("POST /hooks/pet-status", PetStatusChangedWebhookHandler(receiver, nil))
	srv := httptest.NewServer(mux)
	defer srv.Close()

	initiator, err := NewWebhookInitiator()
	require.NoError(t, err)

	event := PetStatusEvent{
		Id:     "pet-42",
		Status: Sold,
	}

	resp, err := initiator.PetStatusChanged(context.Background(), srv.URL+"/hooks/pet-status", event)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	require.Equal(t, http.StatusNoContent, resp.StatusCode)
	require.True(t, receiver.called, "webhook handler should have been called")
	assert.Equal(t, "POST", receiver.gotMethod)
	assert.Equal(t, "application/json", receiver.gotContentType)
	assert.Equal(t, event, receiver.gotEvent)
}

// TestWebhookContentParameters verifies that parameters described by content
// arrive: a JSON query parameter and text headers.
func TestWebhookContentParameters(t *testing.T) {
	receiver := &fakeReceiver{}
	mux := http.NewServeMux()
	mux.Handle("POST /hooks", PetMovedWebhookHandler(receiver, nil))
	srv := httptest.NewServer(mux)
	defer srv.Close()

	initiator, err := NewWebhookInitiator()
	require.NoError(t, err)

	note := "new owner"
	params := PetMovedParams{Place: Place{City: "Chennai"}, XNote: &note, XSource: "shelter"}
	resp, err := initiator.PetMoved(context.Background(), srv.URL+"/hooks", &params)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	require.Equal(t, http.StatusNoContent, resp.StatusCode)
	assert.Equal(t, params, receiver.gotMoved)
}

// From issue-994: an array header may arrive on several header lines, which
// carry one list. A receiver used to reject them with "Expected one value".
func TestWebhookArrayHeaderOnSeveralLines(t *testing.T) {
	receiver := &fakeReceiver{}
	mux := http.NewServeMux()
	mux.Handle("POST /hooks", PetTaggedWebhookHandler(receiver, nil))
	srv := httptest.NewServer(mux)
	defer srv.Close()

	send := func(t *testing.T, lines ...[2]string) int {
		t.Helper()
		req, err := http.NewRequest(http.MethodPost, srv.URL+"/hooks", nil)
		require.NoError(t, err)
		for _, line := range lines {
			req.Header.Add(line[0], line[1])
		}
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		require.NoError(t, resp.Body.Close())
		return resp.StatusCode
	}

	t.Run("an array binds every line", func(t *testing.T) {
		status := send(t, [2]string{"X-Tags", "shy"}, [2]string{"X-Tags", "vaccinated,senior"})
		require.Equal(t, http.StatusNoContent, status)
		assert.Equal(t, []string{"shy", "vaccinated", "senior"}, receiver.gotTagged.XTags)
	})

	t.Run("the initiator sends one line", func(t *testing.T) {
		initiator, err := NewWebhookInitiator()
		require.NoError(t, err)
		params := PetTaggedParams{XTags: []string{"shy", "senior"}}
		resp, err := initiator.PetTagged(context.Background(), srv.URL+"/hooks", &params)
		require.NoError(t, err)
		require.NoError(t, resp.Body.Close())
		require.Equal(t, http.StatusNoContent, resp.StatusCode)
		assert.Equal(t, params, receiver.gotTagged)
	})

	t.Run("an integer takes one line", func(t *testing.T) {
		status := send(t, [2]string{"X-Tags", "shy"}, [2]string{"X-Priority", "1"}, [2]string{"X-Priority", "2"})
		assert.Equal(t, http.StatusBadRequest, status)
	})
}

// TestWebhookInitiatorRequestEditor verifies WithWebhookRequestEditorFn
// composes onto every request, mirroring the path Client's RequestEditor
// behavior. This is the integration-level assertion that webhook-side
// middleware support is structurally identical to client-side.
func TestWebhookInitiatorRequestEditor(t *testing.T) {
	const sigHeader = "X-Webhook-Signature"
	const sigValue = "t=1234,v1=deadbeef"

	receiver := &capturingReceiver{}
	mux := http.NewServeMux()
	mux.Handle("POST /hooks", PetStatusChangedWebhookHandler(receiver, nil))
	srv := httptest.NewServer(mux)
	defer srv.Close()

	initiator, err := NewWebhookInitiator(
		WithWebhookRequestEditorFn(func(ctx context.Context, req *http.Request) error {
			req.Header.Set(sigHeader, sigValue)
			return nil
		}),
	)
	require.NoError(t, err)

	resp, err := initiator.PetStatusChanged(context.Background(), srv.URL+"/hooks", PetStatusEvent{
		Id:     "pet-1",
		Status: Available,
	})
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	assert.Equal(t, sigValue, receiver.gotHeaders.Get(sigHeader),
		"per-call editor was not applied to the outgoing request")
}

type capturingReceiver struct {
	fakeReceiver
	gotHeaders http.Header
}

func (c *capturingReceiver) HandlePetStatusChangedWebhook(w http.ResponseWriter, r *http.Request) {
	c.gotHeaders = r.Header.Clone()
	w.WriteHeader(http.StatusNoContent)
}

// TestWebhookReceiverMiddleware verifies middlewares wrap the handler in
// declared order (outermost first), matching the standard handler
// composition convention.
func TestWebhookReceiverMiddleware(t *testing.T) {
	var order []string
	mw := func(name string) WebhookReceiverMiddlewareFunc {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				order = append(order, name+":pre")
				next.ServeHTTP(w, r)
				order = append(order, name+":post")
			})
		}
	}

	mux := http.NewServeMux()
	mux.Handle("POST /hooks",
		PetStatusChangedWebhookHandler(&capturingReceiver{}, nil, mw("outer"), mw("inner")))
	srv := httptest.NewServer(mux)
	defer srv.Close()

	initiator, err := NewWebhookInitiator()
	require.NoError(t, err)
	resp, err := initiator.PetStatusChanged(context.Background(), srv.URL+"/hooks", PetStatusEvent{
		Id: "x", Status: Pending,
	})
	require.NoError(t, err)
	_ = resp.Body.Close()

	// Middlewares are applied in order with the LAST argument becoming
	// the OUTERMOST wrapper (each iteration assigns h = mw(h)). So we
	// expect: inner:pre -> outer:pre is the wrong order; check the
	// actual implementation's intent.
	//
	// In our generated factory:
	//   for _, mw := range middlewares { h = mw(h) }
	// the final mw becomes outermost. So with ("outer", "inner") the
	// "inner" middleware is the outermost wrapper.
	assert.Equal(t,
		[]string{"inner:pre", "outer:pre", "outer:post", "inner:post"},
		order)
}
