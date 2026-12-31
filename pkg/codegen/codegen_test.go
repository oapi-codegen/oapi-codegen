package codegen

import (
	_ "embed"
	"go/ast"
	"go/format"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/oapi-codegen/oapi-codegen/v2/pkg/util"
)

const (
	remoteRefFile = `https://raw.githubusercontent.com/oapi-codegen/oapi-codegen/master/examples/petstore-expanded` +
		`/petstore-expanded.yaml`
	remoteRefImport = `github.com/oapi-codegen/oapi-codegen/v2/examples/petstore-expanded`
)

func TestGenerateClientTitle(t *testing.T) {
	tests := []struct {
		name       string
		title      string
		clientName string
		want       string
	}{
		{
			name: "API title", title: "City Library", clientName: "Client",
			want: `// Client is a client for "City Library".`,
		},
		{
			name: "custom client and multiline title", title: " 	City Library\r\nReference ",
			clientName: "LibraryClient",
			want:       `// LibraryClient is a client for "City Library Reference".`,
		},
		{
			name: "blank title", title: "  ", clientName: "Client",
			want: "// Client which conforms to the OpenAPI3 specification for this service.",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			spec := &openapi3.T{
				OpenAPI: "3.0.3",
				Info:    &openapi3.Info{Title: tt.title, Version: "1.0.0"},
				Paths:   openapi3.NewPaths(),
			}
			code, err := Generate(spec, Configuration{
				PackageName:   "example",
				Generate:      GenerateOptions{Models: true, Client: true},
				OutputOptions: OutputOptions{ClientTypeName: tt.clientName},
			})
			require.NoError(t, err)
			assert.Contains(t, code, tt.want+"\ntype "+tt.clientName+" struct {")
		})
	}
}

