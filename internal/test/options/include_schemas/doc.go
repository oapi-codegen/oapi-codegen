// Package optionsincludeschemas exercises output-options.include-schemas:
// types are generated only for the listed component schemas and for the
// schemas they reference, directly or not, so that the listed types compile.
// No type is generated for any other schema in components/schemas.
package optionsincludeschemas

//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen --config=config.yaml spec.yaml
