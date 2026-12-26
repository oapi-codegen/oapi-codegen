package oldparamtypemapping

import (
	"strings"
	"testing"
)

// shout is declared on the component's type, which only a defined type
// allows: were Note an alias of string, this file would not compile.
func (n Note) shout() string {
	return strings.ToUpper(string(n))
}

func TestComponentTypesAreDefinedTypes(t *testing.T) {
	// The field is typed by the component, not as a *string.
	wantNote := func(*Note) {}
	wantNote(SearchParams{}.Note)

	note := Note("a note")
	params := SearchParams{Note: &note}
	if got, want := params.Note.shout(), "A NOTE"; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}

	// Note and string are told apart, as are Filter and string.
	for _, v := range []any{note, Filter("a filter")} {
		if _, isString := v.(string); isString {
			t.Fatalf("%T is a string", v)
		}
	}
}
