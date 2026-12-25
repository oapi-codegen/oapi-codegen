// Package nested tests $refs to a schema inside a component schema, such as
// #/components/schemas/Invoice/properties/status.
// https://github.com/oapi-codegen/oapi-codegen/issues/1348
package nested

//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen --config=config.yaml spec.yaml
