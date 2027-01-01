// Copyright 2019 DeepMap, Inc.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.
package codegen

import (
	"fmt"
	"net/url"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestToCamelCase(t *testing.T) {
	tests := []struct {
		str  string
		want string
	}{{
		str:  "",
		want: "",
	}, {
		str:  " foo_bar ",
		want: "FooBar",
	}, {
		str:  "hi hello-hey-hallo",
		want: "HiHelloHeyHallo",
	}, {
		str:  "foo#bar",
		want: "FooBar",
	}, {
		str:  "foo2bar",
		want: "Foo2bar",
	}, {
		// Test that each substitution works
		str:  "word.word-WORD+Word_word~word(Word)Word{Word}Word[Word]Word:Word;",
		want: "WordWordWORDWordWordWordWordWordWordWordWordWordWord",
	}, {
		// Make sure numbers don't interact in a funny way.
		str:  "number-1234",
		want: "Number1234",
	},
	}
	for i := range tests {
		tt := tests[i]
		t.Run(tt.str, func(t *testing.T) {
			require.Equal(t, tt.want, ToCamelCase(tt.str))
		})
	}
}

func TestToCamelCaseWithDigits(t *testing.T) {
	tests := []struct {
		str  string
		want string
	}{{
		str:  "",
		want: "",
	}, {
		str:  " foo_bar ",
		want: "FooBar",
	}, {
		str:  "hi hello-hey-hallo",
		want: "HiHelloHeyHallo",
	}, {
		str:  "foo#bar",
		want: "FooBar",
	}, {
		str:  "foo2bar",
		want: "Foo2Bar",
	}, {
		str:  "пир2пир",
		want: "Пир2Пир",
	}, {
		// Test that each substitution works
		str:  "word.word3word-WORD+Word_word~word(Word)Word{Word}Word[Word]Word:Word;",
		want: "WordWord3WordWORDWordWordWordWordWordWordWordWordWordWord",
	}, {
		// Make sure numbers don't interact in a funny way.
		str:  "number-1234",
		want: "Number1234",
	},
	}
	for i := range tests {
		tt := tests[i]
		t.Run(tt.str, func(t *testing.T) {
			require.Equal(t, tt.want, ToCamelCaseWithDigits(tt.str))
		})
	}
}

func TestToCamelCaseWithInitialisms(t *testing.T) {
	resetGlobalState(t)

	tests := []struct {
		str  string
		want string
	}{{
		str:  "",
		want: "",
	}, {
		str:  "hello",
		want: "Hello",
	}, {
		str:  "DBError",
		want: "DBError",
	}, {
		str:  "httpOperationId",
		want: "HTTPOperationID",
	}, {
		str:  "OperationId",
		want: "OperationID",
	}, {
		str:  "peer2peer",
		want: "Peer2Peer",
	}, {
		str:  "makeUtf8",
		want: "MakeUTF8",
	}, {
		str:  "utf8Hello",
		want: "UTF8Hello",
	}, {
		str:  "myDBError",
		want: "MyDBError",
	}, {
		str:  " DbLayer ",
		want: "DBLayer",
	}, {
		str:  "FindPetById",
		want: "FindPetByID",
	}, {
		str:  "MyHttpUrl",
		want: "MyHTTPURL",
	}, {
		str:  "find_user_by_uuid",
		want: "FindUserByUUID",
	}, {
		str:  "HelloПриветWorldМир42",
		want: "HelloПриветWorldМир42",
	}, {
		str:  "пир2пир",
		want: "Пир2Пир",
	}}
	for i := range tests {
		tt := tests[i]
		t.Run(tt.str, func(t *testing.T) {
			require.Equal(t, tt.want, ToCamelCaseWithInitialisms(tt.str))
		})
	}
}

func TestSortedSchemaKeysWithXOrder(t *testing.T) {
	withOrder := func(i float64) *openapi3.SchemaRef {
		return &openapi3.SchemaRef{
			Value: &openapi3.Schema{
				Extensions: map[string]any{"x-order": i},
			},
		}
	}
	dict := map[string]*openapi3.SchemaRef{
		"first":            withOrder(1),
		"minusTenth":       withOrder(-10),
		"zero":             withOrder(0),
		"minusHundredth_2": withOrder(-100),
		"minusHundredth_1": withOrder(-100),
		"afterFirst":       withOrder(2),
		"last":             withOrder(100),
		"middleA":          nil,
		"middleB":          nil,
		"middleC":          nil,
	}

	expected := []string{"minusHundredth_1", "minusHundredth_2", "minusTenth", "zero", "first", "afterFirst", "middleA", "middleB", "middleC", "last"}

	assert.EqualValues(t, expected, SortedSchemaKeys(dict), "Keys are not sorted properly")
}

func TestSortedSchemaKeysWithXOrderFromParsed(t *testing.T) {
	rawSpec := `---
components:
  schemas:
    AlwaysLast:
      type: string
      x-order: 100000
    DateInterval:
      type: object
      required:
        - name
      properties:
        end:
          type: string
          format: date
          x-order: 2
        start:
          type: string
          format: date
          x-order: 1
  `

	loader := openapi3.NewLoader()
	spec, err := loader.LoadFromData([]byte(rawSpec))
	require.NoError(t, err)
	require.NotNil(t, spec.Components)
	require.NotNil(t, spec.Components.Schemas)

	t.Run("for the top-level schemas", func(t *testing.T) {
		expected := []string{"DateInterval", "AlwaysLast"}

		actual := SortedSchemaKeys(spec.Components.Schemas)

		assert.EqualValues(t, expected, actual)
	})

	t.Run("for DateInterval's keys", func(t *testing.T) {
		schemas, found := spec.Components.Schemas["DateInterval"]
		require.True(t, found, "did not find `#/components/schemas/DateInterval`")

		expected := []string{"start", "end"}

		actual := SortedSchemaKeys(schemas.Value.Properties)

		assert.EqualValues(t, expected, actual, "Keys are not sorted properly")
	})

}

func TestRefPathToGoType(t *testing.T) {
	resetGlobalState(t)
	globalState.spec = &openapi3.T{}
	globalState.importMapping = constructImportMapping(
		map[string]string{
			"doc.json":                    "externalref0",
			"http://deepmap.com/doc.json": "externalref1",
			// using the "current package" mapping
			"dj-current-package.yml": "-",
		},
	)

	tests := []struct {
		name   string
		path   string
		goType string
		// errContains is a part of the error for a path without a goType.
		errContains string
	}{
		{
			name:   "local-schemas",
			path:   "#/components/schemas/Foo",
			goType: "Foo",
		},
		{
			name:   "local-parameters",
			path:   "#/components/parameters/foo_bar",
			goType: "FooBar",
		},
		{
			name:   "local-responses",
			path:   "#/components/responses/wibble",
			goType: "Wibble",
		},
		{
			name:   "local-mapped-current-package",
			path:   "dj-current-package.yml#/components/schemas/Foo",
			goType: "Foo",
		},
		{
			name:   "remote-root",
			path:   "doc.json#/foo",
			goType: "externalRef0.Foo",
		},
		{
			name:   "remote-pathed",
			path:   "doc.json#/components/parameters/foo",
			goType: "externalRef0.Foo",
		},
		{
			name:   "url-root",
			path:   "http://deepmap.com/doc.json#/foo_bar",
			goType: "externalRef1.FooBar",
		},
		{
			name:   "url-pathed",
			path:   "http://deepmap.com/doc.json#/components/parameters/foo_bar",
			goType: "externalRef1.FooBar",
		},
		{
			name: "local-too-deep",
			path: "#/components/parameters/foo/components/bar",
		},
		{
			name: "remote-too-deep",
			path: "doc.json#/components/parameters/foo/foo_bar",
		},
		{
			name: "url-too-deep",
			path: "http://deepmap.com/doc.json#/components/parameters/foo/foo_bar",
		},
		{
			name:        "local-property-of-schema",
			path:        "#/components/schemas/Sample/properties/field",
			errContains: `"#/components/schemas/Sample/properties/field" points inside a component or inside the paths`,
		},
		{
			name:        "local-response-in-paths",
			path:        "#/paths/~1me~1/put/responses/400",
			errContains: "define what it points to as a component of its own",
		},
		{
			name:        "remote-property-of-schema",
			path:        "doc.json#/components/schemas/Sample/properties/field",
			errContains: "points inside a component or inside the paths",
		},
		{
			name:        "local-extension",
			path:        "#/x-defs/Foo",
			errContains: `"#/x-defs/Foo" does not point to a component, and only a component has a Go type: a reference has to look like #/components/<section>/<name>`,
		},
		{
			name:        "remote-not-a-component",
			path:        "doc.json#/foo/bar",
			errContains: "or #/<name> in another file",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			goType, err := RefPathToGoType(tc.path)
			if tc.goType == "" {
				assert.ErrorContains(t, err, tc.errContains)
				return
			}

			assert.NoError(t, err)
			assert.Equal(t, tc.goType, goType)
		})
	}
}

