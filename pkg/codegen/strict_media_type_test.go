package codegen

import (
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const strictMediaTypeSpec = `openapi: "3.0.0"
info:
  title: patch
  version: 1.0.0
paths:
  /things:
    patch:
      operationId: patchThing
      requestBody:
        content:
          application/json:
            schema:
              $ref: '#/components/schemas/Thing'
          application/json-patch+json:
            schema:
              type: array
              items:
                type: object
                additionalProperties: true
      responses:
        '204':
          description: Patched
components:
  schemas:
    Thing:
      type: object
      properties:
        name:
          type: string
`

// TestStrictServerMultipleBodiesMediaTypeMatch verifies that a request body
// whose media type is a prefix of another declared media type (issue #2765:
// application/json vs application/json-patch+json) is dispatched by exact
// media type rather than HasPrefix in every strict server backend.
func TestStrictServerMultipleBodiesMediaTypeMatch(t *testing.T) {
	for name, generate := range map[string]GenerateOptions{
		"std-http": {StdHTTPServer: true, Strict: true},
		"echo":     {EchoServer: true, Strict: true},
		"echo5":    {Echo5Server: true, Strict: true},
		"fiber":    {FiberServer: true, Strict: true},
		"fiber-v3": {FiberV3Server: true, Strict: true},
		"gin":      {GinServer: true, Strict: true},
		"iris":     {IrisServer: true, Strict: true},
	} {
		t.Run(name, func(t *testing.T) {
			spec, err := openapi3.NewLoader().LoadFromData([]byte(strictMediaTypeSpec))
			require.NoError(t, err)
			cfg := Configuration{Generate: generate}
			cfg.OutputOptions.SkipFmt = true
			out, err := Generate(spec, cfg)
			require.NoError(t, err)

			assert.NotContains(t, out, `strings.HasPrefix(`)
			assert.Contains(t, out, `strings.EqualFold(strings.TrimSpace(strings.SplitN(`)
			assert.Contains(t, out, `"application/json"`)
			assert.Contains(t, out, `"application/json-patch+json"`)
			assert.Equal(t, 1, strings.Count(out, `"application/json"`))
		})
	}
}
