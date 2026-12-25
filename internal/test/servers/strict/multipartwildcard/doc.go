// Package serversstrictmultipartwildcard checks that a strict-server multipart
// response whose media type is the wildcard multipart/* uses the ContentType
// chosen by the handler, still appending the multipart writer boundary.
// Fixed types such as multipart/form-data and multipart/mixed keep their
// existing Content-Type and boundary behavior.
//
// https://github.com/oapi-codegen/oapi-codegen/issues/1403
package serversstrictmultipartwildcard

//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen --config=config.yaml spec.yaml
