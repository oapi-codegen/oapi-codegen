// Package optionsskipdescriptionnameprefix exercises the
// skip-description-name-prefix output option: when enabled, the doc comments of
// types and struct fields hold the description from the spec, without the Go
// name in front of it.
package optionsskipdescriptionnameprefix

//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen --config=config.yaml spec.yaml
