// Package optionscontenttypesjson exercises the +json marker of the
// content-types output option. A key of that mapping names types. One which
// ends in +json does more: a media type listed under it is JSON, for
// everything which depends on that.
//
// The specification uses application/x-thing for a request body, a response
// and two parameters. By its name it is not JSON, so without the marker the
// parameters are strings and the bodies are passed along as io.Reader. Listed
// under JSON+json, each is typed by its schema, and encoded and decoded as
// JSON, by the client and by the server alike. Its types are named with
// JSON, as those of application/json are.
//
// application/x-widget is listed under Widget+json, a short name of its own.
// So it can be next to application/json on one request body and one response,
// which application/x-thing cannot: both would have the name JSON.
//
// This package holds the client and the net/http strict server. The strict
// server of every other backend is generated from the same specification into
// a package below this one, and servers_test.go sends each the same request:
// whether the body is decoded depends on the router.
package optionscontenttypesjson

//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen --config=config.yaml spec.yaml
