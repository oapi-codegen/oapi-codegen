// Package jsonpatchprefix verifies that a strict server operation declaring both
// application/json and application/json-patch+json request bodies routes each
// request by its exact media type. A JSON Patch request must not be decoded as
// the application/json body just because the media type starts with
// "application/json".
//
// Fixes issue #2765.
package jsonpatchprefix

//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen --config=config.yaml spec.yaml
