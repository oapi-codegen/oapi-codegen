// Package jsonwildcard checks fixed-status JSON media type ranges in each
// strict server template, including responses imported from another package.
//
// https://github.com/oapi-codegen/oapi-codegen/issues/2785
package jsonwildcard

//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen --config=config.common.yaml common.yaml
//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen --config=config.stdhttp.yaml spec.yaml
//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen --config=config.fiber.yaml spec.yaml
//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen --config=config.iris.yaml spec.yaml