func TestExampleOpenAPICodeGeneration(t *testing.T) {

	// Input vars for code generation:
	packageName := "testswagger"
	opts := Configuration{
		PackageName: packageName,
		Generate: GenerateOptions{
			EchoServer:   true,
			Client:       true,
			Models:       true,
			EmbeddedSpec: true,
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

	// Check that we have valid (formattable) code:
	_, err = format.Source([]byte(code))
	assert.NoError(t, err)

	// Check that we have a package:
	assert.Contains(t, code, "package testswagger")

	// Check that response structs are generated correctly:
	assert.Contains(t, code, "type GetTestByNameResponse struct {")

	// Check that response structs contains fallbacks to interface for invalid types:
	// Here an invalid array with no items.
	assert.Contains(t, code, `
type GetTestByNameResponse struct {
	Body         []byte
	HTTPResponse *http.Response
	// JSON200 the response for an HTTP 200 `+"`application/json`"+` response
	JSON200 *[]Test
	// XML200 the response for an HTTP 200 `+"`application/xml`"+` response
	XML200 *[]Test
	// JSON422 the response for an HTTP 422 `+"`application/json`"+` response
	JSON422 *[]any
	// XML422 the response for an HTTP 422 `+"`application/xml`"+` response
	XML422 *[]any
	// JSONDefault the response for an HTTP default `+"`application/json`"+` response
	JSONDefault *Error
}`)

	// Check that the helper methods are generated correctly:
	assert.Contains(t, code, "func (r GetTestByNameResponse) Status() string {")
	assert.Contains(t, code, "func (r GetTestByNameResponse) StatusCode() int {")
	assert.Contains(t, code, "func ParseGetTestByNameResponse(rsp *http.Response) (*GetTestByNameResponse, error) {")

	// Check the client method signatures:
	assert.Contains(t, code, "type GetTestByNameParams struct {")
	assert.Contains(t, code, "Top *int `form:\"$top,omitempty\" json:\"$top,omitempty\"`")
	assert.Contains(t, code, "func (c *Client) GetTestByName(ctx context.Context, name string, params *GetTestByNameParams, reqEditors ...RequestEditorFn) (*http.Response, error) {")
	assert.Contains(t, code, "func (c *ClientWithResponses) GetTestByNameWithResponse(ctx context.Context, name string, params *GetTestByNameParams, reqEditors ...RequestEditorFn) (*GetTestByNameResponse, error) {")
	assert.Contains(t, code, "FavouriteBirds     *[]*string          `json:\"favourite_birds,omitempty\"`")
	assert.Contains(t, code, "DetestedBirds      *[]string           `json:\"detested_birds,omitempty\"`")
	assert.Contains(t, code, "SlicedBirds        []string            `json:\"sliced_birds\"`")
	assert.Contains(t, code, "ForgettableBirds   *map[string]*string `json:\"forgettable_birds,omitempty\"`")
	assert.Contains(t, code, "MemorableBirds     *map[string]string  `json:\"memorable_birds,omitempty\"`")
	assert.Contains(t, code, "VeryMemorableBirds map[string]string   `json:\"very_memorable_birds\"`")
	assert.Contains(t, code, "DeadSince          *time.Time          `json:\"dead_since,omitempty\" tag1:\"value1\" tag2:\"value2\"`")
	assert.Contains(t, code, "VeryDeadSince      time.Time           `json:\"very_dead_since\"`")
	assert.Contains(t, code, "type EnumTestNumerics int")
	assert.Contains(t, code, "N2 EnumTestNumerics = 2")
	assert.Contains(t, code, "type EnumTestEnumNames int")
	assert.Contains(t, code, "Two  EnumTestEnumNames = 2")
	assert.Contains(t, code, "Double EnumTestEnumVarnames = 2")
}

func TestExtPropGoTypeSkipOptionalPointer(t *testing.T) {
	packageName := "api"
	opts := Configuration{
		PackageName: packageName,
		Generate: GenerateOptions{
			EchoServer:   true,
			Models:       true,
			EmbeddedSpec: true,
			Strict:       true,
		},
	}
	spec := "test_specs/x-go-type-skip-optional-pointer.yaml"
	swagger, err := util.LoadSwagger(spec)
	require.NoError(t, err)

	// Run our code generation:
	code, err := Generate(swagger, opts)
	assert.NoError(t, err)
	assert.NotEmpty(t, code)

	// Check that we have valid (formattable) code:
	_, err = format.Source([]byte(code))
	assert.NoError(t, err)

	// Check that optional pointer fields are skipped if requested
	assert.Contains(t, code, "NullableFieldSkipFalse *string `json:\"nullableFieldSkipFalse\"`")
	assert.Contains(t, code, "NullableFieldSkipTrue  string  `json:\"nullableFieldSkipTrue\"`")
	assert.Contains(t, code, "OptionalField          *string `json:\"optionalField,omitempty\"`")
	assert.Contains(t, code, "OptionalFieldSkipFalse *string `json:\"optionalFieldSkipFalse,omitempty\"`")
	assert.Contains(t, code, "OptionalFieldSkipTrue  string  `json:\"optionalFieldSkipTrue,omitempty\"`")

	// Check that the extension applies on custom types as well
	assert.Contains(t, code, "CustomTypeWithSkipTrue string  `json:\"customTypeWithSkipTrue,omitempty\"`")

	// Check that the extension has no effect on required fields
	assert.Contains(t, code, "RequiredField          string  `json:\"requiredField\"`")
}

func TestGoTypeImport(t *testing.T) {
	packageName := "api"
	opts := Configuration{
		PackageName: packageName,
		Generate: GenerateOptions{
			EchoServer:   true,
			Models:       true,
			EmbeddedSpec: true,
		},
	}
	spec := "test_specs/x-go-type-import-pet.yaml"
	swagger, err := util.LoadSwagger(spec)
	require.NoError(t, err)

	// Run our code generation:
	code, err := Generate(swagger, opts)
	assert.NoError(t, err)
	assert.NotEmpty(t, code)

	// Check that we have valid (formattable) code:
	_, err = format.Source([]byte(code))
	assert.NoError(t, err)

	imports := []string{
		`github.com/CavernaTechnologies/pgext`, // schemas - direct object
		`myuuid "github.com/google/uuid"`,      // schemas - object
		`github.com/lib/pq`,                    // schemas - array
		`github.com/spf13/viper`,               // responses - direct object
		`golang.org/x/text`,                    // responses - complex object
		`golang.org/x/email`,                   // requestBodies - in components
		`github.com/fatih/color`,               // parameters - query
		`github.com/go-openapi/swag`,           // parameters - path
		`github.com/jackc/pgtype`,              // direct parameters - path
		`github.com/mailru/easyjson`,           // direct parameters - query
		`github.com/subosito/gotenv`,           // direct request body
	}

	// Check import
	for _, imp := range imports {
		assert.Contains(t, code, imp)
	}
}

func TestGoAllofTypeOverride(t *testing.T) {
	packageName := "api"
	opts := Configuration{
		PackageName: packageName,
		Generate: GenerateOptions{
			EchoServer:   true,
			Models:       true,
			EmbeddedSpec: true,
		},
	}
	spec := "test_specs/x-go-type-pet-allof.yaml"
	swagger, err := util.LoadSwagger(spec)
	require.NoError(t, err)

	// Run our code generation:
	code, err := Generate(swagger, opts)
	assert.NoError(t, err)
	assert.NotEmpty(t, code)

	// Check that we have valid (formattable) code:
	_, err = format.Source([]byte(code))
	assert.NoError(t, err)

	for _, expected := range []string{
		"type Cat = cat.Cat",
		"type Dog = dog.Dog",
		"type Pet = pet.Pet",
		"github.com/somepetproject/pkg/cat",
		"github.com/somepetproject/pkg/dog",
		"github.com/somepetproject/pkg/pet",
	} {
		assert.Contains(t, code, expected)
	}
}

func TestRemoteExternalReference(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping test that interacts with the network")
	}

	packageName := "api"
	opts := Configuration{
		PackageName: packageName,
		Generate: GenerateOptions{
			Models: true,
		},
		ImportMapping: map[string]string{
			remoteRefFile: remoteRefImport,
		},
	}
	spec := "test_specs/remote-external-reference.yaml"
	// Remote references are refused unless the referenced document is allowed.
	swagger, err := util.LoadSwaggerWithOverlay(spec, util.LoadSwaggerWithOverlayOpts{
		AllowRemoteRefsFrom: []string{remoteRefFile},
	})
	require.NoError(t, err)

	// Run our code generation:
	code, err := Generate(swagger, opts)
	assert.NoError(t, err)
	assert.NotEmpty(t, code)

	// Check that we have valid (formattable) code:
	_, err = format.Source([]byte(code))
	assert.NoError(t, err)

	// Check that we have a package:
	assert.Contains(t, code, "package api")

	// Check import
	assert.Contains(t, code, `externalRef0 "github.com/oapi-codegen/oapi-codegen/v2/examples/petstore-expanded"`)

	// Check generated oneOf structure:
	assert.Contains(t, code, `
// ExampleSchema_Item defines model for ExampleSchema.Item.
type ExampleSchema_Item struct {
	union json.RawMessage
}
`)

	// Check generated oneOf structure As method:
	assert.Contains(t, code, `
// AsExternalRef0NewPet returns the union data inside the ExampleSchema_Item as a externalRef0.NewPet
func (t ExampleSchema_Item) AsExternalRef0NewPet() (externalRef0.NewPet, error) {
`)

	// Check generated oneOf structure From method:
	assert.Contains(t, code, `
// FromExternalRef0NewPet overwrites any union data inside the ExampleSchema_Item as the provided externalRef0.NewPet
func (t *ExampleSchema_Item) FromExternalRef0NewPet(v externalRef0.NewPet) error {
`)

	// Check generated oneOf structure Merge method:
	assert.Contains(t, code, `
// FromExternalRef0NewPet overwrites any union data inside the ExampleSchema_Item as the provided externalRef0.NewPet
func (t *ExampleSchema_Item) FromExternalRef0NewPet(v externalRef0.NewPet) error {
`)
}

func TestDuplicatePathParameter(t *testing.T) {
	// Regression test for https://github.com/oapi-codegen/oapi-codegen/issues/1574
	// Some real-world specs (e.g. Keycloak) have paths where the same parameter
	// appears more than once: /clients/{client-uuid}/.../clients/{client-uuid}
	spec := `
openapi: "3.0.0"
info:
  version: 1.0.0
  title: Duplicate path param test
paths:
  /admin/realms/{realm}/clients/{client-uuid}/roles/{role-name}/composites/clients/{client-uuid}:
    get:
      operationId: getCompositeRoles
      parameters:
        - name: realm
          in: path
          required: true
          schema:
            type: string
        - name: client-uuid
          in: path
          required: true
          schema:
            type: string
        - name: role-name
          in: path
          required: true
          schema:
            type: string
      responses:
        '200':
          description: Success
`
	loader := openapi3.NewLoader()
	swagger, err := loader.LoadFromData([]byte(spec))
	require.NoError(t, err)

	opts := Configuration{
		PackageName: "api",
		Generate: GenerateOptions{
			EchoServer: true,
			Client:     true,
			Models:     true,
		},
	}

	code, err := Generate(swagger, opts)
	require.NoError(t, err)
	assert.NotEmpty(t, code)

	// Verify the generated code is valid Go.
	_, err = format.Source([]byte(code))
	require.NoError(t, err)

	// The path params should appear exactly once in the function signature.
	assert.Contains(t, code, "realm string")
	assert.Contains(t, code, "clientUuid string")
	assert.Contains(t, code, "roleName string")
}

func TestIdenticalXGoTypeNameSchemasWithOrigin(t *testing.T) {
	// Regression test for https://github.com/oapi-codegen/oapi-codegen/issues/2599
	// Two identical inline schemas with the same x-go-type-name must produce
	// one type, even though IncludeOrigin records different source lines.
	spec := `
openapi: 3.0.3
info:
  title: repro
  version: 1.0.0
paths:
  /clients:
    post:
      operationId: createClient
      requestBody:
        content:
          application/json:
            schema:
              $ref: '#/components/schemas/CreateClientRequest'
      responses:
        '200':
          description: ok
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/Client'
components:
  schemas:
    Client:
      type: object
      properties:
        product:
          type: string
          enum: [MANAGE, API]
          x-go-type-name: Product
    CreateClientRequest:
      type: object
      properties:
        product:
          type: string
          enum: [MANAGE, API]
          x-go-type-name: Product
`
	loader := openapi3.NewLoader()
	loader.IncludeOrigin = true
	swagger, err := loader.LoadFromData([]byte(spec))
	require.NoError(t, err)

	opts := Configuration{
		PackageName: "api",
		Generate: GenerateOptions{
			Client: true,
			Models: true,
		},
	}

	code, err := Generate(swagger, opts)
	require.NoError(t, err)
	assert.Equal(t, 1, strings.Count(code, "type Product string"), code)
}

// TestEnumConflictDetectionOrderIndependent checks that conflict detection
// doesn't miss overlaps because an enum was already marked for prefixing.
func TestEnumConflictDetectionOrderIndependent(t *testing.T) {
	// AState+BState share "running" (both prefixed), AState+CState share "migrating".
	// The bug: once AState was marked, GetValues() returned prefixed names that
	// no longer matched CState's raw values, so CState's conflict was missed.
	const spec = `
openapi: "3.0.0"
info:
  version: 1.0.0
  title: Test Enum Conflict Detection
paths: {}
components:
  schemas:
    AState:
      type: string
      enum:
        - running
        - migrating
    BState:
      type: string
      enum:
        - running
    CState:
      type: string
      enum:
        - migrating
`
	loader := openapi3.NewLoader()
	swagger, err := loader.LoadFromData([]byte(spec))
	require.NoError(t, err)

	opts := Configuration{
		PackageName: "api",
		Generate: GenerateOptions{
			Models: true,
		},
		OutputOptions: OutputOptions{
			SkipPrune: true,
		},
	}

	code, err := Generate(swagger, opts)
	require.NoError(t, err)

	_, err = format.Source([]byte(code))
	require.NoError(t, err)

	// All three enums share values with at least one other enum; all must be prefixed.
	assert.Contains(t, code, "AStateRunning")
	assert.Contains(t, code, "AStateMigrating")
	assert.Contains(t, code, "BStateRunning")
	assert.Contains(t, code, "CStateMigrating")
}

func TestGenerateKeepsEnumValuesAfterNamingCollisions(t *testing.T) {
	const spec = `
openapi: 3.0.3
info: {title: Enum collisions, version: "1"}
paths: {}
servers:
  - url: https://{stage}.example.org
    description: Preview
    variables:
      stage:
        default: Blue
        enum: [blue, Blue, blue1, blue2]
components:
  schemas:
    Token:
      type: string
      enum: ["A", "/a"]
    Symbol:
      type: string
      enum: ["_", ":0"]
    Spacing:
      type: string
      enum: ["", " "]
`
	swagger, err := openapi3.NewLoader().LoadFromData([]byte(spec))
	require.NoError(t, err)

	code, err := Generate(swagger, Configuration{
		PackageName:   "api",
		Generate:      GenerateOptions{Models: true, ServerURLs: true},
		OutputOptions: OutputOptions{SkipPrune: true},
	})
	require.NoError(t, err)

	for _, declaration := range []string{
		`A\s+Token\s*= "A"`,
		`A1\s+Token\s*= "/a"`,
		`Underscore\s+Symbol\s*= "_"`,
		`Underscore1\s+Symbol\s*= ":0"`,
		`Empty\s+Spacing\s*= ""`,
		`Empty1\s+Spacing\s*= " "`,
		`ServerUrlPreviewStageVariableBlue\s+ServerUrlPreviewStageVariable\s*= "blue"`,
		`ServerUrlPreviewStageVariableBlue1\s+ServerUrlPreviewStageVariable\s*= "blue1"`,
		`ServerUrlPreviewStageVariableBlue2\s+ServerUrlPreviewStageVariable\s*= "blue2"`,
		`ServerUrlPreviewStageVariableBlue3\s+ServerUrlPreviewStageVariable\s*= "Blue"`,
		`const ServerUrlPreviewStageVariableDefault\s+ServerUrlPreviewStageVariable\s*= ServerUrlPreviewStageVariableBlue3`,
	} {
		assert.Regexp(t, `(?m)^\s*`+declaration+"$", code)
	}
}

// TestGenerateKeepsEnumValuesAfterNamingCollisionsOldEnumConflicts covers the
// `compatibility.old-enum-conflicts` branch, where each enum name is prefixed
// with the schema path before the final name conversion. Values whose names
// collide after that conversion must each keep a constant, and a numeric
// suffix must not reuse a name that a later value already owns.
func TestGenerateKeepsEnumValuesAfterNamingCollisionsOldEnumConflicts(t *testing.T) {
	const spec = `
openapi: 3.0.3
info: {title: Enum collisions, version: "1"}
paths: {}
components:
  schemas:
    Token:
      type: string
      enum: ["A", "/a"]
    Symbol:
      type: string
      enum: ["_", ":0"]
    Spacing:
      type: string
      enum: ["", " "]
    Holder:
      type: object
      properties:
        kind:
          type: string
          enum: ["B", "/b", "B1"]
`
	swagger, err := openapi3.NewLoader().LoadFromData([]byte(spec))
	require.NoError(t, err)

	code, err := Generate(swagger, Configuration{
		PackageName:   "api",
		Generate:      GenerateOptions{Models: true},
		OutputOptions: OutputOptions{SkipPrune: true},
		Compatibility: CompatibilityOptions{OldEnumConflicts: true},
	})
	require.NoError(t, err)

	for _, declaration := range []string{
		`TokenA\s+Token\s*= "A"`,
		`TokenA1\s+Token\s*= "/a"`,
		`SymbolSymbolUnderscore\s+Symbol\s*= "_"`,
		`SymbolSymbol\s+Symbol\s*= ":0"`,
		`SpacingSpacingEmpty\s+Spacing\s*= ""`,
		`SpacingSpacing\s+Spacing\s*= " "`,
		`HolderKindB\s+HolderKind\s*= "B"`,
		`HolderKindB1\s+HolderKind\s*= "B1"`,
		`HolderKindB2\s+HolderKind\s*= "/b"`,
	} {
		assert.Regexp(t, `(?m)^\s*`+declaration+"$", code)
	}
}

// TestEnumConflictDetectionBothOrders verifies that enum conflict detection
// produces identical, fully-prefixed output regardless of the order the
// schemas appear in the spec.
func TestEnumConflictDetectionBothOrders(t *testing.T) {
	specAFirst := `
openapi: "3.0.0"
info:
  version: 1.0.0
  title: Test
paths: {}
components:
  schemas:
    AState:
      type: string
      enum: [running, migrating]
    BState:
      type: string
      enum: [running]
    CState:
      type: string
      enum: [migrating]
`
	specCFirst := `
openapi: "3.0.0"
info:
  version: 1.0.0
  title: Test
paths: {}
components:
  schemas:
    CState:
      type: string
      enum: [migrating]
    BState:
      type: string
      enum: [running]
    AState:
      type: string
      enum: [running, migrating]
`
	opts := Configuration{
		PackageName: "api",
		Generate:    GenerateOptions{Models: true},
		OutputOptions: OutputOptions{
			SkipPrune: true,
		},
	}

	loader := openapi3.NewLoader()

	swaggerA, err := loader.LoadFromData([]byte(specAFirst))
	require.NoError(t, err)
	codeA, err := Generate(swaggerA, opts)
	require.NoError(t, err)

	swaggerC, err := loader.LoadFromData([]byte(specCFirst))
	require.NoError(t, err)
	codeC, err := Generate(swaggerC, opts)
	require.NoError(t, err)

	// Both orderings must produce fully prefixed constants.
	for _, code := range []string{codeA, codeC} {
		assert.Contains(t, code, "AStateRunning")
		assert.Contains(t, code, "AStateMigrating")
		assert.Contains(t, code, "BStateRunning")
		assert.Contains(t, code, "CStateMigrating")
		// Unprefixed names must not appear as standalone constants.
		assert.NotContains(t, code, "\tRunning ")
		assert.NotContains(t, code, "\tMigrating ")
	}
}

func TestBodylessResponseWithDefaultCatchAll(t *testing.T) {
	// Regression test: when a spec declares a response without content (e.g. 204)
	// alongside a "default" error response with JSON content, the generated parser
	// must emit a case clause for the bodyless response that short-circuits before
	// the default catch-all ("&& true") attempts to unmarshal an empty body.
	opts := Configuration{
		PackageName: "api",
		Generate: GenerateOptions{
			Client: true,
			Models: true,
		},
	}

	swagger, err := util.LoadSwagger("test_specs/bodyless-response-default.yaml")
	require.NoError(t, err)

	code, err := Generate(swagger, opts)
	require.NoError(t, err)

	// Check that we have valid (formattable) code:
	_, err = format.Source([]byte(code))
	require.NoError(t, err)

	// The 204 case must appear before the default catch-all so it short-circuits.
	assert.Contains(t, code, "case rsp.StatusCode == 204:\n\t\tbreak // No content-type")

	// The default catch-all must still be present for non-matching status codes.
	assert.Contains(t, code, `strings.Contains(rsp.Header.Get("Content-Type"), "json") && true`)

	// For the range wildcard case (2XX without content alongside 200 with content),
	// the explicit 200 JSON case must appear before the 2XX break to avoid shadowing.
	assert.Contains(t, code, "case rsp.StatusCode/100 == 2:\n\t\tbreak // No content-type")

	// Verify ordering: 200 JSON case appears before the 2XX no-content case.
	json200Idx := indexOf(code, `rsp.StatusCode == 200`)
	range2XXIdx := indexOf(code, `rsp.StatusCode/100 == 2`)
	assert.Greater(t, range2XXIdx, json200Idx, "explicit 200 content case must appear before bodyless 2XX range")

	// Within ParseCreateWidgetResponse: the bodyless 2XX guard must not shadow
	// the explicit 200 XML case, and must itself short-circuit before the
	// strict (exact Content-Type match) default JSON catch-alls emitted when
	// the default response declares multiple JSON content types.
	widgetIdx := indexOf(code, "func ParseCreateWidgetResponse")
	require.NotEqual(t, -1, widgetIdx)
	widgetCode := code[widgetIdx:]
	xml200Idx := indexOf(widgetCode, `strings.Contains(rsp.Header.Get("Content-Type"), "xml") && rsp.StatusCode == 200`)
	widgetRangeIdx := indexOf(widgetCode, `rsp.StatusCode/100 == 2`)
	strictDefaultIdx := indexOf(widgetCode, `rsp.Header.Get("Content-Type") == "application/json" && true`)
	require.NotEqual(t, -1, xml200Idx)
	require.NotEqual(t, -1, widgetRangeIdx)
	require.NotEqual(t, -1, strictDefaultIdx)
	assert.Greater(t, widgetRangeIdx, xml200Idx, "explicit 200 XML case must appear before bodyless 2XX guard")
	assert.Greater(t, strictDefaultIdx, widgetRangeIdx, "bodyless 2XX guard must appear before strict default catch-all")
}

func indexOf(s, substr string) int {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return i
		}
	}
	return -1
}

