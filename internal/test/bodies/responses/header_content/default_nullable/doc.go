// Package defaultnullable verifies that response headers declared with JSON
// `content` and `nullable: true` behave correctly under the default
// configuration (`nullable-type: false`), where required nullable headers use
// `*T` and must still emit `"null"` on the wire when nil rather than being
// omitted.
//
// From issue-2782.
package defaultnullable

//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen --config=config.yaml spec.yaml
