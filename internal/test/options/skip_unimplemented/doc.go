// Package skipunimplemented tests a Chi server with an application-defined Unimplemented type.
// From issue-1548: allow skipping the generated Unimplemented stub.
package skipunimplemented

//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen --config=config.yaml spec.yaml