// TestEnableAuthScopesOnContext verifies that generated server code embeds
// security scheme scopes into the request context only when the deprecated
// enable-auth-scopes-on-context compatibility option is set.
// Please see https://github.com/oapi-codegen/oapi-codegen/issues/1524
func TestEnableAuthScopesOnContext(t *testing.T) {
	const spec = `
openapi: "3.0.0"
info:
  version: 1.0.0
  title: Test Auth Scopes Emission
components:
  securitySchemes:
    bearerAuth:
      type: http
      scheme: bearer
paths:
  /secured:
    get:
      operationId: secured
      security:
        - bearerAuth: ["read"]
      responses:
        '200':
          description: ok
`
	loader := openapi3.NewLoader()
	swagger, err := loader.LoadFromData([]byte(spec))
	require.NoError(t, err)

	opts := Configuration{
		PackageName: "api",
		Generate: GenerateOptions{
			StdHTTPServer: true,
			Models:        true,
		},
	}

	// By default, no context key types, scope constants, or context values
	// are generated.
	code, err := Generate(swagger, opts)
	require.NoError(t, err)
	assert.NotContains(t, code, "BearerAuthScopes")
	assert.NotContains(t, code, "bearerAuthContextKey")
	assert.NotContains(t, code, "context.WithValue")

	// With the compatibility option set, the legacy scope emission returns.
	opts.Compatibility.EnableAuthScopesOnContext = true
	code, err = Generate(swagger, opts)
	require.NoError(t, err)
	assert.Contains(t, code, `BearerAuthScopes bearerAuthContextKey = "bearerAuth.Scopes"`)
	assert.Contains(t, code, `ctx = context.WithValue(ctx, BearerAuthScopes, []string{"read"})`)
}

