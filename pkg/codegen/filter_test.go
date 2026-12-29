package codegen

import (
	"fmt"
	"net/url"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFilterOperationsByTag(t *testing.T) {
	packageName := "testswagger"
	t.Run("include tags", func(t *testing.T) {
		opts := Configuration{
			PackageName: packageName,
			Generate: GenerateOptions{
				EchoServer:   true,
				Client:       true,
				Models:       true,
				EmbeddedSpec: true,
			},
			OutputOptions: OutputOptions{
				IncludeTags: []string{"hippo", "giraffe", "cat"},
			},
		}

		loader := openapi3.NewLoader()
		loader.IsExternalRefsAllowed = true

		// Get a spec from the test definition in this file:
		swagger, err := loader.LoadFromData([]byte(testOpenAPIDefinition))
		assert.NoError(t, err)

		// Run our code generation:
		code, err := Generate(swagger, opts)
		assert.NoError(t, err)
		assert.NotEmpty(t, code)
		assert.NotContains(t, code, `"/test/:name"`)
		assert.Contains(t, code, `"/cat"`)
	})

	t.Run("exclude tags", func(t *testing.T) {
		opts := Configuration{
			PackageName: packageName,
			Generate: GenerateOptions{
				EchoServer:   true,
				Client:       true,
				Models:       true,
				EmbeddedSpec: true,
			},
			OutputOptions: OutputOptions{
				ExcludeTags: []string{"hippo", "giraffe", "cat"},
			},
		}

		loader := openapi3.NewLoader()
		loader.IsExternalRefsAllowed = true

		// Get a spec from the test definition in this file:
		swagger, err := loader.LoadFromData([]byte(testOpenAPIDefinition))
		assert.NoError(t, err)

		// Run our code generation:
		code, err := Generate(swagger, opts)
		assert.NoError(t, err)
		assert.NotEmpty(t, code)
		assert.Contains(t, code, `"/test/:name"`)
		assert.NotContains(t, code, `"/cat"`)
	})
}

func TestFilterOperationsByOperationID(t *testing.T) {
	packageName := "testswagger"
	t.Run("include operation ids", func(t *testing.T) {
		opts := Configuration{
			PackageName: packageName,
			Generate: GenerateOptions{
				EchoServer:   true,
				Client:       true,
				Models:       true,
				EmbeddedSpec: true,
			},
			OutputOptions: OutputOptions{
				IncludeOperationIDs: []string{"getCatStatus"},
			},
		}

		loader := openapi3.NewLoader()
		loader.IsExternalRefsAllowed = true

		// Get a spec from the test definition in this file:
		swagger, err := loader.LoadFromData([]byte(testOpenAPIDefinition))
		assert.NoError(t, err)

		// Run our code generation:
		code, err := Generate(swagger, opts)
		assert.NoError(t, err)
		assert.NotEmpty(t, code)
		assert.NotContains(t, code, `"/test/:name"`)
		assert.Contains(t, code, `"/cat"`)
	})

	t.Run("exclude operation ids", func(t *testing.T) {
		opts := Configuration{
			PackageName: packageName,
			Generate: GenerateOptions{
				EchoServer:   true,
				Client:       true,
				Models:       true,
				EmbeddedSpec: true,
			},
			OutputOptions: OutputOptions{
				ExcludeOperationIDs: []string{"getCatStatus"},
			},
		}

		loader := openapi3.NewLoader()
		loader.IsExternalRefsAllowed = true

		// Get a spec from the test definition in this file:
		swagger, err := loader.LoadFromData([]byte(testOpenAPIDefinition))
		assert.NoError(t, err)

		// Run our code generation:
		code, err := Generate(swagger, opts)
		assert.NoError(t, err)
		assert.NotEmpty(t, code)
		assert.Contains(t, code, `"/test/:name"`)
		assert.NotContains(t, code, `"/cat"`)
	})
}

// TestExcludedSchemas checks which component schemas include-schemas leaves
// out: every one that is neither listed nor referenced, directly or not, by a
// listed one.
func TestExcludedSchemas(t *testing.T) {
	const spec30 = `
openapi: 3.0.3
info:
  title: Include schemas
  version: 1.0.0
paths: {}
components:
  schemas:
    Book:
      type: object
      properties:
        author:
          $ref: "#/components/schemas/Author"
        notes:
          type: object
          additionalProperties:
            $ref: "#/components/schemas/Note"
    Author:
      allOf:
        - $ref: "#/components/schemas/Person"
        - type: object
          properties:
            books:
              type: array
              items:
                $ref: "#/components/schemas/Book"
    Person:
      type: object
      properties:
        name:
          type: string
    Note:
      type: string
    Edition:
      $ref: "#/components/schemas/Book"
    Unrelated:
      type: object
      properties:
        author:
          $ref: "#/components/schemas/Author"
`

	tests := []struct {
		name         string
		spec         string
		include      []string
		wantExcluded []string
	}{
		{
			name:         "references are followed through properties, allOf, items, additionalProperties and cycles",
			spec:         spec30,
			include:      []string{"Book"},
			wantExcluded: []string{"Edition", "Unrelated"},
		},
		{
			name:         "a component that is a reference brings in what it refers to",
			spec:         spec30,
			include:      []string{"Edition"},
			wantExcluded: []string{"Unrelated"},
		},
		{
			name:         "a schema referenced by nothing listed is left out",
			spec:         spec30,
			include:      []string{"Person", "Note"},
			wantExcluded: []string{"Author", "Book", "Edition", "Unrelated"},
		},
		{
			// Since OpenAPI 3.1, the keywords next to a reference are a part of
			// the schema they are written in.
			name: "references next to a reference are followed",
			spec: `
openapi: 3.1.0
info:
  title: Include schemas
  version: 1.0.0
paths: {}
components:
  schemas:
    Base:
      type: object
      properties:
        parent:
          $ref: "#/components/schemas/Base"
    Target:
      type: string
    Container:
      $ref: "#/components/schemas/Base"
      propertyNames:
        $ref: "#/components/schemas/Target"
    Unused:
      type: string
`,
			include:      []string{"Container"},
			wantExcluded: []string{"Unused"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			swagger, err := openapi3.NewLoader().LoadFromData([]byte(tt.spec))
			require.NoError(t, err)

			excluded, err := excludedSchemas(swagger, OutputOptions{IncludeSchemas: tt.include})
			require.NoError(t, err)
			assert.Equal(t, tt.wantExcluded, excluded)
		})
	}

	t.Run("without include-schemas, exclude-schemas is returned as it is", func(t *testing.T) {
		swagger, err := openapi3.NewLoader().LoadFromData([]byte(spec30))
		require.NoError(t, err)

		excluded, err := excludedSchemas(swagger, OutputOptions{ExcludeSchemas: []string{"Note", "Missing"}})
		require.NoError(t, err)
		assert.Equal(t, []string{"Note", "Missing"}, excluded)
	})

	t.Run("names that components/schemas does not define are an error", func(t *testing.T) {
		swagger, err := openapi3.NewLoader().LoadFromData([]byte(spec30))
		require.NoError(t, err)

		_, err = excludedSchemas(swagger, OutputOptions{IncludeSchemas: []string{"Book", "Bok", "Autor"}})
		require.Error(t, err)
		assert.Contains(t, err.Error(), `"Bok", "Autor"`)
		assert.NotContains(t, err.Error(), `"Book"`)
	})

	t.Run("include-schemas and exclude-schemas together are an error", func(t *testing.T) {
		swagger, err := openapi3.NewLoader().LoadFromData([]byte(spec30))
		require.NoError(t, err)

		_, err = excludedSchemas(swagger, OutputOptions{
			IncludeSchemas: []string{"Book"},
			ExcludeSchemas: []string{"Note"},
		})
		require.ErrorIs(t, err, errIncludeAndExcludeSchemas)
	})

	// The references within another document are relative to it: Thing's
	// reference to Inner is to the Inner of other.yaml, which is generated
	// from that document, not to the Inner of this one.
	t.Run("references within another document are not followed", func(t *testing.T) {
		documents := map[string]string{
			"main.yaml": `
openapi: 3.0.3
info:
  title: Main
  version: 1.0.0
paths: {}
components:
  schemas:
    Holder:
      type: object
      properties:
        thing:
          $ref: "other.yaml#/components/schemas/Thing"
    Inner:
      type: string
`,
			"other.yaml": `
openapi: 3.0.3
info:
  title: Other
  version: 1.0.0
paths: {}
components:
  schemas:
    Thing:
      type: object
      properties:
        inner:
          $ref: "#/components/schemas/Inner"
    Inner:
      type: integer
`,
		}
		loader := openapi3.NewLoader()
		loader.IsExternalRefsAllowed = true
		loader.ReadFromURIFunc = func(_ *openapi3.Loader, location *url.URL) ([]byte, error) {
			document, ok := documents[location.Path]
			if !ok {
				return nil, fmt.Errorf("no such document: %s", location)
			}
			return []byte(document), nil
		}
		swagger, err := loader.LoadFromURI(&url.URL{Path: "main.yaml"})
		require.NoError(t, err)

		excluded, err := excludedSchemas(swagger, OutputOptions{IncludeSchemas: []string{"Holder"}})
		require.NoError(t, err)
		assert.Equal(t, []string{"Inner"}, excluded)
	})
}

// TestGenerateWithIncludeSchemas checks include-schemas from the spec to the
// generated code, and how it goes with pruning.
func TestGenerateWithIncludeSchemas(t *testing.T) {
	const spec = `
openapi: 3.0.3
info:
  title: Include schemas
  version: 1.0.0
paths:
  /books:
    get:
      operationId: listBooks
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Book"
components:
  schemas:
    Book:
      type: object
      properties:
        author:
          $ref: "#/components/schemas/Author"
    Author:
      type: object
      properties:
        name:
          type: string
    Magazine:
      type: object
      properties:
        title:
          type: string
`

	generate := func(t *testing.T, outputOptions OutputOptions) (string, error) {
		t.Helper()
		resetGlobalState(t)

		swagger, err := openapi3.NewLoader().LoadFromData([]byte(spec))
		require.NoError(t, err)

		return Generate(swagger, Configuration{
			PackageName:   "api",
			Generate:      GenerateOptions{Models: true},
			OutputOptions: outputOptions,
		})
	}

	t.Run("a listed schema and what it references are generated, and nothing else", func(t *testing.T) {
		code, err := generate(t, OutputOptions{
			SkipPrune:      true,
			IncludeSchemas: []string{"Book"},
		})
		require.NoError(t, err)
		assert.Contains(t, code, "type Book struct")
		assert.Contains(t, code, "type Author struct")
		assert.NotContains(t, code, "type Magazine struct")
	})

	t.Run("a listed schema that an operation references survives pruning", func(t *testing.T) {
		code, err := generate(t, OutputOptions{
			IncludeSchemas: []string{"Book"},
		})
		require.NoError(t, err)
		assert.Contains(t, code, "type Book struct")
		assert.Contains(t, code, "type Author struct")
	})

	t.Run("a listed schema that pruning removed is an error naming skip-prune", func(t *testing.T) {
		_, err := generate(t, OutputOptions{
			IncludeSchemas: []string{"Book", "Magazine"},
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), `"Magazine"`)
		assert.NotContains(t, err.Error(), `"Book"`)
		assert.Contains(t, err.Error(), "skip-prune")
	})

	t.Run("include-schemas and exclude-schemas together are an error", func(t *testing.T) {
		_, err := generate(t, OutputOptions{
			IncludeSchemas: []string{"Book"},
			ExcludeSchemas: []string{"Author"},
		})
		require.ErrorIs(t, err, errIncludeAndExcludeSchemas)
	})
}
