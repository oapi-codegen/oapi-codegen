// Package custom holds types with their own MarshalJSON, used through x-go-type.
package custom

import "encoding/json"

// Event has a value-receiver MarshalJSON and no UnmarshalJSON.
type Event struct {
	Name string
}

func (e Event) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string]string{"kind": "custom", "name": e.Name})
}

// PtrEvent has a pointer-receiver MarshalJSON.
type PtrEvent struct {
	Name string
}

func (e *PtrEvent) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string]string{"kind": "ptr", "name": e.Name})
}
