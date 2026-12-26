// Package responsescomponentinlinenestedtypes verifies that a
// components/responses entry whose inline schema has properties that need a
// type of their own (an inline enum or oneOf) generates a compilable
// strict-server envelope. The strict <Name>JSONResponse envelope must use the
// types declared for the component (BadRequestCode), not types named after the
// envelope that nothing declares.
package responsescomponentinlinenestedtypes

//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen --config=config.yaml spec.yaml