// TestEnumValueEscaping verifies that a string enum value containing a
// backslash is emitted as a valid, properly escaped Go string literal
// (the constants go through strconv.Quote).
// Please see https://github.com/oapi-codegen/oapi-codegen/issues/2180
func TestEnumValueEscaping(t *testing.T) {
	const spec = `
openapi: "3.0.0"
info:
  version: 1.0.0
  title: Enum escaping
paths: {}
components:
  schemas:
    AutoAccident:
      type: object
      properties:
        significant_injury:
          type: string
          enum: ["YES", "NO", "N\\A"]
`
	loader := openapi3.NewLoader()
	swagger, err := loader.LoadFromData([]byte(spec))
	require.NoError(t, err)

	opts := Configuration{
		PackageName:   "api",
		Generate:      GenerateOptions{Models: true},
		OutputOptions: OutputOptions{SkipPrune: true},
	}

	code, err := Generate(swagger, opts)
	require.NoError(t, err)

	// The spec-level value is the three characters N, \, A; the generated
	// constant must escape the backslash.
	assert.Contains(t, code, `= "N\\A"`)

	_, err = format.Source([]byte(code))
	require.NoError(t, err)
}

const securityScopesSharedSpec = `
openapi: "3.0.0"
info:
  version: 1.0.0
  title: Common
paths: {}
components:
  securitySchemes:
    BearerAuth:
      type: http
      scheme: bearer
`

const securityScopesUserSpec = `
openapi: "3.0.0"
info:
  version: 1.0.0
  title: User API
paths:
  /user:
    get:
      operationId: getUser
      security:
        - BearerAuth: ["read"]
        - LocalAuth: []
      responses:
        '200':
          description: ok
components:
  securitySchemes:
    BearerAuth:
      $ref: './common.yml#/components/securitySchemes/BearerAuth'
    LocalAuth:
      type: http
      scheme: basic
`

// loadSecurityScopesUserSpec writes the shared/user spec pair to disk and
// loads the user spec, resolving the cross-file security scheme $ref.
func loadSecurityScopesUserSpec(t *testing.T) *openapi3.T {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "common.yml"), []byte(securityScopesSharedSpec), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "user.yml"), []byte(securityScopesUserSpec), 0o600))

	loader := openapi3.NewLoader()
	loader.IsExternalRefsAllowed = true
	swagger, err := loader.LoadFromFile(filepath.Join(dir, "user.yml"))
	require.NoError(t, err)
	return swagger
}

// TestSecuritySchemeScopesWithImportMapping verifies that a security scheme
// $ref'd from an import-mapped spec aliases the scopes constant declared by
// the mapped package instead of declaring its own context key type, so
// shared middleware sees a single context key across generated packages.
// Please see https://github.com/oapi-codegen/oapi-codegen/issues/2383
func TestSecuritySchemeScopesWithImportMapping(t *testing.T) {
	swagger := loadSecurityScopesUserSpec(t)

	opts := Configuration{
		PackageName: "user",
		Generate: GenerateOptions{
			StdHTTPServer: true,
			Models:        true,
		},
		Compatibility: CompatibilityOptions{EnableAuthScopesOnContext: true},
		ImportMapping: map[string]string{"./common.yml": "example.com/common"},
	}

	code, err := Generate(swagger, opts)
	require.NoError(t, err)

	// The const block is column-aligned by gofmt, so collapse runs of
	// whitespace before matching the declarations.
	normalized := strings.Join(strings.Fields(code), " ")

	// The imported scheme aliases the shared constant — carrying the shared
	// package's context key type — and declares no local type; middleware
	// still references the constant by its local name.
	assert.Contains(t, normalized, "BearerAuthScopes = externalRef0.BearerAuthScopes")
	assert.NotContains(t, code, "bearerAuthContextKey")
	assert.Contains(t, code, `ctx = context.WithValue(ctx, BearerAuthScopes, []string{"read"})`)

	// The locally declared scheme keeps its own typed constant.
	assert.Contains(t, normalized, `LocalAuthScopes localAuthContextKey = "LocalAuth.Scopes"`)
}

// TestSecuritySchemeScopesWithoutImportMapping verifies that an external
// scheme $ref without an import-mapping entry keeps the historical behavior
// of declaring the context key type and constant locally.
func TestSecuritySchemeScopesWithoutImportMapping(t *testing.T) {
	swagger := loadSecurityScopesUserSpec(t)

	opts := Configuration{
		PackageName: "user",
		Generate: GenerateOptions{
			StdHTTPServer: true,
			Models:        true,
		},
		Compatibility: CompatibilityOptions{EnableAuthScopesOnContext: true},
	}

	code, err := Generate(swagger, opts)
	require.NoError(t, err)

	assert.Contains(t, code, `BearerAuthScopes bearerAuthContextKey = "BearerAuth.Scopes"`)
}

// TestSecuritySchemeScopesCurrentPackageMapping verifies that a scheme $ref'd
// from a spec mapped to the current package ("-") emits neither the type nor
// the constant: the sibling config generating that spec into the same package
// declares both.
func TestSecuritySchemeScopesCurrentPackageMapping(t *testing.T) {
	swagger := loadSecurityScopesUserSpec(t)

	opts := Configuration{
		PackageName: "user",
		Generate: GenerateOptions{
			StdHTTPServer: true,
			Models:        true,
		},
		Compatibility: CompatibilityOptions{EnableAuthScopesOnContext: true},
		ImportMapping: map[string]string{"./common.yml": "-"},
	}

	code, err := Generate(swagger, opts)
	require.NoError(t, err)

	// No local declarations for the shared scheme...
	assert.NotContains(t, code, "bearerAuthContextKey")
	assert.NotContains(t, code, `= "BearerAuth.Scopes"`)
	// ...but middleware references the sibling-declared constant.
	assert.Contains(t, code, `ctx = context.WithValue(ctx, BearerAuthScopes, []string{"read"})`)
}

// TestSecuritySchemeScopesWithoutOperations verifies that a spec holding only
// shared definitions (no paths) still exports the scopes constants, so that
// other packages can alias them via import-mapping.
func TestSecuritySchemeScopesWithoutOperations(t *testing.T) {
	loader := openapi3.NewLoader()
	swagger, err := loader.LoadFromData([]byte(securityScopesSharedSpec))
	require.NoError(t, err)

	opts := Configuration{
		PackageName: "common",
		Generate: GenerateOptions{
			Models: true,
		},
		Compatibility: CompatibilityOptions{EnableAuthScopesOnContext: true},
	}

	code, err := Generate(swagger, opts)
	require.NoError(t, err)

	assert.Contains(t, code, `BearerAuthScopes bearerAuthContextKey = "BearerAuth.Scopes"`)
}

// TestSortHandlerRegistrations verifies the sort-handler-registrations
// compatibility flag: by default handlers are registered in spec-declaration
// order (issue #1887), and setting the flag restores the historical
// lexicographic (by path) registration order.
func TestSortHandlerRegistrations(t *testing.T) {
	// Paths are declared in non-lexicographic order: zebra before apple.
	const spec = `
openapi: 3.0.0
info: { title: t, version: "1.0" }
paths:
  /zebra:
    get:
      operationId: getZebra
      responses: { '200': { description: ok } }
  /apple:
    get:
      operationId: getApple
      responses: { '200': { description: ok } }
`
	load := func() *openapi3.T {
		loader := openapi3.NewLoader()
		loader.IncludeOrigin = true // recover spec declaration order for SpecOrder
		swagger, err := loader.LoadFromData([]byte(spec))
		require.NoError(t, err)
		return swagger
	}

	base := Configuration{
		PackageName: "api",
		Generate:    GenerateOptions{FiberServer: true, Models: true},
	}

	regOrder := func(code string) (zebra, apple int) {
		return strings.Index(code, `options.BaseURL+"/zebra"`),
			strings.Index(code, `options.BaseURL+"/apple"`)
	}

	// Default: registration follows spec order — zebra before apple.
	code, err := Generate(load(), base)
	require.NoError(t, err)
	zebra, apple := regOrder(code)
	require.NotEqual(t, -1, zebra)
	require.NotEqual(t, -1, apple)
	assert.Less(t, zebra, apple, "default registration should follow spec order (zebra before apple)")

	// Flag set: registration restored to lexicographic order — apple before zebra.
	sorted := base
	sorted.Compatibility.SortHandlerRegistrations = true
	code, err = Generate(load(), sorted)
	require.NoError(t, err)
	zebra, apple = regOrder(code)
	require.NotEqual(t, -1, zebra)
	require.NotEqual(t, -1, apple)
	assert.Less(t, apple, zebra, "sort-handler-registrations should restore lexicographic order (apple before zebra)")
}

//go:embed test_spec.yaml
var testOpenAPIDefinition string

// TestDedupeImportLines covers the import block of the rendered imports
// template: a repeated import line is dropped, anything else is untouched.
func TestDedupeImportLines(t *testing.T) {
	src := "package p\n\nimport (\n\t\"time\"\n\n\t\"time\"\n\tfoo \"example.com/foo\"\n\t\"example.com/foo\"\n)\n\n// \"time\"\n// \"time\"\n"
	want := "package p\n\nimport (\n\t\"time\"\n\n\tfoo \"example.com/foo\"\n\t\"example.com/foo\"\n)\n\n// \"time\"\n// \"time\"\n"
	assert.Equal(t, want, dedupeImportLines(src))
}

