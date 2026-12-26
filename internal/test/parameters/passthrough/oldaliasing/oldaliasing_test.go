package oldaliasing

import (
	"context"
	"net/http"
	"testing"
)

// Under old-aliasing the component's types are defined types, distinct from
// string, so here these calls compile only because the field and the path
// argument are declared as strings rather than as Note and Filter.
func TestPassthroughParameterTypes(t *testing.T) {
	wantNote := func(*string) {}
	wantNote(SearchParams{}.Note)

	wantSearch := func(func(context.Context, string, *SearchParams, ...RequestEditorFn) (*http.Response, error)) {}
	wantSearch((*Client)(nil).Search)

	note := "a note"
	req, err := NewSearchRequest("http://example.com", "a filter", &SearchParams{Note: &note})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := req.URL.String(), "http://example.com/search/a%20filter?note=a+note"; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}