func TestIsWholeDocumentReference(t *testing.T) {
	assert.Equal(t, false, IsWholeDocumentReference(""))
	assert.Equal(t, false, IsWholeDocumentReference("#/components/schemas/Foo"))
	assert.Equal(t, false, IsWholeDocumentReference("doc.json#/components/schemas/Foo"))
	assert.Equal(t, true, IsWholeDocumentReference("doc.json"))
	assert.Equal(t, true, IsWholeDocumentReference("../doc.json"))
	assert.Equal(t, false, IsWholeDocumentReference("http://deepmap.com/doc.json#/components/parameters/foo_bar"))
	assert.Equal(t, true, IsWholeDocumentReference("http://deepmap.com/doc.json"))
}

func TestIsGoTypeReference(t *testing.T) {
	assert.Equal(t, false, IsGoTypeReference(""))
	assert.Equal(t, true, IsGoTypeReference("#/components/schemas/Foo"))
	assert.Equal(t, true, IsGoTypeReference("doc.json#/components/schemas/Foo"))
	assert.Equal(t, false, IsGoTypeReference("doc.json"))
	assert.Equal(t, false, IsGoTypeReference("../doc.json"))
	assert.Equal(t, true, IsGoTypeReference("http://deepmap.com/doc.json#/components/parameters/foo_bar"))
	assert.Equal(t, false, IsGoTypeReference("http://deepmap.com/doc.json"))
}

func TestSwaggerUriToIrisUri(t *testing.T) {
	assert.Equal(t, "/path", SwaggerUriToIrisUri("/path"))
	assert.Equal(t, "/path/:arg", SwaggerUriToIrisUri("/path/{arg}"))
	assert.Equal(t, "/path/:arg1/:arg2", SwaggerUriToIrisUri("/path/{arg1}/{arg2}"))
	assert.Equal(t, "/path/:arg1/:arg2/foo", SwaggerUriToIrisUri("/path/{arg1}/{arg2}/foo"))

	// Make sure all the exploded and alternate formats match too
	assert.Equal(t, "/path/:arg/foo", SwaggerUriToIrisUri("/path/{arg}/foo"))
	assert.Equal(t, "/path/:arg/foo", SwaggerUriToIrisUri("/path/{arg*}/foo"))
	assert.Equal(t, "/path/:arg/foo", SwaggerUriToIrisUri("/path/{.arg}/foo"))
	assert.Equal(t, "/path/:arg/foo", SwaggerUriToIrisUri("/path/{.arg*}/foo"))
	assert.Equal(t, "/path/:arg/foo", SwaggerUriToIrisUri("/path/{;arg}/foo"))
	assert.Equal(t, "/path/:arg/foo", SwaggerUriToIrisUri("/path/{;arg*}/foo"))
	assert.Equal(t, "/path/:arg/foo", SwaggerUriToIrisUri("/path/{?arg}/foo"))
	assert.Equal(t, "/path/:arg/foo", SwaggerUriToIrisUri("/path/{?arg*}/foo"))
}

