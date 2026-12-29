package responseheadercontent

import (
	"encoding/json"
	"fmt"
	"strings"
)

// PointerJSONHeader implements json.Marshaler with a pointer receiver to verify
// that optional JSON response headers pass the non-nil *T pointer (not *p) to
// runtime.JSONMarshal.
type PointerJSONHeader struct {
	Value string
}

func (p *PointerJSONHeader) MarshalJSON() ([]byte, error) {
	return json.Marshal("ptr:" + p.Value)
}

func (p *PointerJSONHeader) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	v, ok := strings.CutPrefix(s, "ptr:")
	if !ok {
		return fmt.Errorf("expected ptr: prefix, got %q", s)
	}
	p.Value = v
	return nil
}