// TestImportMapGoImportsSorted: GoImports ranges over a map, so without an
// explicit sort the order of the import lines varied from run to run. gofmt
// hides that by sorting the import block, but with output-options.skip-fmt the
// generated file differed between runs of the same binary.
func TestImportMapGoImportsSorted(t *testing.T) {
	im := importMap{
		"h.yaml":       {Name: "externalRef7", Path: "example.com/h"},
		"a.yaml":       {Name: "externalRef0", Path: "example.com/a"},
		"current.yaml": {Path: importMappingCurrentPackage},
		"f.yaml":       {Name: "externalRef5", Path: "example.com/f"},
		"c.yaml":       {Name: "externalRef2", Path: "example.com/c"},
		"g.yaml":       {Name: "externalRef6", Path: "example.com/g"},
		"b.yaml":       {Name: "externalRef1", Path: "example.com/b"},
		"e.yaml":       {Name: "externalRef4", Path: "example.com/e"},
		"d.yaml":       {Name: "externalRef3", Path: "example.com/d"},
		"noalias.yaml": {Path: "example.com/noalias"},
	}
	want := []string{
		`"example.com/noalias"`,
		`externalRef0 "example.com/a"`,
		`externalRef1 "example.com/b"`,
		`externalRef2 "example.com/c"`,
		`externalRef3 "example.com/d"`,
		`externalRef4 "example.com/e"`,
		`externalRef5 "example.com/f"`,
		`externalRef6 "example.com/g"`,
		`externalRef7 "example.com/h"`,
	}
	// Map iteration order is randomised per range loop, so repeat to make an
	// accidental sorted order vanishingly unlikely.
	for range 20 {
		assert.Equal(t, want, im.GoImports())
	}
}

// TestXGoTypeImportOfTemplatePackage: an x-go-type-import of a package
// the imports template already imports, such as time, was emitted twice and
// did not compile.
func TestXGoTypeImportOfTemplatePackage(t *testing.T) {
	const spec = `openapi: 3.0.0
info: {title: repro, version: "1.0.0"}
paths: {}
components:
  schemas:
    When:
      type: string
      format: date-time
      x-go-type: time.Time
      x-go-type-import:
        path: time
`
	code := generateSpec(t, spec)
	assert.Equal(t, 1, strings.Count(code, `"time"`), code)
}

// generateFromSpec loads an inline document, runs code generation with opts and
// checks that the output is valid Go.
func generateFromSpec(t *testing.T, spec string, opts Configuration) string {
	t.Helper()
	swagger, err := openapi3.NewLoader().LoadFromData([]byte(spec))
	require.NoError(t, err)
	code, err := Generate(swagger, opts)
	require.NoError(t, err)
	_, err = format.Source([]byte(code))
	require.NoError(t, err, "generated code must be valid Go:\n%s", code)
	return code
}

// TestEchoOperationMiddlewareKeyIsQuoted checks that the raw operationId, used
// as the key into OperationMiddlewares, is emitted through strconv.Quote. A
// double quote in it used to close the string literal and the rest ran as Go.
func TestEchoOperationMiddlewareKeyIsQuoted(t *testing.T) {
	const operationID = `x"]...); panic("code-injection"); //`
	spec := `openapi: "3.0.0"
info:
  title: t
  version: "1.0"
paths:
  /pets:
    get:
      operationId: '` + operationID + `'
      responses:
        "200":
          description: OK
`
	code := generateFromSpec(t, spec, Configuration{PackageName: "api", Generate: GenerateOptions{EchoServer: true}})
	assert.Contains(t, code, `options.OperationMiddlewares[`+strconv.Quote(operationID)+`]...)`)
	assert.NotContains(t, code, `); panic("code-injection"); //"]`)
}

// TestInitiatorContentTypeIsQuoted checks that a webhook initiator emits the
// request body's content type through strconv.Quote, as the client does. MIME
// parameters may legitimately carry quoted strings, and a crafted one used to
// splice runtime variables into the literal.
func TestInitiatorContentTypeIsQuoted(t *testing.T) {
	const contentType = `application/json; x="+targetURL+"`
	spec := `openapi: "3.1.0"
info:
  title: t
  version: "1.0"
paths: {}
webhooks:
  newResource:
    post:
      operationId: createResource
      requestBody:
        required: true
        content:
          '` + contentType + `':
            schema:
              type: object
      responses:
        "201":
          description: Created
`
	code := generateFromSpec(t, spec, Configuration{PackageName: "api", Generate: GenerateOptions{Client: true, Models: true}})
	assert.Contains(t, code, `RequestWithBody(targetURL, `+strconv.Quote(contentType)+`, bodyReader)`)
	assert.NotContains(t, code, `"application/json; x="+targetURL+""`)
}

// TestNonStringEnumValuesMustBeLiterals checks that an enum whose Go type is
// not a string only accepts values that are number or boolean literals, since
// they are emitted unquoted into the const block.
func TestNonStringEnumValuesMustBeLiterals(t *testing.T) {
	spec := func(values string) string {
		return `openapi: "3.0.0"
info:
  title: t
  version: "1.0"
paths: {}
components:
  schemas:
    Level:
      type: integer
      enum: [` + values + `]
`
	}
	opts := Configuration{PackageName: "api", Generate: GenerateOptions{Models: true}, OutputOptions: OutputOptions{SkipPrune: true}}

	code := generateFromSpec(t, spec("1, 2, 30"), opts)
	assert.Contains(t, code, "N30 Level = 30")

	swagger, err := openapi3.NewLoader().LoadFromData([]byte(spec(`1, '2 + 0; func init() { panic("code-injection") }; const _ = 3'`)))
	require.NoError(t, err)
	_, err = Generate(swagger, opts)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "is not a number or boolean literal")
}

// TestNonStringEnumNullValueHasNoConstant checks that null in a non-string
// enum, which is how a nullable enum allows null, is skipped instead of being
// emitted as the value <nil>, which is not a Go literal. See issue #2636.
func TestNonStringEnumNullValueHasNoConstant(t *testing.T) {
	spec := `openapi: "3.0.3"
info:
  title: t
  version: "1.0"
paths: {}
components:
  schemas:
    Level:
      type: integer
      nullable: true
      enum: [null, 1, 2]
      x-enum-varnames: [None, Low, High]
    Credits:
      oneOf:
        - type: number
          enum: [0]
        - type: number
          minimum: 1
          maximum: 1000
        - type: number
          nullable: true
          enum: [null]
`
	opts := Configuration{PackageName: "api", Generate: GenerateOptions{Models: true}, OutputOptions: OutputOptions{SkipPrune: true}}

	code := generateFromSpec(t, spec, opts)
	assert.NotContains(t, code, "<nil>")
	assert.Regexp(t, `Low\s+Level = 1`, code)
	assert.Regexp(t, `High\s+Level = 2`, code)
	assert.NotRegexp(t, `None\s+Level`, code)
	assert.Contains(t, code, "type Credits2 float32")
}

// TestSecurityScopesAreQuotedIndividually checks that scopes are rendered with
// strconv.Quote one by one. Joining raw values with `","` let a scope ending in
// a backslash escape the quote the joiner supplied, so the next scope ran as Go.
func TestSecurityScopesAreQuotedIndividually(t *testing.T) {
	spec := `openapi: "3.0.0"
info:
  title: t
  version: "1.0"
paths:
  /pets:
    get:
      operationId: listPets
      security:
        - oauth: ['a\', ',os.Exit(1)//']
      responses:
        "200":
          description: OK
components:
  securitySchemes:
    oauth:
      type: oauth2
      flows:
        implicit:
          authorizationUrl: https://example.com/auth
          scopes:
            'a\': first
            ',os.Exit(1)//': second
`
	code := generateFromSpec(t, spec, Configuration{
		PackageName:   "api",
		Generate:      GenerateOptions{EchoServer: true},
		Compatibility: CompatibilityOptions{EnableAuthScopesOnContext: true},
	})
	assert.Contains(t, code, `[]string{"a\\", ",os.Exit(1)//"}`)
	assert.NotContains(t, code, `,os.Exit(1)//"}`+"\n")
}

func TestChiUnimplementedDocComment(t *testing.T) {
	opts := Configuration{
		PackageName: "testswagger",
		Generate: GenerateOptions{
			ChiServer: true,
			Models:    true,
		},
	}

	loader := openapi3.NewLoader()
	swagger, err := loader.LoadFromData([]byte(`
openapi: 3.0.1
info:
  title: unimplemented
  version: 1.0.0
paths:
  /ping:
    get:
      operationId: ping
      responses:
        "200":
          description: ok
`))
	require.NoError(t, err)

	code, err := Generate(swagger, opts)
	require.NoError(t, err)

	// The doc comment must be directly attached to the type, with no blank
	// line in between, so that godoc and gopls render it.
	assert.Contains(t, code,
		"// Unimplemented server implementation that returns http.StatusNotImplemented for each endpoint.\ntype Unimplemented struct{}")
}

