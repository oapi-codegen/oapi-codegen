// Package unexpectedresponse tests a client generated with
// client-response-error-on-unexpected-response: parsing a response which the
// spec does not declare is an error.
package unexpectedresponse

//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen --config=config.yaml spec.yaml
