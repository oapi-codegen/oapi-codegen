// Package optionscontenttypesjson exercises the JSON short name of the
// content-types output option. Its patterns do more than name types: a media
// type which matches one is JSON, for everything which depends on that.
//
// The specification uses application/x-thing for a request body, a response
// and two parameters. By its name it is not JSON, so without the mapping the
// parameters are strings and the bodies are passed along as io.Reader. With
// it, each is typed by its schema, and encoded and decoded as JSON, by the
// client and by the server alike.
//
// A key which ends in +json does the same under a short name of its own. The
// specification uses application/x-widget, listed under Widget+json, next to
// application/json on one request body and one response, which a media type
// listed under JSON cannot be: both would have that name.
//
// This package holds the client and the net/http strict server. The strict
// server of every other backend is generated from the same specification into
// a package below this one, and servers_test.go sends each the same request:
// whether the body is decoded depends on the router.
package optionscontenttypesjson

//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen --config=config.yaml spec.yaml
