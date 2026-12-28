# Fiber v3 Server

> [!NOTE]
> Fiber v3 requires Go 1.25+.

For a Fiber v3 server, you will want a configuration file such as:

```yaml
# yaml-language-server: $schema=https://raw.githubusercontent.com/oapi-codegen/oapi-codegen/v2.9.0/configuration-schema.json
package: api
generate:
  fiber-v3-server: true
  models: true
output: gen.go
```

## Generated code

For instance, let's take this straightforward specification:

```yaml
openapi: "3.0.0"
info:
  version: 1.0.0
  title: Minimal ping API server
paths:
  /ping:
    get:
      responses:
        '200':
          description: pet response
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/Pong'
components:
  schemas:
    # base types
    Pong:
      type: object
      required:
        - ping
      properties:
        ping:
          type: string
          example: pong
```

This then generates code such as:

```go
// Pong defines model for Pong.
type Pong struct {
	Ping string `json:"ping"`
}

// ServerInterface represents all server handlers.
type ServerInterface interface {

	// (GET /ping)
	GetPing(c fiber.Ctx) error
}

// MiddlewareFunc is a middleware for the Fiber server.
type MiddlewareFunc fiber.Handler

// FiberServerOptions provides options for the Fiber server.
type FiberServerOptions struct {
	BaseURL     string
	Middlewares []MiddlewareFunc
}

// RegisterHandlers creates http.Handler with routing matching OpenAPI spec.
func RegisterHandlers(router fiber.Router, si ServerInterface) {
	RegisterHandlersWithOptions(router, si, FiberServerOptions{})
}
```

Note that unlike Fiber v2, handlers take `fiber.Ctx` (an interface) rather than `*fiber.Ctx`.

To implement this HTTP server, we need to write the following code in our [`api/impl.go`](../examples/minimal-server/fiberv3/api/impl.go):

```go
import (
	"net/http"

	"github.com/gofiber/fiber/v3"
)

// ensure that we've conformed to the `ServerInterface` with a compile-time check
var _ ServerInterface = (*Server)(nil)

type Server struct{}

func NewServer() Server {
	return Server{}
}

// (GET /ping)
func (Server) GetPing(ctx fiber.Ctx) error {
	resp := Pong{
		Ping: "pong",
	}

	return ctx.
		Status(http.StatusOK).
		JSON(resp)
}
```

Now we've got our implementation, we can then write the following code to wire it up and get a running server:

```go
import (
	"log"

	"github.com/gofiber/fiber/v3"
	"github.com/oapi-codegen/oapi-codegen/v2/examples/minimal-server/fiberv3/api"
)

func main() {
	// create a type that satisfies the `api.ServerInterface`, which contains an implementation of every operation from the generated code
	server := api.NewServer()

	app := fiber.New()

	api.RegisterHandlers(app, server)

	// And we serve HTTP until the world ends.
	log.Fatal(app.Listen("0.0.0.0:8080"))
}
```

> [!NOTE]
> This doesn't include [validation of incoming requests](../README.md#requestresponse-validation-middleware).

## JSON request bodies in other media types

A [strict server](../README.md#strict-server) leaves decoding a JSON request body to Fiber's `Bind().Body()`, which goes by the `Content-Type` of the request. It decodes `application/json` and the `application` media types with a `+json` suffix, such as `application/vnd.example+json`.

A media type which is JSON because [`output-options.content-types`](content-types.md) lists it under `JSON`, such as `application/x-thing`, is not among them. A request in it is answered with a 400 which says so:

```
Fiber's binder does not decode the request's Content-Type "application/x-thing"; the server needs a custom binder registered for it to accept the application/x-thing body this operation declares
```

To accept such requests, register a binder for the media type with the app:

```go
// thingBinder decodes application/x-thing request bodies, which are JSON.
type thingBinder struct{}

func (thingBinder) Name() string        { return "x-thing" }
func (thingBinder) MIMETypes() []string { return []string{"application/x-thing"} }
func (thingBinder) Parse(c fiber.Ctx, out any) error {
	return c.App().Config().JSONDecoder(c.Body(), out)
}

func main() {
	app := fiber.New()
	app.RegisterCustomBinder(thingBinder{})
	// ...
}
```

The [README](../README.md#servers-clients-and-media-types) has the rules of the other server backends.

## OpenAPI 3.2 custom HTTP methods

If your spec uses the OpenAPI 3.2 `query` operation (HTTP `QUERY`) or `additionalOperations`, the generated code registers those routes with `router.Add`. Fiber only accepts methods listed in its application config, and `RegisterHandlers` is handed an existing `fiber.Router`, so the application must be created with the custom methods enabled or route registration panics with `add: invalid http method`:

```go
app := fiber.New(fiber.Config{
	RequestMethods: append(slices.Clone(fiber.DefaultMethods), "QUERY"),
})

api.RegisterHandlers(app, server)
```