func TestSwaggerUriToEchoUri(t *testing.T) {
	assert.Equal(t, "/path", SwaggerUriToEchoUri("/path"))
	assert.Equal(t, "/path/:arg", SwaggerUriToEchoUri("/path/{arg}"))
	assert.Equal(t, "/path/:arg1/:arg2", SwaggerUriToEchoUri("/path/{arg1}/{arg2}"))
	assert.Equal(t, "/path/:arg1/:arg2/foo", SwaggerUriToEchoUri("/path/{arg1}/{arg2}/foo"))

	// Make sure all the exploded and alternate formats match too
	assert.Equal(t, "/path/:arg/foo", SwaggerUriToEchoUri("/path/{arg}/foo"))
	assert.Equal(t, "/path/:arg/foo", SwaggerUriToEchoUri("/path/{arg*}/foo"))
	assert.Equal(t, "/path/:arg/foo", SwaggerUriToEchoUri("/path/{.arg}/foo"))
	assert.Equal(t, "/path/:arg/foo", SwaggerUriToEchoUri("/path/{.arg*}/foo"))
	assert.Equal(t, "/path/:arg/foo", SwaggerUriToEchoUri("/path/{;arg}/foo"))
	assert.Equal(t, "/path/:arg/foo", SwaggerUriToEchoUri("/path/{;arg*}/foo"))
	assert.Equal(t, "/path/:arg/foo", SwaggerUriToEchoUri("/path/{?arg}/foo"))
	assert.Equal(t, "/path/:arg/foo", SwaggerUriToEchoUri("/path/{?arg*}/foo"))

	// Make sure literal colons are escaped (issue #1726)
	assert.Equal(t, `/path\:foo`, SwaggerUriToEchoUri("/path:foo"))
	assert.Equal(t, `/path/:arg\:foo`, SwaggerUriToEchoUri("/path/{arg}:foo"))
}

func TestSwaggerUriToGinUri(t *testing.T) {
	assert.Equal(t, "/path", SwaggerUriToGinUri("/path"))
	assert.Equal(t, "/path/:arg", SwaggerUriToGinUri("/path/{arg}"))
	assert.Equal(t, "/path/:arg1/:arg2", SwaggerUriToGinUri("/path/{arg1}/{arg2}"))
	assert.Equal(t, "/path/:arg1/:arg2/foo", SwaggerUriToGinUri("/path/{arg1}/{arg2}/foo"))

	// Make sure all the exploded and alternate formats match too
	assert.Equal(t, "/path/:arg/foo", SwaggerUriToGinUri("/path/{arg}/foo"))
	assert.Equal(t, "/path/:arg/foo", SwaggerUriToGinUri("/path/{arg*}/foo"))
	assert.Equal(t, "/path/:arg/foo", SwaggerUriToGinUri("/path/{.arg}/foo"))
	assert.Equal(t, "/path/:arg/foo", SwaggerUriToGinUri("/path/{.arg*}/foo"))
	assert.Equal(t, "/path/:arg/foo", SwaggerUriToGinUri("/path/{;arg}/foo"))
	assert.Equal(t, "/path/:arg/foo", SwaggerUriToGinUri("/path/{;arg*}/foo"))
	assert.Equal(t, "/path/:arg/foo", SwaggerUriToGinUri("/path/{?arg}/foo"))
	assert.Equal(t, "/path/:arg/foo", SwaggerUriToGinUri("/path/{?arg*}/foo"))

	// Make sure literal colons are escaped (issue #1726)
	assert.Equal(t, `/path\:foo`, SwaggerUriToGinUri("/path:foo"))
	assert.Equal(t, `/path/:arg\:foo`, SwaggerUriToGinUri("/path/{arg}:foo"))
}

func TestSwaggerUriToGorillaUri(t *testing.T) { // TODO
	assert.Equal(t, "/path", SwaggerUriToGorillaUri("/path"))
	assert.Equal(t, "/path/{arg}", SwaggerUriToGorillaUri("/path/{arg}"))
	assert.Equal(t, "/path/{arg1}/{arg2}", SwaggerUriToGorillaUri("/path/{arg1}/{arg2}"))
	assert.Equal(t, "/path/{arg1}/{arg2}/foo", SwaggerUriToGorillaUri("/path/{arg1}/{arg2}/foo"))

	// Make sure all the exploded and alternate formats match too
	assert.Equal(t, "/path/{arg}/foo", SwaggerUriToGorillaUri("/path/{arg}/foo"))
	assert.Equal(t, "/path/{arg}/foo", SwaggerUriToGorillaUri("/path/{arg*}/foo"))
	assert.Equal(t, "/path/{arg}/foo", SwaggerUriToGorillaUri("/path/{.arg}/foo"))
	assert.Equal(t, "/path/{arg}/foo", SwaggerUriToGorillaUri("/path/{.arg*}/foo"))
	assert.Equal(t, "/path/{arg}/foo", SwaggerUriToGorillaUri("/path/{;arg}/foo"))
	assert.Equal(t, "/path/{arg}/foo", SwaggerUriToGorillaUri("/path/{;arg*}/foo"))
	assert.Equal(t, "/path/{arg}/foo", SwaggerUriToGorillaUri("/path/{?arg}/foo"))
	assert.Equal(t, "/path/{arg}/foo", SwaggerUriToGorillaUri("/path/{?arg*}/foo"))
}

func TestSwaggerUriToFiberUri(t *testing.T) {
	assert.Equal(t, "/path", SwaggerUriToFiberUri("/path"))
	assert.Equal(t, "/path/:arg", SwaggerUriToFiberUri("/path/{arg}"))
	assert.Equal(t, "/path/:arg1/:arg2", SwaggerUriToFiberUri("/path/{arg1}/{arg2}"))
	assert.Equal(t, "/path/:arg1/:arg2/foo", SwaggerUriToFiberUri("/path/{arg1}/{arg2}/foo"))

	// Make sure all the exploded and alternate formats match too
	assert.Equal(t, "/path/:arg/foo", SwaggerUriToFiberUri("/path/{arg}/foo"))
	assert.Equal(t, "/path/:arg/foo", SwaggerUriToFiberUri("/path/{arg*}/foo"))
	assert.Equal(t, "/path/:arg/foo", SwaggerUriToFiberUri("/path/{.arg}/foo"))
	assert.Equal(t, "/path/:arg/foo", SwaggerUriToFiberUri("/path/{.arg*}/foo"))
	assert.Equal(t, "/path/:arg/foo", SwaggerUriToFiberUri("/path/{;arg}/foo"))
	assert.Equal(t, "/path/:arg/foo", SwaggerUriToFiberUri("/path/{;arg*}/foo"))
	assert.Equal(t, "/path/:arg/foo", SwaggerUriToFiberUri("/path/{?arg}/foo"))
	assert.Equal(t, "/path/:arg/foo", SwaggerUriToFiberUri("/path/{?arg*}/foo"))

	// Make sure literal colons are escaped (issue #1726)
	assert.Equal(t, `/path\:foo`, SwaggerUriToFiberUri("/path:foo"))
	assert.Equal(t, `/path/:arg\:foo`, SwaggerUriToFiberUri("/path/{arg}:foo"))
}