// TestImplicitDiscriminatorMappingKeyIsValidated checks that the name a $ref
// variant is mapped under when the discriminator has no mapping for it is
// validated like an explicit mapping key. It is written into the generated
// union's switch, and the schema name it comes from may otherwise contain a
// quote.
func TestImplicitDiscriminatorMappingKeyIsValidated(t *testing.T) {
	spec := `openapi: "3.0.0"
info:
  title: t
  version: "1.0"
paths: {}
components:
  schemas:
    Cat:
      type: object
      properties:
        petType: {type: string}
    'Dog"Name':
      type: object
      properties:
        petType: {type: string}
    Pet:
      oneOf:
        - $ref: '#/components/schemas/Cat'
        - $ref: '#/components/schemas/Dog"Name'
      discriminator:
        propertyName: petType
`
	opts := Configuration{PackageName: "api", Generate: GenerateOptions{Models: true}, OutputOptions: OutputOptions{SkipPrune: true}}
	swagger, err := openapi3.NewLoader().LoadFromData([]byte(spec))
	require.NoError(t, err)
	_, err = Generate(swagger, opts)
	require.Error(t, err)
	assert.Contains(t, err.Error(), `implicit discriminator mapping key for #/components/schemas/Dog"Name`)
	assert.Contains(t, err.Error(), "double quote")

	// A backslash would start an escape sequence in the generated
	// `case "Dog\Name":` label, which does not compile.
	swagger, err = openapi3.NewLoader().LoadFromData([]byte(strings.ReplaceAll(spec, `Dog"Name`, `Dog\Name`)))
	require.NoError(t, err)
	_, err = Generate(swagger, opts)
	require.Error(t, err)
	assert.Contains(t, err.Error(), `implicit discriminator mapping key for #/components/schemas/Dog\Name`)
	assert.Contains(t, err.Error(), "backslash")

	// The allOf merge assembles the same union from a member holding the
	// variants and another holding the discriminator.
	split := strings.Replace(spec, `    Pet:
      oneOf:
        - $ref: '#/components/schemas/Cat'
        - $ref: '#/components/schemas/Dog"Name'
      discriminator:
        propertyName: petType
`, `    Pet:
      allOf:
        - oneOf:
            - $ref: '#/components/schemas/Cat'
            - $ref: '#/components/schemas/Dog"Name'
        - discriminator:
            propertyName: petType
`, 1)
	require.NotEqual(t, spec, split)
	swagger, err = openapi3.NewLoader().LoadFromData([]byte(split))
	require.NoError(t, err)
	_, err = Generate(swagger, opts)
	require.Error(t, err)
	assert.Contains(t, err.Error(), `implicit discriminator mapping key for #/components/schemas/Dog"Name in schema "Pet"`)

	// The v1 merge generates each member on its own: the variants' member
	// has no discriminator, so no key is derived and the document generates.
	v1 := opts
	v1.Compatibility.OldMergeSchemas = true
	swagger, err = openapi3.NewLoader().LoadFromData([]byte(split))
	require.NoError(t, err)
	_, err = Generate(swagger, v1)
	require.NoError(t, err)
}

func TestNullableAdditionalPropertiesAccessors(t *testing.T) {
	const spec = `
openapi: 3.0.3
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    MyModel:
      type: object
      additionalProperties:
        type: string
        nullable: true
      properties:
        blabla:
          type: string
    Base:
      type: object
      properties:
        id:
          type: string
    MyAllOf:
      allOf:
        - $ref: '#/components/schemas/Base'
        - type: object
          properties:
            name:
              type: string
          additionalProperties:
            type: string
            nullable: true
    MyInlineAllOf:
      allOf:
        - type: object
          properties:
            a:
              type: string
          additionalProperties:
            type: string
            nullable: true
        - type: object
          properties:
            b:
              type: string
          additionalProperties:
            type: string
            nullable: true
`
	// v1 additionally accepts members that disagree on nullable, which v2
	// rejects.
	const v1Spec = spec + `
    MyMixedAllOf:
      allOf:
        - type: object
          properties:
            a:
              type: string
          additionalProperties:
            type: string
            nullable: true
        - type: object
          properties:
            b:
              type: string
          additionalProperties:
            type: string
`
	// structOf returns the declaration of the struct typeName.
	structOf := func(t *testing.T, code, typeName string) string {
		t.Helper()
		_, rest, found := strings.Cut(code, "type "+typeName+" struct {")
		require.True(t, found, "no struct %s", typeName)
		body, _, found := strings.Cut(rest, "\n}")
		require.True(t, found)
		return body
	}

	for _, merging := range []string{SchemaMergingV1, SchemaMergingV2, SchemaMergingV3} {
		t.Run("schema-merging-behavior="+merging, func(t *testing.T) {
			resetGlobalState(t)

			// Under v1 the map of an allOf has never held pointers for a
			// nullable element, and that is kept; everywhere else the
			// element is a pointer.
			input := spec
			elemTypes := map[string]string{"MyModel": "*string", "MyAllOf": "*string", "MyInlineAllOf": "*string"}
			if merging == SchemaMergingV1 {
				input = v1Spec
				elemTypes = map[string]string{"MyModel": "*string", "MyAllOf": "string", "MyInlineAllOf": "string", "MyMixedAllOf": "string"}
			}

			swagger, err := openapi3.NewLoader().LoadFromData([]byte(input))
			require.NoError(t, err)

			code, err := Generate(swagger, Configuration{
				PackageName:   "api",
				Generate:      GenerateOptions{Models: true},
				Compatibility: CompatibilityOptions{SchemaMergingBehavior: merging},
				OutputOptions: OutputOptions{SkipPrune: true},
			})
			require.NoError(t, err)

			// The struct declares the map once, and the accessors use its
			// element type.
			for typeName, elemType := range elemTypes {
				body := structOf(t, code, typeName)
				assert.Equal(t, 1, strings.Count(body, "AdditionalProperties "), "%s declares AdditionalProperties once", typeName)
				assert.Regexp(t, `AdditionalProperties\s+map\[string\]`+regexp.QuoteMeta(elemType)+" `json:\"-\"`", body)
				assert.Contains(t, code, "func (a "+typeName+") Get(fieldName string) (value "+elemType+", found bool) {")
				assert.Contains(t, code, "func (a *"+typeName+") Set(fieldName string, value "+elemType+") {")
			}
		})
	}
}

// TestRequiredHeaderWrappedErrorIsLowercase checks that the error wrapped in
// RequiredHeaderError for a missing required header starts with a lowercase
// letter, as Go error strings should (staticcheck ST1005). The message
// returned by RequiredHeaderError.Error() is unchanged.
func TestRequiredHeaderWrappedErrorIsLowercase(t *testing.T) {
	loader := openapi3.NewLoader()
	swagger, err := loader.LoadFromData([]byte(`
openapi: 3.1.0
info:
  title: required header
  version: 1.0.0
paths:
  /ping:
    get:
      operationId: ping
      parameters:
        - name: X-Request-Id
          in: header
          required: true
          schema:
            type: string
      responses:
        "200":
          description: ok
webhooks:
  event:
    post:
      operationId: onEvent
      parameters:
        - name: X-Signature
          in: header
          required: true
          schema:
            type: string
      responses:
        "200":
          description: ok
`))
	require.NoError(t, err)

	servers := map[string]GenerateOptions{
		"chi":      {ChiServer: true, Models: true},
		"gorilla":  {GorillaServer: true, Models: true},
		"std-http": {StdHTTPServer: true, Models: true},
	}
	for name, generate := range servers {
		t.Run(name, func(t *testing.T) {
			code, err := Generate(swagger, Configuration{PackageName: "api", Generate: generate})
			require.NoError(t, err)

			assert.Contains(t, code, `fmt.Errorf("header parameter X-Request-Id is required, but not found")`)
			assert.NotContains(t, code, `fmt.Errorf("Header parameter`)
			// The message returned by the error type is unchanged.
			assert.Contains(t, code, `return fmt.Sprintf("Header parameter %s is required, but not found", e.ParamName)`)
		})
	}

	t.Run("std-http webhook receiver", func(t *testing.T) {
		code, err := Generate(swagger, Configuration{PackageName: "api", Generate: GenerateOptions{StdHTTPServer: true, Models: true}})
		require.NoError(t, err)
		assert.Contains(t, code, `fmt.Errorf("header parameter X-Signature is required, but not found")`)
	})
}

func TestClientComponentResponseAliasUsesDeclaredType(t *testing.T) {
	specYAML := `openapi: 3.0.3
info:
  title: repro
  version: 1.0.0
paths:
  /things:
    get:
      operationId: listThings
      responses:
        '400':
          $ref: '#/components/responses/Alias'
components:
  responses:
    Alias:
      $ref: '#/components/responses/BadRequest'
    BadRequest:
      description: Invalid request
      content:
        application/json:
          schema:
            type: object
            properties:
              message:
                type: string
`
	loader := openapi3.NewLoader()
	spec, err := loader.LoadFromData([]byte(specYAML))
	require.NoError(t, err)
	code, err := Generate(spec, Configuration{
		PackageName: "repro",
		Generate:    GenerateOptions{Models: true, Client: true},
	})
	require.NoError(t, err)
	assert.Contains(t, code, "JSON400 *BadRequest")
	assert.NotContains(t, code, "*Alias")
}

