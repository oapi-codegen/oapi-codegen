# Echo Server

> [!NOTE]
> This page covers Echo v4. Echo v5 is also supported — see the [Echo v5 documentation](echo5-server.md).

For an Echo server, you will want a configuration file such as:

```yaml
# yaml-language-server: $schema=https://raw.githubusercontent.com/oapi-codegen/oapi-codegen/v2.9.0/configuration-schema.json
package: api
generate:
  echo-server: true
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
	GetPing(ctx echo.Context) error
}

// This is a simple interface which specifies echo.Route addition functions which
// are present on both echo.Echo and echo.Group, since we want to allow using
// either of them for path registration
type EchoRouter interface {
	// ...
	GET(path string, h echo.HandlerFunc, m ...echo.MiddlewareFunc) *echo.Route
	// ...
}

// RegisterHandlers adds each server route to the EchoRouter.
func RegisterHandlers(router EchoRouter, si ServerInterface) {
	RegisterHandlersWithBaseURL(router, si, "")
}

// Registers handlers, and prepends BaseURL to the paths, so that the paths
// can be served under a prefix.
func RegisterHandlersWithBaseURL(router EchoRouter, si ServerInterface, baseURL string) {
	// ...

	router.GET(baseURL+"/ping", wrapper.GetPing)

}
```

To implement this HTTP server, we need to write the following code in our [`api/impl.go`](../examples/minimal-server/echo/api/impl.go):

```go
import (
	"net/http"

	"github.com/labstack/echo/v4"
)

// optional code omitted

type Server struct{}

func NewServer() Server {
	return Server{}
}

// (GET /ping)
func (Server) GetPing(ctx echo.Context) error {
	resp := Pong{
		Ping: "pong",
	}

	return ctx.JSON(http.StatusOK, resp)
}
```

Now we've got our implementation, we can then write the following code to wire it up and get a running server:

```go
import (
	"log"

	"github.com/oapi-codegen/oapi-codegen/v2/examples/minimal-server/echo/api"
	"github.com/labstack/echo/v4"
)

func main() {
	// create a type that satisfies the `api.ServerInterface`, which contains an implementation of every operation from the generated code
	server := api.NewServer()

	e := echo.New()

	api.RegisterHandlers(e, server)

	// And we serve HTTP until the world ends.
	log.Fatal(e.Start("0.0.0.0:8080"))
}
```

> [!NOTE]
> This doesn't include [validation of incoming requests](../README.md#requestresponse-validation-middleware).

## JSON request bodies in other media types

`oapi-codegen` treats every media type with a `+json` suffix, such as `application/vnd.example+json`, as JSON, and a [strict server](../README.md#strict-server) takes a typed request body for it. The strict server leaves decoding to the `Binder` of the Echo instance, and Echo's own binder decodes `application/json` alone. A request in any other JSON media type is answered with a 415 which says so:

```json
{"message":"Echo's binder does not decode the request's Content-Type \"application/vnd.example+json\"; the server needs an echo.Binder that decodes it to accept the application/vnd.example+json body this operation declares"}
```

To accept such requests, give the Echo instance a binder which decodes them:

```go
// jsonBinder decodes request bodies with a +json suffix, which Echo's own
// binder refuses.
type jsonBinder struct{ echo.DefaultBinder }

func (b *jsonBinder) Bind(i any, c echo.Context) error {
	mediaType, _, _ := strings.Cut(c.Request().Header.Get(echo.HeaderContentType), ";")
	if !strings.HasSuffix(strings.TrimSpace(mediaType), "+json") {
		// Bind the body alone. DefaultBinder.Bind would bind path and query
		// parameters into it as well.
		return b.BindBody(c, i)
	}
	err := c.Echo().JSONSerializer.Deserialize(c, i)
	var httpError *echo.HTTPError
	if err != nil && !errors.As(err, &httpError) {
		return echo.NewHTTPError(http.StatusBadRequest, err.Error()).SetInternal(err)
	}
	return err
}

func main() {
	e := echo.New()
	e.Binder = &jsonBinder{}
	// ...
}
```

A media type which is JSON because [`output-options.content-types`](content-types.md) lists it under `JSON`, such as `application/x-thing`, is refused in the same way. Have the binder compare the media type with yours where this one looks for the `+json` suffix.

The binder serves every handler of the Echo instance. This one binds the request body and nothing else, which is what the strict server needs. Handlers of your own which call `Bind` to read path or query parameters need a binder that does that too.

The [README](../README.md#servers-clients-and-media-types) has the rules of the other server backends.
