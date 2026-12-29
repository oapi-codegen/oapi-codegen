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

// Box is a generic type with a JSON encoding of its own, which it both writes
// and reads.
type Box[T any] struct {
	V T
}

// boxJSON is the encoding of a Box.
type boxJSON[T any] struct {
	Box T `json:"box"`
}

func (b Box[T]) MarshalJSON() ([]byte, error) {
	return json.Marshal(boxJSON[T]{Box: b.V})
}

func (b *Box[T]) UnmarshalJSON(data []byte) error {
	var decoded boxJSON[T]
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	b.V = decoded.Box
	return nil
}
