package codegen

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// strictComponentResponseRefSpec is an operation that reaches
// components/responses entries through $ref.
func strictComponentResponseRefSpec(responseExtra, contents string) string {
	return `openapi: 3.0.3
info: {title: repro, version: "1.0.0"}
paths:
  /things:
    get:
      operationId: listThings
      responses:
        '400':
          $ref: '#/components/responses/BadRequest'
        '204':
          $ref: '#/components/responses/NoContent'
components:
  responses:
    NoContent:
      description: nothing
      x-go-name: Empty
    BadRequest:
      description: Invalid request
` + responseExtra + `      content:
` + contents
}

func generateStrict(t *testing.T, spec string, resolveCollisions bool) string {
	t.Helper()
	return generateSpec(t, spec, func(c *Configuration) {
		c.Generate = GenerateOptions{Models: true, StdHTTPServer: true, Strict: true}
		c.OutputOptions.ResolveTypeNameCollisions = resolveCollisions
	})
}

// TestStrictServerEmbedsComponentResponseEnvelopeByComponentName: the strict
// envelope of a components/responses entry is declared under the component's
// own name, so an operation that reaches it through $ref must embed that name
// even when x-go-name renames the response's model type (issue #2747) or the
// collision resolver renames it because the response has several JSON media
// types (issue #2746).
func TestStrictServerEmbedsComponentResponseEnvelopeByComponentName(t *testing.T) {
	jsonOnly := "        application/json:\n          schema:\n            type: object\n            properties:\n              message: {type: string}\n"
	t.Run("x-go-name on the component response", func(t *testing.T) {
		code := generateStrict(t, strictComponentResponseRefSpec("      x-go-name: RenamedBadRequest\n", jsonOnly), false)
		assert.Contains(t, code, "type BadRequestJSONResponse struct")
		assert.Contains(t, code, "type ListThings400JSONResponse struct{ BadRequestJSONResponse }")
		assert.NotContains(t, code, "RenamedBadRequestJSONResponse")
		assert.Contains(t, code, "type NoContentResponse struct")
		assert.Contains(t, code, "type ListThings204Response = NoContentResponse")
		assert.NotContains(t, code, "EmptyResponse")
	})
	t.Run("several JSON media types with resolve-type-name-collisions", func(t *testing.T) {
		multi := jsonOnly + "        application/problem+json:\n          schema:\n            type: object\n            properties:\n              title: {type: string}\n"
		code := generateStrict(t, strictComponentResponseRefSpec("", multi), true)
		require.Contains(t, code, "type BadRequestJSONResponse struct")
		assert.Contains(t, code, "type ListThings400JSONResponse struct{ BadRequestJSONResponse }")
		assert.Contains(t, code, "\tBadRequestApplicationProblemPlusJSONResponse\n}")
		assert.NotContains(t, code, "BadRequestResponseJSONJSONResponse")
		assert.NotContains(t, code, "BadRequestResponseJSONApplicationProblemPlusJSONResponse")
	})
}
