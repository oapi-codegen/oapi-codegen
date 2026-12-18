// Package serversstrictmulticontentfiber is a compile-only check that strict-server +
// fiber-server codegen handles a response with multiple content types that share a base
// media type but differ by media-type parameters (application/json vs
// application/json; profile="Foo"/"Bar").
//
// issue #1529 (strict-fiber): client + models + embedded-spec + fiber-server + strict-server.
// issue #1858: a request body with two media types that the strict server passes
// on as an io.Reader (image/jpeg and image/png) declares one Body field.
package serversstrictmulticontentfiber

//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen --config=config.yaml spec.yaml
