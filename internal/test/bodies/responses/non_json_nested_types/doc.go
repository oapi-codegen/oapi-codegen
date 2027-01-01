// Package responsesnonjsonnestedtypes verifies that the types nested in the
// schema of a response which only the client types (XML, YAML and HAL+JSON
// content) are declared. An inline enum, oneOf or object with
// additionalProperties in such a schema needs a type of its own; the generator
// emitted the constants and methods of those types without declaring them, so
// the package did not compile.
//
// From issue-2750.
package responsesnonjsonnestedtypes

//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen --config=config.yaml spec.yaml
