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
	var params SearchParams
	var note *string = params.Note
	if note != nil {
		t.Fatalf("want a nil query default, got %q", *note)
	}

	var search func(context.Context, string, *SearchParams, ...RequestEditorFn) (*http.Response, error) = (*Client)(nil).Search
	if search == nil {
		t.Fatal("unreachable: the assignment above fails to compile if filter is not a string")
	}
}
