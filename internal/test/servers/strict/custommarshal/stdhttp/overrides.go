package custommarshalstdhttp

import "encoding/json"

// MarshalJSON gives the generated Pet model an encoding of its own, which a
// GetPet200JSONResponse must use.
func (p Pet) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string]string{"petName": p.Name})
}

// MarshalJSON, declared on the response type itself with a value receiver,
// must win over the default encoding of the generated Dog model.
func (GetOverriddenModel200JSONResponse) MarshalJSON() ([]byte, error) {
	return []byte(`{"overridden":true}`), nil
}

// MarshalJSON, declared on the response type itself with a pointer receiver,
// must win over time.Time's.
func (*GetOverriddenJSON200JSONResponse) MarshalJSON() ([]byte, error) {
	return []byte(`{"overridden":true}`), nil
}

// MarshalText, declared on the response type itself, must win over
// time.Time's MarshalJSON.
func (GetOverriddenText200JSONResponse) MarshalText() ([]byte, error) {
	return []byte("overridden"), nil
}
