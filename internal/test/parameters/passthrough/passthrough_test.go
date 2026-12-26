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