func TestSwaggerUriToChiUri(t *testing.T) {
	assert.Equal(t, "/path", SwaggerUriToChiUri("/path"))
	assert.Equal(t, "/path/{arg}", SwaggerUriToChiUri("/path/{arg}"))
	assert.Equal(t, "/path/{arg1}/{arg2}", SwaggerUriToChiUri("/path/{arg1}/{arg2}"))
	assert.Equal(t, "/path/{arg1}/{arg2}/foo", SwaggerUriToChiUri("/path/{arg1}/{arg2}/foo"))

	// Make sure all the exploded and alternate formats match too
	assert.Equal(t, "/path/{arg}/foo", SwaggerUriToChiUri("/path/{arg}/foo"))
	assert.Equal(t, "/path/{arg}/foo", SwaggerUriToChiUri("/path/{arg*}/foo"))
	assert.Equal(t, "/path/{arg}/foo", SwaggerUriToChiUri("/path/{.arg}/foo"))
	assert.Equal(t, "/path/{arg}/foo", SwaggerUriToChiUri("/path/{.arg*}/foo"))
	assert.Equal(t, "/path/{arg}/foo", SwaggerUriToChiUri("/path/{;arg}/foo"))
	assert.Equal(t, "/path/{arg}/foo", SwaggerUriToChiUri("/path/{;arg*}/foo"))
	assert.Equal(t, "/path/{arg}/foo", SwaggerUriToChiUri("/path/{?arg}/foo"))
	assert.Equal(t, "/path/{arg}/foo", SwaggerUriToChiUri("/path/{?arg*}/foo"))
}

func TestSwaggerUriToStdHttpUriUri(t *testing.T) {
	assert.Equal(t, "/{$}", SwaggerUriToStdHttpUri("/"))
	assert.Equal(t, "/path", SwaggerUriToStdHttpUri("/path"))
	assert.Equal(t, "/path/{arg}", SwaggerUriToStdHttpUri("/path/{arg}"))
	assert.Equal(t, "/path/{arg1}/{arg2}", SwaggerUriToStdHttpUri("/path/{arg1}/{arg2}"))
	assert.Equal(t, "/path/{arg1}/{arg2}/foo", SwaggerUriToStdHttpUri("/path/{arg1}/{arg2}/foo"))

	// Make sure all the exploded and alternate formats match too
	assert.Equal(t, "/path/{arg}/foo", SwaggerUriToStdHttpUri("/path/{arg}/foo"))
	assert.Equal(t, "/path/{arg}/foo", SwaggerUriToStdHttpUri("/path/{arg*}/foo"))
	assert.Equal(t, "/path/{arg}/foo", SwaggerUriToStdHttpUri("/path/{.arg}/foo"))
	assert.Equal(t, "/path/{arg}/foo", SwaggerUriToStdHttpUri("/path/{.arg*}/foo"))
	assert.Equal(t, "/path/{arg}/foo", SwaggerUriToStdHttpUri("/path/{;arg}/foo"))
	assert.Equal(t, "/path/{arg}/foo", SwaggerUriToStdHttpUri("/path/{;arg*}/foo"))
	assert.Equal(t, "/path/{arg}/foo", SwaggerUriToStdHttpUri("/path/{?arg}/foo"))
	assert.Equal(t, "/path/{arg}/foo", SwaggerUriToStdHttpUri("/path/{?arg*}/foo"))

	// Parameter names that are not valid Go identifiers must be sanitized (issue #2278)
	assert.Equal(t, "/path/{addressing_identifier}", SwaggerUriToStdHttpUri("/path/{addressing-identifier}"))
	assert.Equal(t, "/path/{my_param}/{other_param}", SwaggerUriToStdHttpUri("/path/{my-param}/{other-param}"))

	// Go keywords are valid ServeMux wildcard names and should not be prefixed
	assert.Equal(t, "/path/{type}", SwaggerUriToStdHttpUri("/path/{type}"))

	// OpenAPI paths with a trailing slash mean exactly that path, but a
	// ServeMux pattern ending in '/' matches the whole subtree — and
	// overlapping subtree patterns panic at registration. Anchor with {$}.
	// Please see https://github.com/oapi-codegen/oapi-codegen/issues/2065
	assert.Equal(t, "/path/{$}", SwaggerUriToStdHttpUri("/path/"))
	assert.Equal(t, "/api/test/{id}/test2/{$}", SwaggerUriToStdHttpUri("/api/test/{id}/test2/"))
	assert.Equal(t, "/api/test/test3/{$}", SwaggerUriToStdHttpUri("/api/test/test3/"))
}

func TestOrderedParamsFromUri(t *testing.T) {
	result := OrderedParamsFromUri("/path/{param1}/{.param2}/{;param3*}/foo")
	assert.EqualValues(t, []string{"param1", "param2", "param3"}, result)

	result = OrderedParamsFromUri("/path/foo")
	assert.EqualValues(t, []string{}, result)

	// A parameter can appear more than once in the URI (e.g. Keycloak API).
	// OrderedParamsFromUri faithfully returns all occurrences.
	result = OrderedParamsFromUri("/admin/realms/{realm}/clients/{client-uuid}/roles/{role-name}/composites/clients/{client-uuid}")
	assert.EqualValues(t, []string{"realm", "client-uuid", "role-name", "client-uuid"}, result)
}

