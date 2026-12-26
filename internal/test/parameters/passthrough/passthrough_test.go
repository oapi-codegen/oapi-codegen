package parameterspassthrough

import (
	"context"
	"net/http"
	"testing"
)

// A parameter that carries a non-JSON `content` is read as a plain string. Its
// field and the client's path argument must therefore stay string-typed even
// when the parameter is referenced from components; naming them after the
// component did not compile (issue #2731).
//
// Pinning the signatures here keeps that contract explicit. The generated
// package compiling is the main guard.
func TestPassthroughParameterTypes(t *testing.T) {
	// Neither call compiles unless the field and the path argument are
	// strings.
	wantNote := func(*string) {}
	wantNote(SearchParams{}.Note)

	wantSearch := func(func(context.Context, string, *SearchParams, ...RequestEditorFn) (*http.Response, error)) {}
	wantSearch((*Client)(nil).Search)
}

// The component still declares a type for each parameter, and until #2731
// that type was the field's. It is an alias of string, so code which builds
// the parameters with it keeps compiling now that the field is a string.
func TestPassthroughComponentTypesAreStrings(t *testing.T) {
	note := Note("a note")
	params := SearchParams{Note: &note}

	req, err := NewSearchRequest("http://example.com", string(Filter("a filter")), &params)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := req.URL.String(), "http://example.com/search/a%20filter?note=a+note"; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}

	var filter Filter = "a filter"
	if _, err := NewSearchRequest("http://example.com", filter, nil); err != nil {
		t.Fatal(err)
	}
}
