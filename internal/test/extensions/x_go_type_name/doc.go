// Package xgotypename verifies that a type named with x-go-type-name is
// declared once, wherever its schema is used from. An operation works out the
// types of every component it refers to under names of its own, but a name the
// spec fixes is the same in the component and in each operation that uses it,
// so the generator either refused the spec (duplicate typename) or declared
// the type several times.
//
// From issue-2751.
package xgotypename

//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen --config=config.yaml spec.yaml
