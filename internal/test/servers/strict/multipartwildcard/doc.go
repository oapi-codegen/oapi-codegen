// Package serversstrictmultipartwildcard checks that a strict-server multipart
// response whose media type is the wildcard multipart/* uses the ContentType
// chosen by the handler, still appending the multipart writer boundary.
// Empty or invalid handler ContentType values fall back to the spec media
// type, and media-type parameters such as type=application/json are preserved.
// Fixed types such as multipart/form-data and multipart/mixed keep their
// existing Content-Type and boundary behavior.
//
// https://github.com/oapi-codegen/oapi-codegen/issues/1403
package serversstrictmultipartwildcard

//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen --config=config.yaml spec.yaml
