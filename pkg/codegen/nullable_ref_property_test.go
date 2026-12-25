package codegen

import (
	"regexp"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestNullableRefProperty covers `nullable: true` written next to a $ref
// property. kin-openapi keeps those siblings beside the reference instead of
// merging them into the referenced schema, so the generator has to read them
// from the reference site. The referenced component must stay non-nullable
// for every other property that points at it.
func TestNullableRefProperty(t *testing.T) {
	const spec = `
openapi: 3.0.3
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    String:
      type: string
    Thing:
      type: object
      properties:
        x:
          $ref: "#/components/schemas/String"
          nullable: true
        y:
          $ref: "#/components/schemas/String"
      required: [x, y]
    Plain:
      type: object
      properties:
        x:
          $ref: "#/components/schemas/String"
      required: [x]
`

	resetGlobalState(t)

	swagger, err := openapi3.NewLoader().LoadFromData([]byte(spec))
	require.NoError(t, err)

	code, err := Generate(swagger, Configuration{
		PackageName:   "api",
		Generate:      GenerateOptions{Models: true},
		OutputOptions: OutputOptions{SkipPrune: true},
	})
	require.NoError(t, err)

	// structBody returns the fields of struct typeName.
	structBody := func(t *testing.T, typeName string) string {
		t.Helper()
		m := regexp.MustCompile(`(?s)type ` + typeName + ` struct \{\n(.*?)\n\}`).FindStringSubmatch(code)
		require.NotNil(t, m, "no struct %s in generated code", typeName)
		return m[1]
	}

	body := structBody(t, "Thing")
	assert.Regexp(t, regexp.MustCompile(`\bX\s+\*String\s+`+"`"+`json:"x"`), body,
		"ref-site nullable: true must make the required property a pointer")
	assert.Regexp(t, regexp.MustCompile(`\bY\s+String\s+`+"`"+`json:"y"`), body,
		"sibling property referencing the same schema must stay non-nullable")

	// Control: the same required ref property without nullable.
	plain := structBody(t, "Plain")
	assert.Regexp(t, regexp.MustCompile(`\bX\s+String\s+`+"`"+`json:"x"`), plain,
		"required ref property without nullable must stay a value")
}
