// Package serversstrictrequestmediatypes checks which request body a strict
// server hands its handler when the operation declares several media types.
// The request gets the body declared for the media type it names: whatever
// the case of the name, whatever other parameters the request has, and not
// the body of a media type whose name the request's merely starts with.
//
// This package holds the net/http strict server. The strict server of every
// other backend is generated from the same specification into a package
// below this one, and request_media_types_test.go sends each the same
// requests.
//
// https://github.com/oapi-codegen/oapi-codegen/issues/2765
package serversstrictrequestmediatypes

//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen --config=config.yaml spec.yaml
