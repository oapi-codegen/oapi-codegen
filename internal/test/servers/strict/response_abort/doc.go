// Package responseabort verifies what a strict server does with a response
// that fails after its headers were sent: the error goes to
// ResponseAbortedHandlerFunc, which by default aborts the response, instead of
// to the handler that would append an error response to the body. It also
// covers the two ways to give a body in a media type the strict server doesn't
// encode: a reader, and the function of a ...WriterResponse. See issue #1647.
//
// One spec is generated for std-http (whose strict templates Chi and
// gorilla/mux share), Gin, Echo and Echo v5, and one test drives all four.
// Iris and Fiber have strict templates of their own, which are not changed.
package responseabort

//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen --config=stdhttp/config.yaml spec.yaml
//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen --config=gin/config.yaml spec.yaml
//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen --config=echo/config.yaml spec.yaml
//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen --config=echo5/config.yaml spec.yaml
