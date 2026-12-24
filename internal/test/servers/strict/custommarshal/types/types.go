// Package types declares the x-go-type types the custommarshal fixture's
// responses use.
package types

import (
	"encoding/json"
	"fmt"
)

// CustomEvent is a user-defined union wrapper that only implements
// json.Marshaler, with a value receiver.
type CustomEvent struct {
	Value any
}

func (e CustomEvent) MarshalJSON() ([]byte, error) {
	return json.Marshal(e.Value)
}

// PtrEvent implements json.Marshaler with a pointer receiver only.
type PtrEvent struct {
	ID int
}

func (e *PtrEvent) MarshalJSON() ([]byte, error) {
	return fmt.Appendf(nil, `{"ptrEvent":%d}`, e.ID), nil
}

// Box is a generic type that implements json.Marshaler.
type Box[T any] struct {
	V T
}

func (b Box[T]) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string]any{"box": b.V})
}