func TestSortParamsByPath(t *testing.T) {
	strSchema := &openapi3.Schema{Type: &openapi3.Types{"string"}}

	t.Run("reorders params to match path order", func(t *testing.T) {
		params := []ParameterDefinition{
			{SpecName: "b", In: "path", Spec: &openapi3.Parameter{Name: "b", Schema: &openapi3.SchemaRef{Value: strSchema}}},
			{SpecName: "a", In: "path", Spec: &openapi3.Parameter{Name: "a", Schema: &openapi3.SchemaRef{Value: strSchema}}},
		}
		sorted, err := SortParamsByPath("/foo/{a}/bar/{b}", params)
		require.NoError(t, err)
		require.Len(t, sorted, 2)
		assert.Equal(t, "a", sorted[0].SpecName)
		assert.Equal(t, "b", sorted[1].SpecName)
	})

	t.Run("errors on missing parameter", func(t *testing.T) {
		params := []ParameterDefinition{
			{SpecName: "a", In: "path", Spec: &openapi3.Parameter{Name: "a", Schema: &openapi3.SchemaRef{Value: strSchema}}},
		}
		_, err := SortParamsByPath("/foo/{a}/bar/{b}", params)
		assert.Error(t, err)
	})

	t.Run("handles duplicate path parameters", func(t *testing.T) {
		// This is the Keycloak-style path where {client-uuid} appears twice.
		// The spec only declares 3 unique parameters.
		params := []ParameterDefinition{
			{SpecName: "realm", In: "path", Spec: &openapi3.Parameter{Name: "realm", Schema: &openapi3.SchemaRef{Value: strSchema}}},
			{SpecName: "client-uuid", In: "path", Spec: &openapi3.Parameter{Name: "client-uuid", Schema: &openapi3.SchemaRef{Value: strSchema}}},
			{SpecName: "role-name", In: "path", Spec: &openapi3.Parameter{Name: "role-name", Schema: &openapi3.SchemaRef{Value: strSchema}}},
		}
		path := "/admin/realms/{realm}/clients/{client-uuid}/roles/{role-name}/composites/clients/{client-uuid}"
		sorted, err := SortParamsByPath(path, params)
		require.NoError(t, err)
		// Should return 3 unique params in first-occurrence order
		require.Len(t, sorted, 3)
		assert.Equal(t, "realm", sorted[0].SpecName)
		assert.Equal(t, "client-uuid", sorted[1].SpecName)
		assert.Equal(t, "role-name", sorted[2].SpecName)
	})
}

func TestGenPathString(t *testing.T) {
	tests := []struct {
		uri  string
		want string
	}{
		{
			uri:  "/test/{param1}/{.param2}/{;param3*}/foo",
			want: `"/test/" + pathParam0 + "/" + pathParam1 + "/" + pathParam2 + "/foo"`,
		},
		{
			uri:  "/test/{param}",
			want: `"/test/" + pathParam0`,
		},
		{
			uri:  "/test/{param}/test2/{param2}",
			want: `"/test/" + pathParam0 + "/test2/" + pathParam1`,
		},
		{
			uri:  "/test/test2",
			want: `"/test/test2"`,
		},
		{
			uri:  "test",
			want: `"test"`,
		},
		{
			uri:  "{param}/test",
			want: `pathParam0 + "/test"`,
		},
		{
			uri:  "/{param}/test/",
			want: `"/" + pathParam0 + "/test/"`,
		},
		{
			uri:  "/",
			want: `"/"`,
		},
		{
			uri:  "",
			want: `""`,
		},
		// Percent signs are literal path characters, not format verbs.
		{
			uri:  "/test/%20/{param}",
			want: `"/test/%20/" + pathParam0`,
		},
		{
			uri:  "/test/100%/{param}",
			want: `"/test/100%/" + pathParam0`,
		},
		{
			uri:  "/test/%dpercent",
			want: `"/test/%dpercent"`,
		},
		// A literal "%s" in the path must not be mistaken for a parameter.
		{
			uri:  "/test/literal%s/{param}",
			want: `"/test/literal%s/" + pathParam0`,
		},
		// Characters that are significant in Go string literals must be escaped.
		{
			uri:  `/test/quo"te/{param}`,
			want: `"/test/quo\"te/" + pathParam0`,
		},
		{
			uri:  `/test/back\slash/{param}`,
			want: `"/test/back\\slash/" + pathParam0`,
		},
		// A repeated parameter reuses the variable bound to its first occurrence,
		// matching the deduplication SortParamsByPath applies.
		{
			uri:  "/orgs/{id}/mirror/{id}",
			want: `"/orgs/" + pathParam0 + "/mirror/" + pathParam0`,
		},
		{
			uri:  "/admin/realms/{realm}/clients/{client-uuid}/roles/{role-name}/composites/clients/{client-uuid}",
			want: `"/admin/realms/" + pathParam0 + "/clients/" + pathParam1 + "/roles/" + pathParam2 + "/composites/clients/" + pathParam1`,
		},
		{
			uri:  "/test/{param}/{other}/{param}/{other}",
			want: `"/test/" + pathParam0 + "/" + pathParam1 + "/" + pathParam0 + "/" + pathParam1`,
		},
		// Prefixed and exploded forms refer to the same underlying parameter.
		{
			uri:  "/test/{param}/{.param}/{;param*}",
			want: `"/test/" + pathParam0 + "/" + pathParam0 + "/" + pathParam0`,
		},
	}

	for _, tst := range tests {
		result := GenPathString(tst.uri, "pathParam")
		assert.Equal(t, tst.want, result)
	}
}

func Benchmark_concatPath1param(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()

	pathParam0 := "pathParam0"

	for i := 0; i < b.N; i++ {
		_ = "/test/" + pathParam0
	}
}

func Benchmark_concatPath2param(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()

	pathParam0 := "pathParam0"
	pathParam1 := "pathParam1"

	for i := 0; i < b.N; i++ {
		_ = "/test/" + pathParam0 + "/test2/" + pathParam1
	}
}

