// Package parametersjsonmediatype is a regression fixture for parameters whose
// content is a JSON media type other than application/json (issue #2732).
//
// Server decoding already treated every JSON media type as JSON, including
// +json suffixes such as application/vnd.api+json, but type generation only
// looked up application/json and otherwise emitted string. A request with a
// JSON object then failed with HTTP 400.
package parametersjsonmediatype

//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen --config=config.yaml spec.yaml
