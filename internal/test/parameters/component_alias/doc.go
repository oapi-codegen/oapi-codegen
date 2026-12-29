// Package parameterscomponentalias is a regression fixture for an entry of
// components/parameters that is a $ref to another entry (issue #2772).
//
// Such an entry declares no type of its own: the models declare the entry it
// points to, once. An operation that used the parameter through the first
// entry was typed by that entry's name all the same, a type that nothing
// declared, so the client and every server failed to compile.
//
// The generated file compiling as part of this package is the guard.
package parameterscomponentalias

//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen --config=config.yaml spec.yaml