func TestStringToGoStringValue(t *testing.T) {
	testCases := []struct {
		input    string
		expected string
		message  string
	}{
		{
			input:    ``,
			expected: `""`,
			message:  "blank string should be converted to empty Go string literal",
		},
		{
			input:    `application/json`,
			expected: `"application/json"`,
			message:  "typical string should be returned as-is",
		},
		{
			input:    `application/json; foo="bar"`,
			expected: `"application/json; foo=\"bar\""`,
			message:  "string with quotes should include escape characters",
		},
		{
			// The previous implementation only escaped `"`, so a backslash
			// before a quote (`\"`) escaped the escaping and let untrusted
			// spec text break out of the generated string literal.
			input:    `a\"; var Evil = 1; var _ = "`,
			expected: `"a\\\"; var Evil = 1; var _ = \""`,
			message:  "backslashes must be escaped so a quote cannot break out of the literal",
		},
		{
			input:    "line1\nline2",
			expected: `"line1\nline2"`,
			message:  "newlines must be escaped so they cannot terminate the literal",
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.message, func(t *testing.T) {
			result := StringToGoString(testCase.input)
			assert.EqualValues(t, testCase.expected, result, testCase.message)
		})
	}
}

func TestStringToGoComment(t *testing.T) {
	testCases := []struct {
		input    string
		expected string
		message  string
	}{
		{
			input:    "",
			expected: "",
			message:  "blank string should be ignored due to human unreadable",
		},
		{
			input:    " ",
			expected: "",
			message:  "whitespace should be ignored due to human unreadable",
		},
		{
			input:    "Single Line",
			expected: "// Single Line",
			message:  "single line comment",
		},
		{
			input:    "    Single Line",
			expected: "//     Single Line",
			message:  "single line comment preserving whitespace",
		},
		{
			input: `Multi
Line
  With
    Spaces
	And
		Tabs
`,
			expected: `// Multi
// Line
//   With
//     Spaces
// 	And
// 		Tabs`,
			message: "multi line preserving whitespaces using tabs or spaces",
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.message, func(t *testing.T) {
			result := StringToGoComment(testCase.input)
			assert.EqualValues(t, testCase.expected, result, testCase.message)
		})
	}
}

func TestStringWithTypeNameToGoComment(t *testing.T) {
	testCases := []struct {
		input     string
		inputName string
		expected  string
		message   string
	}{
		{
			input:     "",
			inputName: "",
			expected:  "",
			message:   "blank string should be ignored due to human unreadable",
		},
		{
			input:    " ",
			expected: "",
			message:  "whitespace should be ignored due to human unreadable",
		},
		{
			input:     "Single Line",
			inputName: "SingleLine",
			expected:  "// SingleLine Single Line",
			message:   "single line comment",
		},
		{
			input:     "    Single Line",
			inputName: "SingleLine",
			expected:  "// SingleLine     Single Line",
			message:   "single line comment preserving whitespace",
		},
		{
			input: `Multi
Line
  With
    Spaces
	And
		Tabs
`,
			inputName: "MultiLine",
			expected: `// MultiLine Multi
// Line
//   With
//     Spaces
// 	And
// 		Tabs`,
			message: "multi line preserving whitespaces using tabs or spaces",
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.message, func(t *testing.T) {
			result := StringWithTypeNameToGoComment(testCase.input, testCase.inputName)
			assert.EqualValues(t, testCase.expected, result, testCase.message)
		})
	}
}

func TestEscapePathElements(t *testing.T) {
	p := "/foo/bar/baz"
	assert.Equal(t, p, EscapePathElements(p))

	p = "foo/bar/baz"
	assert.Equal(t, p, EscapePathElements(p))

	p = "/foo/bar:baz"
	assert.Equal(t, "/foo/bar%3Abaz", EscapePathElements(p))
}

func TestSchemaNameToTypeName(t *testing.T) {
	t.Parallel()

	for in, want := range map[string]string{
		"$":            "DollarSign",
		"$ref":         "Ref",
		"no_prefix~+-": "NoPrefix",
		"123":          "N123",
		"-1":           "Minus1",
		"+1":           "Plus1",
		"@timestamp,":  "Timestamp",
		"&now":         "AndNow",
		"~":            "Tilde",
		"_foo":         "UnderscoreFoo",
		"=3":           "Equal3",
		"#Tag":         "HashTag",
		".com":         "DotCom",
		"_1":           "Underscore1",
		">=":           "GreaterThanEqual",
		"<=":           "LessThanEqual",
		"<":            "LessThan",
		">":            "GreaterThan",
	} {
		assert.Equal(t, want, SchemaNameToTypeName(in))
	}
}

func TestIsGoIdentity(t *testing.T) {
	t.Parallel()

	for in, want := range map[string]bool{
		"foo":     true,
		"_x":      true,
		"foo1":    true,
		"Foo_Bar": true,
		"func":    false,
		"type":    false,
		"a-b":     false,
		"1abc":    false,
		"a b":     false,
		"":        false,
		"x²":      false, // superscript two is a Unicode number but not a decimal digit
		"x٣":      true,  // Arabic-Indic digit three is a decimal digit (Nd)
	} {
		assert.Equal(t, want, IsGoIdentity(in), "IsGoIdentity(%q)", in)
	}
}

func TestIsValidGoIdentity(t *testing.T) {
	t.Parallel()

	for in, want := range map[string]bool{
		"foo":  true,
		"_x":   true,
		"Foo1": true,
		"func": false,
		"int":  false,
		"a-b":  false,
		"1abc": false,
		"a b":  false,
		"":     false,
	} {
		assert.Equal(t, want, IsValidGoIdentity(in), "IsValidGoIdentity(%q)", in)
	}
}

// TestSanitizeGoIdentity also pins the empty name, which has always been
// passed through (an enum value can derive no Go name at all) and must not
// start to panic.
func TestSanitizeGoIdentity(t *testing.T) {
	t.Parallel()

	for in, want := range map[string]string{
		"foo":  "foo",
		"a-b":  "a_b",
		"1abc": "_abc",
		"func": "_func",
		"int":  "_int",
		"":     "",
		"x²":   "x_",
	} {
		assert.Equal(t, want, SanitizeGoIdentity(in), "SanitizeGoIdentity(%q)", in)
	}
}

