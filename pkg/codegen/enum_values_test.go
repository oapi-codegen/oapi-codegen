package codegen

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestEnumValuesFunction(t *testing.T) {
	const specYAML = `
openapi: 3.0.3
info:
  title: Enum Values Test
  version: "1.0.0"
servers:
  - url: https://{env}.example.com
    x-go-name: Api
    variables:
      env:
        default: prod
        enum:
          - dev
          - staging
          - prod
components:
  schemas:
    Status:
      type: string
      enum:
        - pending
        - active
        - closed
    StatusValues:
      type: array
      items:
        $ref: '#/components/schemas/Status'
    Priority:
      type: integer
      enum:
        - 1
        - 2
        - 3
    Ratio:
      type: number
      enum:
        - 0.5
        - 1.0
    Flag:
      type: boolean
      enum:
        - true
        - false
    ColorA:
      type: string
      enum:
        - red
        - green
    ColorB:
      type: string
      enum:
        - red
        - blue
    FieldKind:
      type: string
      enum:
        - keys
        - values
    Item:
      type: object
      properties:
        kind:
          type: string
          enum:
            - book
            - movie
`

	t.Run("disabled by default", func(t *testing.T) {
		code := generateFromSpec(t, specYAML, Configuration{
			PackageName: "enumtest",
			Generate: GenerateOptions{
				Models:     true,
				ServerURLs: true,
			},
			OutputOptions: OutputOptions{
				SkipPrune: true,
			},
		})

		assert.NotContains(t, code, "Values() []")
		assert.Contains(t, code, "func (e Status) Valid() bool")
	})

	t.Run("enabled generates Values method for all enum kinds without package-level collisions", func(t *testing.T) {
		code := generateFromSpec(t, specYAML, Configuration{
			PackageName: "enumtest",
			Generate: GenerateOptions{
				Models:     true,
				ServerURLs: true,
			},
			Compatibility: CompatibilityOptions{
				AlwaysPrefixEnumValues: true,
			},
			OutputOptions: OutputOptions{
				SkipPrune:          true,
				EnumValuesFunction: true,
			},
		})

		assert.Contains(t, code, "func (Status) Values() []Status")
		assert.Contains(t, code, "func (Priority) Values() []Priority")
		assert.Contains(t, code, "func (Ratio) Values() []Ratio")
		assert.Contains(t, code, "func (Flag) Values() []Flag")
		assert.Contains(t, code, "func (ColorA) Values() []ColorA")
		assert.Contains(t, code, "func (ColorB) Values() []ColorB")
		assert.Contains(t, code, "func (FieldKind) Values() []FieldKind")
		assert.Contains(t, code, "func (ItemKind) Values() []ItemKind")
		assert.Contains(t, code, "func (ApiEnvVariable) Values() []ApiEnvVariable")
		assert.Contains(t, code, "func (e Status) Valid() bool")

		// Prefixed constants including FieldKindValues and sibling StatusValues type coexist cleanly.
		assert.Contains(t, code, "type StatusValues = []Status")
		assert.Contains(t, code, "FieldKindValues")
		assert.Contains(t, code, "ColorAGreen")
		assert.Contains(t, code, "ColorARed")
		assert.Contains(t, code, "ColorBBlue")
		assert.Contains(t, code, "ColorBRed")
	})

	t.Run("works independently of skip-enum-validate", func(t *testing.T) {
		code := generateFromSpec(t, specYAML, Configuration{
			PackageName: "enumtest",
			Generate: GenerateOptions{
				Models: true,
			},
			OutputOptions: OutputOptions{
				SkipPrune:          true,
				SkipEnumValidate:   true,
				EnumValuesFunction: true,
			},
		})

		assert.NotContains(t, code, "Valid() bool")
		assert.Contains(t, code, "func (Status) Values() []Status")
		assert.Contains(t, code, "func (Priority) Values() []Priority")
	})

	t.Run("works with OpenAPI 3.1 enum-via-oneOf", func(t *testing.T) {
		const spec31 = `
openapi: 3.1.0
info:
  title: Enum via oneOf
  version: "1.0.0"
components:
  schemas:
    Role:
      type: string
      oneOf:
        - const: admin
          title: Admin
        - const: viewer
          title: Viewer
`
		code := generateFromSpec(t, spec31, Configuration{
			PackageName: "enumtest",
			Generate: GenerateOptions{
				Models: true,
			},
			OutputOptions: OutputOptions{
				SkipPrune:          true,
				EnumValuesFunction: true,
			},
		})

		assert.Contains(t, code, "func (Role) Values() []Role")
	})

	t.Run("skip-fmt emits clean whitespace", func(t *testing.T) {
		const miniSpec = `
openapi: 3.0.3
info:
  title: Whitespace Test
  version: "1.0.0"
components:
  schemas:
    Status:
      type: string
      enum:
        - active
        - closed
`
		code := generateFromSpec(t, miniSpec, Configuration{
			PackageName: "enumtest",
			Generate: GenerateOptions{
				Models: true,
			},
			OutputOptions: OutputOptions{
				SkipPrune:          true,
				SkipFmt:            true,
				EnumValuesFunction: true,
			},
		})

		const expected = "}\n\n// Values returns a new slice containing all defined values of the Status enum.\nfunc (Status) Values() []Status {\n    return []Status{\n        Active,\n        Closed,\n    }\n}\n"
		assert.Contains(t, code, expected)
		assert.NotContains(t, code, "        \n")
	})
}
