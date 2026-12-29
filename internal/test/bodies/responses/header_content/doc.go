// Package responseheadercontent verifies that response headers declared with
// `content` (JSON media types and non-JSON pass-through media types) generate
// the expected Go types and round-trip cleanly between strict servers and
// clients, both inline and through component references.
//
// From issue-2782.
package responseheadercontent

//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen --config=config.yaml spec.yaml