// TestPathToTypeName_LeadingDigit covers issue #2555 (a path built from a
// bare numeric HTTP status segment, e.g. ["400", "Errors"], must not
// assemble into an invalid Go identifier) and its Unicode follow-on: the
// leading-digit check must look at the first rune, not the first UTF-8
// byte, or a path starting with a multi-byte Unicode digit keeps an
// invalid leading rune.
func TestPathToTypeName_LeadingDigit(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		path []string
		want string
	}{
		"ascii digit": {
			path: []string{"400", "Errors"},
			want: "N400_Errors",
		},
		"multi-byte unicode digit": {
			// U+0664 ARABIC-INDIC DIGIT FOUR is 2 bytes in UTF-8; indexing
			// name[0] would read only the leading byte of that encoding,
			// which is not itself a digit, and miss the prefix.
			path: []string{"\u0664", "Errors"},
			want: "N\u0664_Errors",
		},
		"non-digit leading rune is unaffected": {
			path: []string{"Widget", "Errors"},
			want: "Widget_Errors",
		},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.want, PathToTypeName(tc.path))
		})
	}
}

func TestTypeDefinitionsEquivalent(t *testing.T) {
	def1 := TypeDefinition{TypeName: "name", Schema: Schema{
		OAPISchema: &openapi3.Schema{},
	}}
	def2 := TypeDefinition{TypeName: "name", Schema: Schema{
		OAPISchema: &openapi3.Schema{},
	}}
	assert.True(t, TypeDefinitionsEquivalent(def1, def2))
}

// TestTypeDefinitionsEquivalentIgnoresOrigin loads each spec with
// IncludeOrigin, so the two compared schemas sit on different lines, and
// compares the `product` properties of Client and CreateClientRequest.
// See https://github.com/oapi-codegen/oapi-codegen/issues/2599
func TestTypeDefinitionsEquivalentIgnoresOrigin(t *testing.T) {
	tests := []struct {
		name string
		spec string
		// files are served to the loader for external $refs, keyed by path.
		files map[string]string
		want  bool
	}{
		{
			name: "inline enum",
			spec: `
openapi: 3.0.3
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    Client:
      type: object
      properties:
        product: {type: string, enum: [MANAGE, API], x-go-type-name: Product}
    CreateClientRequest:
      type: object
      properties:
        product: {type: string, enum: [MANAGE, API], x-go-type-name: Product}
`,
			want: true,
		},
		{
			name: "nested schema",
			spec: `
openapi: 3.0.3
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    Client:
      type: object
      properties:
        product: {type: object, x-go-type-name: Product, properties: {city: {type: string}}}
    CreateClientRequest:
      type: object
      properties:
        product: {type: object, x-go-type-name: Product, properties: {city: {type: string}}}
`,
			want: true,
		},
		{
			name: "recursive schema",
			spec: `
openapi: 3.0.3
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    Node: {type: object, properties: {child: {$ref: '#/components/schemas/Node'}}}
    Client:
      type: object
      properties:
        product: {type: object, x-go-type-name: Product, properties: {node: {$ref: '#/components/schemas/Node'}}}
    CreateClientRequest:
      type: object
      properties:
        product: {type: object, x-go-type-name: Product, properties: {node: {$ref: '#/components/schemas/Node'}}}
`,
			want: true,
		},
		{
			name: "same relative $ref resolving to different files",
			spec: `
openapi: 3.0.3
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    Client: {$ref: './a/client.yaml#/Client'}
    CreateClientRequest: {$ref: './b/request.yaml#/CreateClientRequest'}
`,
			files: map[string]string{
				"a/client.yaml": `
Client:
  type: object
  properties:
    product: {type: object, x-go-type-name: Product, properties: {detail: {$ref: './common.yaml#/Detail'}}}
`,
				"a/common.yaml": `Detail: {type: string}`,
				"b/request.yaml": `
CreateClientRequest:
  type: object
  properties:
    product: {type: object, x-go-type-name: Product, properties: {detail: {$ref: './common.yaml#/Detail'}}}
`,
				"b/common.yaml": `Detail: {type: integer}`,
			},
			want: false,
		},
		{
			name: "3.1 $ref with a sibling keyword",
			spec: `
openapi: 3.1.0
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    Base: {type: object, properties: {id: {type: string}}}
    Client:
      type: object
      properties:
        product: {type: object, x-go-type-name: Product, properties: {base: {$ref: '#/components/schemas/Base', type: [object, "null"]}}}
    CreateClientRequest:
      type: object
      properties:
        product: {type: object, x-go-type-name: Product, properties: {base: {$ref: '#/components/schemas/Base'}}}
`,
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			loader := openapi3.NewLoader()
			loader.IncludeOrigin = true
			loader.ReadFromURIFunc = func(_ *openapi3.Loader, location *url.URL) ([]byte, error) {
				data, ok := tt.files[location.Path]
				if !ok {
					return nil, fmt.Errorf("unexpected read of %q", location.Path)
				}
				return []byte(data), nil
			}
			swagger, err := loader.LoadFromDataWithPath([]byte(tt.spec), &url.URL{Path: "spec.yaml"})
			require.NoError(t, err)

			product := func(component string) TypeDefinition {
				return TypeDefinition{TypeName: "Product", Schema: Schema{
					OAPISchema: swagger.Components.Schemas[component].Value.Properties["product"].Value,
				}}
			}
			assert.Equal(t, tt.want, TypeDefinitionsEquivalent(product("Client"), product("CreateClientRequest")))
		})
	}
}

// TestTypeDefinitionsEquivalentCycles compares two separately allocated
// self-referencing schemas. A loaded spec shares one *Schema per $ref target,
// so this builds the cycles by hand to exercise the cycle detection.
func TestTypeDefinitionsEquivalentCycles(t *testing.T) {
	node := func(line int, childType string) *openapi3.Schema {
		s := &openapi3.Schema{
			Type:   &openapi3.Types{"object"},
			Origin: &openapi3.Origin{Key: &openapi3.Location{Line: line}},
		}
		s.Properties = openapi3.Schemas{
			"self":  &openapi3.SchemaRef{Value: s},
			"other": &openapi3.SchemaRef{Value: &openapi3.Schema{Type: &openapi3.Types{childType}}},
		}
		return s
	}
	def := func(s *openapi3.Schema) TypeDefinition {
		return TypeDefinition{TypeName: "Node", Schema: Schema{OAPISchema: s}}
	}

	assert.True(t, TypeDefinitionsEquivalent(def(node(1, "string")), def(node(2, "string"))))
	assert.False(t, TypeDefinitionsEquivalent(def(node(1, "string")), def(node(2, "integer"))))
}