// An enum nested in a response gets constants and a Valid method whenever the
// client types the response, so its type has to be declared too, once. The
// servers type JSON only, and name HAL+JSON differently from the client, so
// nothing declared the client's types for XML, YAML and HAL+JSON (issue #2750).
func TestResponseNestedEnumTypesAreDeclaredOnce(t *testing.T) {
	const enumSchema = `{type: object, properties: {reason: {type: string, enum: [queue_full, job_locked]}}}`
	// conflict is a 409 response with enumSchema under each given media type.
	conflict := func(mediaTypes ...string) string {
		var content []string
		for _, mediaType := range mediaTypes {
			content = append(content, strconv.Quote(mediaType)+": {schema: "+enumSchema+"}")
		}
		return "{description: Conflict, content: {" + strings.Join(content, ", ") + "}}"
	}
	// listJobs is a document whose one operation, listJobs, has the given 409
	// response.
	listJobs := func(response string) string {
		return `
openapi: 3.0.3
info: {title: Job API, version: "1"}
paths:
  /jobs:
    get:
      operationId: listJobs
      responses:
        '409': ` + response
	}

	for _, tc := range []struct {
		name         string
		spec         string
		contentTypes map[string][]string
		wantType     string
	}{
		{name: "xml", spec: listJobs(conflict("application/xml")), wantType: "ListJobs409XMLResponseBodyReason"},
		{name: "text xml", spec: listJobs(conflict("text/xml")), wantType: "ListJobs409XMLResponseBodyReason"},
		{name: "yaml", spec: listJobs(conflict("application/yaml")), wantType: "ListJobs409YAMLResponseBodyReason"},
		{name: "text yaml", spec: listJobs(conflict("text/x-yaml")), wantType: "ListJobs409YAMLResponseBodyReason"},
		{name: "hal json", spec: listJobs(conflict("application/hal+json")), wantType: "ListJobs409HALJSONResponseBodyReason"},
		// The servers declare this one; it must not be declared a second time.
		{name: "json", spec: listJobs(conflict("application/json")), wantType: "ListJobs409JSONResponseBodyReason"},
		{name: "json and xml", spec: listJobs(conflict("application/json", "application/xml")), wantType: "ListJobs409XMLResponseBodyReason"},
		// Both media types are XML to the client, so they share one type name.
		{name: "two xml media types", spec: listJobs(conflict("application/xml", "text/xml")), wantType: "ListJobs409XMLResponseBodyReason"},
		// With a short name of its own the servers name XML as the client does.
		{
			name:         "xml with a short name",
			spec:         listJobs(conflict("application/xml")),
			contentTypes: map[string][]string{"XML": {`^application/xml$`}},
			wantType:     "ListJobs409XMLResponseBodyReason",
		},
		{
			name: "component response",
			spec: listJobs(`{$ref: '#/components/responses/Conflict'}
components:
  responses:
    Conflict: ` + conflict("application/xml")),
			wantType: "ListJobs409XMLResponseBodyReason",
		},
		{
			name: "webhook",
			spec: `
openapi: 3.1.0
info: {title: Job API, version: "1"}
paths: {}
webhooks:
  jobDone:
    post:
      operationId: jobDone
      responses:
        '409': ` + conflict("application/xml"),
			wantType: "JobDone409XMLResponseBodyReason",
		},
		{
			name: "callback",
			spec: `
openapi: 3.0.3
info: {title: Job API, version: "1"}
paths:
  /jobs:
    post:
      operationId: createJob
      responses:
        '202': {description: Accepted}
      callbacks:
        jobDone:
          '{$request.query.callbackUrl}':
            post:
              operationId: jobDone
              responses:
                '409': ` + conflict("application/xml"),
			wantType: "JobDone409XMLResponseBodyReason",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			swagger, err := openapi3.NewLoader().LoadFromData([]byte(tc.spec))
			require.NoError(t, err)

			code, err := Generate(swagger, Configuration{
				PackageName:   "api",
				Generate:      GenerateOptions{Models: true},
				OutputOptions: OutputOptions{ContentTypes: tc.contentTypes},
			})
			require.NoError(t, err)

			declarations := func(typeName string) int {
				return len(regexp.MustCompile(`(?m)^type `+typeName+` `).FindAllString(code, -1))
			}
			assert.Equal(t, 1, declarations(tc.wantType), "declarations of %s in:\n%s", tc.wantType, code)

			// Whatever else has enum constants must be declared once as well.
			enums := regexp.MustCompile(`(?m)^// Defines values for (\w+)\.$`).FindAllStringSubmatch(code, -1)
			require.NotEmpty(t, enums)
			for _, enum := range enums {
				assert.Equal(t, 1, declarations(enum[1]), "declarations of %s in:\n%s", enum[1], code)
			}
		})
	}
}

// requireGeneratedCodeTypeChecks type-checks generated source so identifier
// redeclarations that format.Source accepts still fail the test.
func requireGeneratedCodeTypeChecks(t *testing.T, code string) {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "api.go", code, parser.AllErrors)
	require.NoError(t, err)
	conf := types.Config{Importer: importer.Default()}
	_, err = conf.Check("api", fset, []*ast.File{file}, nil)
	require.NoError(t, err, "generated code must type-check:\n%s", code)
}

// TestEnumConstantCollidesWithEnumTypeNameIssue1226 reproduces
// https://github.com/oapi-codegen/oapi-codegen/issues/1226: the inline enum
// constant Foo collides with the enum type Foo.
func TestEnumConstantCollidesWithEnumTypeNameIssue1226(t *testing.T) {
	const spec = `
openapi: 3.0.2
info:
  title: issue 1226
  version: "1.0"
paths:
  "/name/as/enum":
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/ContainsEnum"
  "/name/as/type/{foo}":
    post:
      parameters:
        - name: foo
          in: path
          required: true
          schema:
            $ref: "#/components/schemas/Foo"
components:
  schemas:
    ContainsEnum:
      properties:
        object:
          enum:
            - foo
          type: string
    Foo:
      enum:
        - value
      type: string
`
	code := generateFromSpec(t, spec, Configuration{
		PackageName: "api",
		Generate:    GenerateOptions{Models: true},
	})
	requireGeneratedCodeTypeChecks(t, code)

	assert.Regexp(t, `(?m)^\s*ContainsEnumObjectFoo\s+ContainsEnumObject\s*= "foo"$`, code)
	assert.Regexp(t, `(?m)^type Foo string$`, code)
	assert.Regexp(t, `(?m)^\s*Value\s+Foo\s*= "value"$`, code)
	assert.NotRegexp(t, `(?m)^\s*Foo\s+ContainsEnumObject\s*= "foo"$`, code)
}

func modelsSkipPrune() Configuration {
	return Configuration{
		PackageName:   "api",
		Generate:      GenerateOptions{Models: true},
		OutputOptions: OutputOptions{SkipPrune: true},
	}
}

func generateFromSpecWithin(t *testing.T, timeout time.Duration, spec string, opts Configuration) string {
	t.Helper()
	type result struct {
		code string
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		swagger, err := openapi3.NewLoader().LoadFromData([]byte(spec))
		if err != nil {
			ch <- result{err: err}
			return
		}
		code, err := Generate(swagger, opts)
		ch <- result{code: code, err: err}
	}()
	select {
	case r := <-ch:
		require.NoError(t, r.err)
		_, err := format.Source([]byte(r.code))
		require.NoError(t, err, "generated code must be valid Go:\n%s", r.code)
		return r.code
	case <-time.After(timeout):
		t.Fatal("code generation did not terminate")
		return ""
	}
}

func TestEnumConstantCollidesWithComponentEnumTypeName(t *testing.T) {
	statusFirst := `
openapi: 3.0.3
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    Status:
      type: string
      enum: [color]
    Color:
      type: string
      enum: [red]
`
	colorFirst := `
openapi: 3.0.3
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    Color:
      type: string
      enum: [red]
    Status:
      type: string
      enum: [color]
`
	for _, spec := range []string{statusFirst, colorFirst} {
		code := generateFromSpec(t, spec, modelsSkipPrune())
		requireGeneratedCodeTypeChecks(t, code)
		assert.Regexp(t, `(?m)^\s*StatusColor\s+Status\s*= "color"$`, code)
		assert.Regexp(t, `(?m)^\s*Red\s+Color\s*= "red"$`, code)
		assert.Regexp(t, `(?m)^type Color string$`, code)
		assert.NotRegexp(t, `(?m)^\s*Color\s+Status\s*= "color"$`, code)
	}
}

func TestEnumConstantsCollideWithSharedTypeName(t *testing.T) {
	const spec = `
openapi: 3.0.3
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    Status:
      type: string
      enum: [color]
    Kind:
      type: string
      enum: [color]
    Color:
      type: string
      enum: [red]
`
	code := generateFromSpec(t, spec, modelsSkipPrune())
	requireGeneratedCodeTypeChecks(t, code)
	assert.Regexp(t, `(?m)^\s*StatusColor\s+Status\s*= "color"$`, code)
	assert.Regexp(t, `(?m)^\s*KindColor\s+Kind\s*= "color"$`, code)
	assert.Regexp(t, `(?m)^\s*Red\s+Color\s*= "red"$`, code)
	assert.Regexp(t, `(?m)^type Color string$`, code)
}

