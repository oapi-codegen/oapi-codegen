package schemasenumscomponents

import "testing"

// From issue-1226: an enum constant must not reuse another enum's type name.
func TestEnumConstantDoesNotCollideWithEnumTypeName(t *testing.T) {
	object := ContainsEnumObjectFoo
	if object != "foo" {
		t.Fatalf("ContainsEnumObjectFoo = %q, want foo", object)
	}
	foo := Value
	if foo != "value" {
		t.Fatalf("Value = %q, want value", foo)
	}
}