func TestRefPathToObjName(t *testing.T) {
	t.Parallel()

	for in, want := range map[string]string{
		"#/components/schemas/Foo":                         "Foo",
		"#/components/parameters/Bar":                      "Bar",
		"#/components/responses/baz_baz":                   "baz_baz",
		"document.json#/Foo":                               "Foo",
		"http://deepmap.com/schemas/document.json#/objObj": "objObj",
	} {
		assert.Equal(t, want, RefPathToObjName(in))
	}
}

func TestLowercaseFirstCharacters(t *testing.T) {
	tests := []struct {
		name     string
		in       string
		expected string
	}{
		{
			name:     "id",
			expected: "id",
		},
		{
			name:     "CamelCase",
			expected: "camelCase",
		},
		{
			name:     "ID",
			expected: "id",
		},
		{
			name:     "DBTree",
			expected: "dbTree",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expected, LowercaseFirstCharacters(tt.name))
		})
	}
}

func Test_replaceInitialism(t *testing.T) {
	resetGlobalState(t)

	type args struct {
		s string
	}
	tests := []struct {
		name string
		args args
		want string
	}{
		{
			name: "empty string",
			args: args{s: ""},
			want: "",
		},
		{
			name: "no initialism",
			args: args{s: "foo"},
			want: "foo",
		},
		{
			name: "one initialism",
			args: args{s: "fooId"},
			want: "fooID",
		},
		{
			name: "two initialism",
			args: args{s: "fooIdBarApi"},
			want: "fooIDBarAPI",
		},
		{
			name: "already initialism",
			args: args{s: "fooIDBarAPI"},
			want: "fooIDBarAPI",
		},
		{
			name: "one initialism at start",
			args: args{s: "idFoo"},
			want: "idFoo",
		},
		{
			name: "one initialism at start and one in middle",
			args: args{s: "apiIdFoo"},
			want: "apiIDFoo",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equalf(t, tt.want, replaceInitialism(tt.args.s), "replaceInitialism(%v)", tt.args.s)
		})
	}
}

func TestValidateStdHTTPPath(t *testing.T) {
	tests := []struct {
		path    string
		wantErr bool
	}{
		{"/resources/{resourceId}", false},
		{"/resources/{resourceId}/apply", false},
		{"/resources/{resourceId}:apply", true},
		{"/resources/prefix{resourceId}", true},
		{"/resources/{resourceId}suffix", true},
		{"/pets:validate", false}, // pure literal segment with colon is fine for ServeMux
		{"/path/{arg1}/{arg2}/foo", false},
	}
	for _, tt := range tests {
		err := ValidateStdHTTPPath(tt.path)
		if tt.wantErr && err == nil {
			t.Errorf("path %q: expected error", tt.path)
		}
		if !tt.wantErr && err != nil {
			t.Errorf("path %q: unexpected error: %v", tt.path, err)
		}
	}
}

func TestGenerateRejectsMixedServeMuxPathParam(t *testing.T) {
	spec := `openapi: 3.0.3
info:
  title: mixed path param
  version: 1.0.0
paths:
  /resources/{resourceId}:apply:
    post:
      operationId: applyResource
      parameters:
        - name: resourceId
          in: path
          required: true
          schema:
            type: string
      responses:
        "204":
          description: Applied
`
	loader := openapi3.NewLoader()
	swagger, err := loader.LoadFromData([]byte(spec))
	require.NoError(t, err)

	_, err = Generate(swagger, Configuration{
		PackageName: "api",
		Generate: GenerateOptions{
			StdHTTPServer: true,
			Models:        true,
		},
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "mixes a path parameter")
}

func TestGenerateAllowsMixedServeMuxPathParamWhenFilteredOut(t *testing.T) {
	spec := `openapi: 3.0.3
info:
  title: mixed path param filtered out
  version: 1.0.0
paths:
  /resources/{resourceId}:apply:
    post:
      operationId: applyResource
      tags: [excluded]
      parameters:
        - name: resourceId
          in: path
          required: true
          schema:
            type: string
      responses:
        "204":
          description: Applied
  /pets:
    get:
      operationId: listPets
      responses:
        "200":
          description: OK
`
	loader := openapi3.NewLoader()
	swagger, err := loader.LoadFromData([]byte(spec))
	require.NoError(t, err)

	// Tag filtering removes the only operation on the mixed segment but leaves
	// the path key in the spec; no route is emitted for it, so generation must
	// succeed.
	_, err = Generate(swagger, Configuration{
		PackageName: "api",
		Generate: GenerateOptions{
			StdHTTPServer: true,
			Models:        true,
		},
		OutputOptions: OutputOptions{
			ExcludeTags: []string{"excluded"},
		},
	})
	require.NoError(t, err)
}

func TestSanitizeEnumNames_NumericSuffixDoesNotCollide(t *testing.T) {
	tests := []struct {
		name   string
		values []string
		want   map[string]string
	}{
		{
			name:   "no collisions keep their names",
			values: []string{"a", "A", "b"},
			want:   map[string]string{"A": "a", "A1": "A", "B": "b"},
		},
		{
			name:   "deduplicated name does not overwrite a later value",
			values: []string{"A", "a", "A1"},
			want:   map[string]string{"A": "A", "A2": "a", "A1": "A1"},
		},
		{
			name:   "deduplicated name does not overwrite an earlier value",
			values: []string{"A", "A1", "a"},
			want:   map[string]string{"A": "A", "A1": "A1", "A2": "a"},
		},
		{
			name:   "several duplicates around an explicit suffixed value",
			values: []string{"a", "A", "A1", "_a"},
			want:   map[string]string{"A": "a", "A2": "A", "A1": "A1", "UnderscoreA": "_a"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := SanitizeEnumNames(nil, tt.values)
			assert.Equal(t, tt.want, got)
			assert.Len(t, got, len(tt.values), "every enum value must keep its own constant name")
		})
	}
}