func TestEnumConstantTypeNameCascade(t *testing.T) {
	const spec = `
openapi: 3.0.3
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    Status:
      type: string
      enum: [color]
    Color:
      type: string
      enum: [red]
    Other:
      type: string
      enum: [StatusColor]
`
	code := generateFromSpec(t, spec, modelsSkipPrune())
	requireGeneratedCodeTypeChecks(t, code)
	assert.Regexp(t, `(?m)^\s*StatusColor\s+Status\s*= "color"$`, code)
	assert.Regexp(t, `(?m)^\s*OtherStatusColor\s+Other\s*= "StatusColor"$`, code)
	assert.Regexp(t, `(?m)^\s*Red\s+Color\s*= "red"$`, code)
}

func TestEnumConstantTypeNameResidualCollisionTerminates(t *testing.T) {
	const spec = `
openapi: 3.0.3
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    Status:
      type: string
      enum: [color]
    Color:
      type: string
      enum: [red]
    StatusColor:
      type: string
      enum: [blue]
`
	code := generateFromSpecWithin(t, 5*time.Second, spec, modelsSkipPrune())
	assert.Regexp(t, `(?m)^\s*StatusColor\s+Status\s*= "color"$`, code)
	assert.Regexp(t, `(?m)^type StatusColor string$`, code)
	assert.Regexp(t, `(?m)^type Color string$`, code)
}

func TestEnumConstantCollidesWithObjectTypeNameIssue549(t *testing.T) {
	const spec = `
openapi: 3.0.2
info: {title: issue 549, version: "1.0"}
paths:
  "/name/as/enum":
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/ContainsEnum"
components:
  schemas:
    ContainsEnum:
      properties:
        object:
          enum: [foo]
          type: string
    Foo:
      type: object
      properties:
        id:
          type: string
`
	code := generateFromSpec(t, spec, modelsSkipPrune())
	requireGeneratedCodeTypeChecks(t, code)
	assert.Regexp(t, `(?m)^\s*ContainsEnumObjectFoo\s+ContainsEnumObject\s*= "foo"$`, code)
	assert.Regexp(t, `(?m)^type Foo struct`, code)
}

func TestEnumConstantTypeNameCompatibilityFlags(t *testing.T) {
	const issueSpec = `
openapi: 3.0.2
info: {title: issue 1226, version: "1.0"}
paths:
  "/name/as/enum":
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/ContainsEnum"
  "/name/as/type/{foo}":
    post:
      parameters:
        - name: foo
          in: path
          required: true
          schema:
            $ref: "#/components/schemas/Foo"
components:
  schemas:
    ContainsEnum:
      properties:
        object:
          enum: [foo]
          type: string
    Foo:
      enum: [value]
      type: string
`
	t.Run("always-prefix-enum-values", func(t *testing.T) {
		opts := modelsSkipPrune()
		opts.Compatibility.AlwaysPrefixEnumValues = true
		code := generateFromSpec(t, issueSpec, opts)
		requireGeneratedCodeTypeChecks(t, code)
		assert.Regexp(t, `(?m)^\s*ContainsEnumObjectFoo\s+ContainsEnumObject\s*= "foo"$`, code)
		assert.Regexp(t, `(?m)^\s*FooValue\s+Foo\s*= "value"$`, code)
		assert.Regexp(t, `(?m)^type Foo string$`, code)
	})
	t.Run("old-enum-conflicts", func(t *testing.T) {
		opts := modelsSkipPrune()
		opts.Compatibility.OldEnumConflicts = true
		code := generateFromSpec(t, issueSpec, opts)
		requireGeneratedCodeTypeChecks(t, code)
		assert.Regexp(t, `(?m)^\s*ContainsEnumObjectFoo\s+ContainsEnumObject\s*= "foo"$`, code)
		assert.Regexp(t, `(?m)^\s*FooValue\s+Foo\s*= "value"$`, code)
		assert.Regexp(t, `(?m)^type Foo string$`, code)
	})
	t.Run("disable-enum-value-conflict-resolution", func(t *testing.T) {
		opts := modelsSkipPrune()
		opts.Compatibility.DisableEnumValueConflictResolution = true

		code := generateFromSpec(t, issueSpec, opts)
		requireGeneratedCodeTypeChecks(t, code)
		assert.Regexp(t, `(?m)^\s*ContainsEnumObjectFoo\s+ContainsEnumObject\s*= "foo"$`, code)
		assert.Regexp(t, `(?m)^type Foo string$`, code)
		assert.Regexp(t, `(?m)^\s*Value\s+Foo\s*= "value"$`, code)

		const crossSpec = `
openapi: "3.0.0"
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    AState:
      type: string
      enum: [running, migrating]
    BState:
      type: string
      enum: [running]
    CState:
      type: string
      enum: [migrating]
`
		cross := generateFromSpec(t, crossSpec, opts)
		requireGeneratedCodeTypeChecks(t, cross)
		assert.Regexp(t, `(?m)^\s*AStateRunning\s+AState\s*= "running"$`, cross)
		assert.Regexp(t, `(?m)^\s*AStateMigrating\s+AState\s*= "migrating"$`, cross)
		assert.Regexp(t, `(?m)^\s*BStateRunning\s+BState\s*= "running"$`, cross)
		assert.Regexp(t, `(?m)^\s*Migrating\s+CState\s*= "migrating"$`, cross)
		assert.NotRegexp(t, `(?m)^\s*CStateMigrating\s+CState\s*= "migrating"$`, cross)
	})
}

func TestEnumVarNamesCollideWithEnumTypeName(t *testing.T) {
	const spec = `
openapi: 3.0.3
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    ContainsEnum:
      type: object
      properties:
        object:
          type: string
          enum: [foo]
          x-enum-varnames: [Foo]
    Foo:
      type: string
      enum: [value]
`
	code := generateFromSpec(t, spec, modelsSkipPrune())
	requireGeneratedCodeTypeChecks(t, code)
	assert.Regexp(t, `(?m)^\s*ContainsEnumObjectFoo\s+ContainsEnumObject\s*= "foo"$`, code)
	assert.Regexp(t, `(?m)^type Foo string$`, code)
	assert.NotRegexp(t, `(?m)^\s*Foo\s+ContainsEnumObject\s*= "foo"$`, code)
}

func TestInlineParameterEnumCollidesWithTypeName(t *testing.T) {
	const spec = `
openapi: 3.0.3
info: {title: param, version: "1"}
paths:
  /x:
    get:
      parameters:
        - name: bar
          in: query
          schema:
            type: string
            enum: [foo]
      responses:
        "200":
          description: ok
components:
  schemas:
    Foo:
      type: string
      enum: [value]
`
	code := generateFromSpec(t, spec, modelsSkipPrune())
	requireGeneratedCodeTypeChecks(t, code)
	assert.Regexp(t, `(?m)^\s*GetXParamsBarFoo\s+GetXParamsBar\s*= "foo"$`, code)
	assert.Regexp(t, `(?m)^type Foo string$`, code)
	assert.Regexp(t, `(?m)^\s*Value\s+Foo\s*= "value"$`, code)
	assert.NotRegexp(t, `(?m)^\s*Foo\s+GetXParamsBar\s*= "foo"$`, code)
}

func TestEnumConstantTypeNameVerbatimDoesNotPrefix(t *testing.T) {
	const spec = `
openapi: 3.0.3
info: {title: verbatim, version: "1"}
paths: {}
components:
  schemas:
    ContainsEnum:
      type: object
      properties:
        object:
          type: string
          enum: [foo]
          x-enum-varnames: [Foo]
    Foo:
      type: string
      enum: [value]
`
	opts := modelsSkipPrune()
	opts.OutputOptions.Naming.ExplicitNames = ExplicitNamesVerbatim
	code := generateFromSpecWithin(t, 5*time.Second, spec, opts)
	assert.Regexp(t, `(?m)^\s*Foo\s+ContainsEnumObject\s*= "foo"$`, code)
	assert.Regexp(t, `(?m)^type Foo string$`, code)
	assert.NotRegexp(t, `(?m)^\s*ContainsEnumObjectFoo\s+ContainsEnumObject\s*= "foo"$`, code)
}

func TestEnumConstantTypeNameKeepUnderscores(t *testing.T) {
	const spec = `
openapi: 3.0.3
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    Status:
      type: string
      enum: [color]
    Color:
      type: string
      enum: [dark_red]
`
	opts := modelsSkipPrune()
	opts.OutputOptions.Naming.EnumValues.KeepUnderscores = true
	code := generateFromSpec(t, spec, opts)
	requireGeneratedCodeTypeChecks(t, code)
	assert.Regexp(t, `(?m)^\s*StatusColor\s+Status\s*= "color"$`, code)
	assert.Regexp(t, `(?m)^\s*Dark_Red\s+Color\s*= "dark_red"$`, code)
	assert.Regexp(t, `(?m)^type Color string$`, code)
}
