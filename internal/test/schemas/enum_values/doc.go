// Package enumvalues tests the generated Values() method on enum types.
// From issue-1721: generate a slice of valid values for an enum.
package enumvalues

//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen --config=config.yaml spec.yaml
