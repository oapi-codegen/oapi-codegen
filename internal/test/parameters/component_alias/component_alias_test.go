package parameterscomponentalias

import (
	"context"
	"net/http"
	"testing"
)

// A parameter used through an entry of components/parameters that is a $ref
// to another entry is typed by the entry which declares it, the only one the
// models declare a type for. It used to be typed by the name of the entry in
// the operation's $ref, which nothing declares (issue #2772).
//
// Pinning the types here keeps that contract explicit. The generated package
// compiling is the main guard.
func TestAliasedParametersAreTypedByTheEntryTheyPointTo(t *testing.T) {
	wantLimit := func(*Limit) {}
	wantLimit(GetThingParams{}.Limit)

	wantFilter := func(*Filter) {}
	wantFilter(GetThingParams{}.Filter)

	wantTrace := func(*TraceHeader) {}
	wantTrace(GetThingParams{}.TraceHeader)

	wantSession := func(*Session) {}
	wantSession(GetThingParams{}.Session)

	// The path parameter is shared by the path item, and reaches the client
	// and both servers as an argument.
	wantClient := func(func(context.Context, Id, *GetThingParams, ...RequestEditorFn) (*http.Response, error)) {}
	wantClient((*Client)(nil).GetThing)

	wantServer := func(func(ServerInterface, http.ResponseWriter, *http.Request, Id, GetThingParams)) {}
	wantServer(ServerInterface.GetThing)

	wantID := func(Id) {}
	wantID(GetThingRequestObject{}.Id)
}

// The parameters are sent as the entry they point to describes them.
func TestAliasedParametersAreSent(t *testing.T) {
	limit := Limit(5)
	trace := TraceHeader("abc")
	params := GetThingParams{Limit: &limit, TraceHeader: &trace}

	req, err := NewGetThingRequest("http://example.com", Id("one"), &params)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := req.URL.String(), "http://example.com/things/one?limit=5"; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
	if got, want := req.Header.Get("X-Trace"), "abc"; got != want {
		t.Fatalf("got header %q, want %q", got, want)
	}
}
