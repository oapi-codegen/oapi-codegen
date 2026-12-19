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
