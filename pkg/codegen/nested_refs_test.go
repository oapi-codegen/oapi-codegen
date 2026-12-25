package codegen

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/oapi-codegen/oapi-codegen/v2/pkg/util"
)

const nestedRefsSpec = `openapi: 3.0.3
info: {title: t, version: "1"}
paths:
  /orders/{id}:
    get:
      operationId: getOrder
      parameters:
        - {name: id, in: path, required: true, schema: {type: string, format: uuid}}
        - {name: state, in: query, schema: {$ref: "#/components/schemas/Order/properties/state"}}
        - {$ref: "#/components/parameters/Page"}
      responses:
        "200":
          description: An order
          headers:
            X-Count: {schema: {type: integer}}
            X-Order: {schema: {type: object}, examples: {Empty: {$ref: "#/paths/~1orders~1%7Bid%7D/get/responses/200/content/application~1json/examples/Empty"}}}
          links: {Next: {operationId: getCart}}
          content:
            application/json:
              schema: {$ref: "#/components/schemas/Order"}
              examples: {Empty: {value: {}}}
        "404":
          description: Not found
          content:
            application/json:
              schema: {type: object, required: [reason], properties: {reason: {type: string}}}
        default: {$ref: "#/components/responses/Failure"}
    put:
      operationId: putOrder
      parameters:
        - {name: id, in: path, required: true, schema: {type: string, format: uuid}}
      requestBody: {content: {application/json: {schema: {type: object, properties: {shelf: {$ref: "#/components/schemas/Shelf"}}}}}}
      responses:
        "204": {description: Changed}
      callbacks:
        changed:
          "{$request.body#/url}":
            post:
              operationId: orderChanged
              requestBody:
                content:
                  application/json:
                    schema: {$ref: "#/components/schemas/Order/properties/address"}
              responses:
                "204": {description: Received}
    patch:
      operationId: patchOrder
      parameters:
        - {$ref: "#/paths/~1orders~1%7Bid%7D/delete/parameters/0"}
      requestBody: {$ref: "#/paths/~1orders~1%7Bid%7D/put/requestBody"}
      responses:
        "200":
          description: Changed
          headers: {X-Count: {$ref: "#/paths/~1orders~1%7Bid%7D/get/responses/200/headers/X-Count"}}
          links: {Next: {$ref: "#/paths/~1orders~1%7Bid%7D/get/responses/200/links/Next"}}
          content:
            application/json:
              schema: {type: object}
              examples: {Empty: {$ref: "#/paths/~1orders~1%7Bid%7D/get/responses/200/content/application~1json/examples/Empty"}}
              encoding: {id: {headers: {X-Count: {$ref: "#/components/headers/Count"}}}}
    delete:
      operationId: deleteOrder
      parameters:
        - {$ref: "#/paths/~1orders~1%7Bid%7D/get/parameters/0"}
        - {$ref: "#/paths/~1orders~1%7Bid%7D/get/parameters/2"}
      responses:
        "204": {description: Deleted}
        "404": {$ref: "#/paths/~1orders~1%7Bid%7D/get/responses/404"}
        default: {$ref: "#/paths/~1orders~1%7Bid%7D/get/responses/default"}
  /carts:
    get:
      operationId: getCart
      responses:
        "200": {description: A cart, content: {application/json: {schema: {type: string}}}}
  /purchases:
    $ref: "#/paths/~1carts"
    parameters:
      - {name: city, in: query, schema: {$ref: "#/components/schemas/Order/properties/address/properties/city"}}
    get:
      operationId: getPurchase
      parameters:
        - {name: state, in: query, schema: {$ref: "#/components/schemas/Order/properties/state"}}
      responses:
        "200": {description: A purchase, content: {application/json: {schema: {type: object, properties: {price: {type: integer}}}}}}
components:
  headers:
    Count: {schema: {type: integer, format: int32}}
  parameters:
    Page: {name: page, in: query, schema: {type: integer}}
  responses:
    Failure:
      description: Failed
      content:
        application/json:
          schema: {$ref: "#/components/schemas/Order/properties/state"}
    Line:
      description: The same name and type as a schema
      content:
        application/json:
          schema: {$ref: "#/components/schemas/Order/properties/lines/items"}
  schemas:
    Address: {type: object, required: [city], properties: {city: {type: string}}}
    Line: {type: object, properties: {amount: {type: integer}}}
    Shelf: {type: object, properties: {row: {type: integer}}}
    Archive: {type: object, properties: {entry: {type: object, properties: {shelf: {$ref: "#/components/schemas/Shelf"}}}}}
    Action: {type: object, properties: {kind: {type: string}}, discriminator: {propertyName: kind, mapping: {pay: "#/pay_action"}}}
    Order:
      type: object
      properties:
        state: {type: string, enum: [open, paid], x-enum-varnames: [Unpaid, Paid]}
        parent: {$ref: "#/components/schemas/Order"}
        address: {$ref: "#/components/schemas/Address"}
        lines: {type: array, items: {type: object, properties: {amount: {type: integer}}}}
        seller: {type: object, properties: {address: {$ref: "#/components/schemas/Refund/properties/address"}}}
        note: {type: string, x-go-name: Remark}
        place: {$ref: "#/components/schemas/Place"}
        village: {$ref: "#/components/schemas/Refund/properties/village"}
    Refund:
      type: object
      properties:
        line: {$ref: "#/components/schemas/Order/properties/lines/items"}
        address: {$ref: "#/components/schemas/Order/properties/address"}
        seller: {$ref: "#/components/schemas/Order/properties/seller"}
        city: {$ref: "#/components/schemas/Order/properties/address/properties/city"}
        chained: {$ref: "#/components/schemas/Refund/properties/city"}
        town: {$ref: "#/components/schemas/Refund/properties/city", x-go-name: Hometown}
        village: {$ref: "#/components/schemas/Refund/properties/town", x-go-name: Village}
        note: {$ref: "#/components/schemas/Order/properties/note", x-go-name: Comment}
        site: {$ref: "#/components/schemas/Order/properties/place"}
        people: {type: array, items: {$ref: "#/components/schemas/Legacy~1Order/properties/person"}}
        lines: {type: object, additionalProperties: {$ref: "#/components/schemas/Order/properties/lines/items"}}
        payer: {anyOf: [{$ref: "#/components/schemas/Legacy~1Order/properties/person"}, {$ref: "#/components/schemas/Company"}]}
        described: {$ref: "#/components/schemas/Legacy~1Order/properties/described"}
        renamed: {$ref: "#/components/schemas/Legacy~1Order/properties/renamed"}
        size: {$ref: "#/components/schemas/Legacy~1Order/definitions/size"}
        place: {$ref: "#/components/schemas/Legacy~1Order/definitions/place"}
        contact: {oneOf: [{$ref: "#/components/schemas/Legacy~1Order/properties/person"}, {$ref: "#/components/schemas/Company"}]}
        owner: {allOf: [{$ref: "#/components/schemas/Legacy~1Order/properties/person"}], description: Who gets the money}
        purchase: {$ref: "#/paths/~1purchases/get/responses/200/content/application~1json/schema"}
        labelled: {$ref: "#/components/schemas/Order/properties/state", x-go-name: Phase}
        moved: {$ref: "#/components/schemas/Legacy~1Order/properties/renamed", x-go-name: Moved}
        id: {$ref: "#/paths/~1orders~1%7Bid%7D/get/parameters/0/schema"}
        order: {$ref: "#/paths/~1orders~1%7Bid%7D/get/responses/200/content/application~1json/schema"}
        guest: {$ref: "#/components/schemas/Guest/allOf/0"}
        archived: {allOf: [{$ref: "#/components/schemas/Archive/properties/entry"}, {type: object, properties: {since: {type: string}}}]}
        typed: {$ref: "#/components/schemas/Order/properties/seller", x-go-type: string}
        count: {$ref: "#/components/headers/Count/schema"}
        grandparent: {$ref: "#/components/schemas/Order/properties/parent/properties/parent/properties/state"}
    Guest: {allOf: [{type: object, required: [kind], properties: {kind: {type: string}, badge: {type: string}}}]}
    Legacy/Order:
      type: object
      definitions:
        size: {allOf: [{type: object, properties: {width: {type: integer}}}]}
        place: {$ref: "#/components/schemas/Address"}
      properties:
        renamed: {$ref: "#/components/schemas/Address", x-go-name: Destination, x-oapi-codegen-extra-tags: {db: address}}
        person: {$ref: "#/components/schemas/Person"}
        described: {$ref: "#/components/schemas/Address", description: Has no effect before OpenAPI 3.1}
    Place: {$ref: "#/components/schemas/Address", x-oapi-codegen-extra-tags: {db: place}}
    Person: {type: object, required: [kind], properties: {kind: {type: string}}}
    Company: {type: object, required: [kind], properties: {kind: {type: string}, vat: {type: string}}}
    Team:
      type: object
      properties:
        lead: {$ref: "#/components/schemas/Member"}
        members: {type: array, items: {$ref: "#/components/schemas/Member"}}
        deputies: {type: array, items: {$ref: "#/components/schemas/Team/properties/lead"}}
    Member:
      type: object
      properties:
        colleagues: {$ref: "#/components/schemas/Team/properties/members"}
        deputies: {$ref: "#/components/schemas/Team/properties/deputies"}
`

// writtenOutRefs has what a person would write in nestedRefsSpec instead of each $ref.
var writtenOutRefs = strings.NewReplacer(
	`{$ref: "#/components/schemas/Order/properties/state"}`, `{type: string, enum: [open, paid], x-enum-varnames: [Unpaid, Paid]}`,
	`{$ref: "#/paths/~1orders~1%7Bid%7D/get/parameters/0"}`, `{name: id, in: path, required: true, schema: {type: string, format: uuid}}`,
	`{$ref: "#/paths/~1orders~1%7Bid%7D/get/parameters/2"}`, `{$ref: "#/components/parameters/Page"}`,
	`{$ref: "#/paths/~1orders~1%7Bid%7D/delete/parameters/0"}`, `{name: id, in: path, required: true, schema: {type: string, format: uuid}}`,
	`{$ref: "#/paths/~1orders~1%7Bid%7D/get/responses/404"}`, `{description: Not found, content: {application/json: {schema: {type: object, required: [reason], properties: {reason: {type: string}}}}}}`,
	`{$ref: "#/components/schemas/Refund/properties/village"}`, `{type: string, x-go-name: Village}`,
	`{$ref: "#/components/schemas/Refund/properties/town", x-go-name: Village}`, `{type: string, x-go-name: Village}`,
	`{$ref: "#/components/schemas/Order/properties/note", x-go-name: Comment}`, `{type: string, x-go-name: Comment}`,
	`{$ref: "#/components/schemas/Order/properties/place"}`, `{$ref: "#/components/schemas/Place"}`,
	`{$ref: "#/components/schemas/Legacy~1Order/properties/described"}`, `{$ref: "#/components/schemas/Address"}`,
	`{$ref: "#/components/schemas/Team/properties/lead"}`, `{$ref: "#/components/schemas/Member"}`,
	`{$ref: "#/components/schemas/Team/properties/deputies"}`, `{type: array, items: {$ref: "#/components/schemas/Member"}}`,
	`{$ref: "#/components/schemas/Team/properties/members"}`, `{type: array, items: {$ref: "#/components/schemas/Member"}}`,
	`{$ref: "#/components/schemas/Order/properties/lines/items"}`, `{type: object, properties: {amount: {type: integer}}}`,
	`{$ref: "#/paths/~1orders~1%7Bid%7D/put/requestBody"}`, `{content: {application/json: {schema: {type: object, properties: {shelf: {$ref: "#/components/schemas/Shelf"}}}}}}`,
	`{$ref: "#/paths/~1orders~1%7Bid%7D/get/responses/200/headers/X-Count"}`, `{schema: {type: integer}}`,
	`{$ref: "#/paths/~1orders~1%7Bid%7D/get/responses/200/links/Next"}`, `{operationId: getCart}`,
	`{$ref: "#/paths/~1orders~1%7Bid%7D/get/responses/200/content/application~1json/examples/Empty"}`, `{value: {}}`,
	`{$ref: "#/components/schemas/Order/properties/seller", x-go-type: string}`, `{type: object, properties: {address: {$ref: "#/components/schemas/Address"}}, x-go-type: string}`,
	`{$ref: "#/components/schemas/Order/properties/seller"}`, `{type: object, properties: {address: {$ref: "#/components/schemas/Address"}}}`,
	`{$ref: "#/components/schemas/Refund/properties/address"}`, `{$ref: "#/components/schemas/Address"}`,
	`{$ref: "#/components/schemas/Order/properties/address"}`, `{$ref: "#/components/schemas/Address"}`,
	`{$ref: "#/components/schemas/Order/properties/address/properties/city"}`, `{type: string}`,
	`{$ref: "#/components/schemas/Refund/properties/city"}`, `{type: string}`,
	`{$ref: "#/components/schemas/Refund/properties/city", x-go-name: Hometown}`, `{type: string, x-go-name: Hometown}`,
	`{$ref: "#/components/schemas/Order/properties/state", x-go-name: Phase}`, `{type: string, enum: [open, paid], x-enum-varnames: [Unpaid, Paid], x-go-name: Phase}`,
	`{$ref: "#/components/schemas/Legacy~1Order/properties/renamed", x-go-name: Moved}`, `{$ref: "#/components/schemas/Address", x-go-name: Moved, x-oapi-codegen-extra-tags: {db: address}}`,
	`{$ref: "#/paths/~1orders~1%7Bid%7D/get/parameters/0/schema"}`, `{type: string, format: uuid}`,
	`{$ref: "#/paths/~1orders~1%7Bid%7D/get/responses/200/content/application~1json/schema"}`, `{$ref: "#/components/schemas/Order"}`,
	`{$ref: "#/components/headers/Count/schema"}`, `{type: integer, format: int32}`,
	`{$ref: "#/components/schemas/Order/properties/parent/properties/parent/properties/state"}`, `{type: string, enum: [open, paid], x-enum-varnames: [Unpaid, Paid]}`,
	`{$ref: "#/components/schemas/Archive/properties/entry"}`, `{type: object, properties: {shelf: {$ref: "#/components/schemas/Shelf"}}}`,
	`{$ref: "#/components/schemas/Guest/allOf/0"}`, `{type: object, required: [kind], properties: {kind: {type: string}, badge: {type: string}}}`,
	`{$ref: "#/paths/~1orders~1%7Bid%7D/get/responses/default"}`, `{$ref: "#/components/responses/Failure"}`,
	`{$ref: "#/paths/~1purchases/get/responses/200/content/application~1json/schema"}`, `{type: object, properties: {price: {type: integer}}}`,
	`{$ref: "#/components/schemas/Legacy~1Order/properties/renamed"}`, `{$ref: "#/components/schemas/Address", x-go-name: Destination, x-oapi-codegen-extra-tags: {db: address}}`,
	`{$ref: "#/components/schemas/Legacy~1Order/definitions/size"}`, `{allOf: [{type: object, properties: {width: {type: integer}}}]}`,
	`{$ref: "#/components/schemas/Legacy~1Order/definitions/place"}`, `{$ref: "#/components/schemas/Address"}`,
	`{$ref: "#/components/schemas/Legacy~1Order/properties/person"}`, `{$ref: "#/components/schemas/Person"}`,
)

func TestNestedRefsGenerateTheSameCodeAsTheirTargets(t *testing.T) {
	writtenOut := writtenOutRefs.Replace(nestedRefsSpec)
	require.NotContains(t, writtenOut, "/properties/")
	require.NotContains(t, writtenOut, "/definitions/")
	require.NotContains(t, writtenOut, "/get/")
	require.NotContains(t, writtenOut, "/put/")

	for name, options := range map[string]OutputOptions{
		"all operations":            {SkipPrune: true},
		"without the targets":       {ExcludeOperationIDs: []string{"getOrder", "putOrder"}},
		"without unused components": {},
	} {
		t.Run(name, func(t *testing.T) {
			opts := Configuration{
				PackageName:   "api",
				Generate:      GenerateOptions{Models: true, Client: true, ChiServer: true, Strict: true, EmbeddedSpec: true},
				OutputOptions: options,
			}
			assert.Equal(t, generateFromFile(t, writtenOut, opts), generateFromFile(t, nestedRefsSpec, opts))
		})
	}
}

func generateFromFile(t *testing.T, spec string, opts Configuration) string {
	path := filepath.Join(t.TempDir(), "spec.yaml")
	require.NoError(t, os.WriteFile(path, []byte(spec), 0o600))
	swagger, err := util.LoadSwagger(path)
	require.NoError(t, err)
	code, err := Generate(swagger, opts)
	require.NoError(t, err)
	return code
}

const nestedRefNotesSpec = `openapi: 3.1.0
info: {title: t, version: "1"}
paths: {}
webhooks:
  refunded:
    post:
      operationId: refunded
      requestBody:
        content:
          application/json:
            schema: {$ref: "#/components/schemas/Order/properties/code"}
      responses:
        "204": {description: Received}
components:
  schemas:
    Address: {type: object, properties: {city: {type: string}}}
    Order:
      type: object
      properties:
        code: {type: string}
        address: {$ref: "#/components/schemas/Address"}
        renamed: {$ref: "#/components/schemas/Address", x-go-name: NewAddress}
    Refund:
      type: object
      properties:
        renamed: {$ref: "#/components/schemas/Order/properties/renamed"}
        moved: {$ref: "#/components/schemas/Order/properties/address", description: Where it goes, x-go-name: Destination}
        described: {$ref: "#/components/schemas/Order/properties/code", description: Described}
        abroad: {$ref: "#/components/schemas/Address", properties: {country: {type: string}, code: {$ref: "#/components/schemas/Order/properties/code"}}}
        country: {$ref: "#/components/schemas/Refund/properties/abroad/properties/country"}
        annotated:
          $ref: "#/components/schemas/Order/properties/code"
          title: Title
          description: Description
          default: a
          example: b
          examples: [c]
          externalDocs: {url: "https://example.com"}
          deprecated: true
          readOnly: true
          writeOnly: true
          nullable: true
          allowEmptyValue: true
          xml: {name: d}
          $comment: Comment
    Keywords:
      not: {type: integer, format: int32}
      items: {type: integer, format: int32}
      additionalProperties: {type: integer, format: int32}
      contains: {type: integer, format: int32}
      propertyNames: {type: integer, format: int32}
      if: {type: integer, format: int32}
      then: {type: integer, format: int32}
      else: {type: integer, format: int32}
      contentSchema: {type: integer, format: int32}
      allOf: [{type: integer, format: int32}]
      oneOf: [{type: integer, format: int32}]
      anyOf: [{type: integer, format: int32}]
      prefixItems: [{type: integer, format: int32}]
      $defs: {a: {type: integer, format: int32}}
      patternProperties: {a: {type: integer, format: int32}}
      dependentSchemas: {a: {type: integer, format: int32}}
    FromKeywords:
      type: object
      properties:
        not: {$ref: "#/components/schemas/Keywords/not"}
        items: {$ref: "#/components/schemas/Keywords/items"}
        additionalProperties: {$ref: "#/components/schemas/Keywords/additionalProperties"}
        contains: {$ref: "#/components/schemas/Keywords/contains"}
        propertyNames: {$ref: "#/components/schemas/Keywords/propertyNames"}
        if: {$ref: "#/components/schemas/Keywords/if"}
        then: {$ref: "#/components/schemas/Keywords/then"}
        else: {$ref: "#/components/schemas/Keywords/else"}
        contentSchema: {$ref: "#/components/schemas/Keywords/contentSchema"}
        allOf: {$ref: "#/components/schemas/Keywords/allOf/0"}
        oneOf: {$ref: "#/components/schemas/Keywords/oneOf/0"}
        anyOf: {$ref: "#/components/schemas/Keywords/anyOf/0"}
        prefixItems: {$ref: "#/components/schemas/Keywords/prefixItems/0"}
        defs: {$ref: "#/components/schemas/Keywords/$defs/a"}
        patternProperties: {$ref: "#/components/schemas/Keywords/patternProperties/a"}
        dependentSchemas: {$ref: "#/components/schemas/Keywords/dependentSchemas/a"}
`

func TestNotesNextToANestedRef(t *testing.T) {
	writtenOut := regexp.MustCompile(`\{\$ref: "#/components/schemas/Keywords/[^"]+"\}`).ReplaceAllString(nestedRefNotesSpec, "{type: integer, format: int32}")
	writtenOut = strings.NewReplacer(
		`$ref: "#/components/schemas/Order/properties/address"`, `$ref: "#/components/schemas/Address"`,
		`$ref: "#/components/schemas/Order/properties/renamed"`, `$ref: "#/components/schemas/Address", x-go-name: NewAddress`,
		`$ref: "#/components/schemas/Order/properties/code"`, `type: string`,
		`$ref: "#/components/schemas/Refund/properties/abroad/properties/country"`, `type: string`,
	).Replace(writtenOut)
	require.NotContains(t, writtenOut, "/properties/")

	opts := Configuration{
		PackageName:   "api",
		Generate:      GenerateOptions{Models: true, EmbeddedSpec: true},
		OutputOptions: OutputOptions{SkipPrune: true},
	}
	code := generateFromFile(t, nestedRefNotesSpec, opts)
	assert.Equal(t, generateFromFile(t, writtenOut, opts), code)
	assert.NotRegexp(t, `(?m)^\t\w+ +any `, code)
}

func TestNestedRefToASchemaThatContainsItself(t *testing.T) {
	for name, ref := range map[string]string{
		"contains the $ref": "#/components/schemas/Node/properties/children",
		"is the $ref":       "#/components/schemas/Node/properties/children/items",
		"is unknown":        "#/components/schemas/Node/definitions/node",
	} {
		t.Run(name, func(t *testing.T) {
			spec, err := openapi3.NewLoader().LoadFromData([]byte(`openapi: 3.0.3
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    Node:
      type: object
      properties:
        children: {type: array, items: {$ref: "` + ref + `"}}
      definitions:
        node: {type: object, properties: {next: {$ref: "#/components/schemas/Node/definitions/node"}}}
`))
			require.NoError(t, err)
			_, err = Generate(spec, Configuration{
				PackageName:   "api",
				Generate:      GenerateOptions{Models: true},
				OutputOptions: OutputOptions{SkipPrune: true},
			})
			require.ErrorContains(t, err, ref+" points inside a component or a path, and its target can't be written inline")
		})
	}
}

func TestNestedRefInAnOperationToInclude(t *testing.T) {
	spec, err := openapi3.NewLoader().LoadFromData([]byte(`openapi: 3.2.0
info: {title: t, version: "1"}
paths:
  /status:
    get:
      operationId: getStatus
      responses:
        "200": {description: OK, content: {application/json: {schema: {$ref: "#/components/schemas/Order/properties/status"}}}}
        "404": {$ref: "#/paths/~1status/additionalOperations/COPY/responses/404"}
    additionalOperations:
      COPY:
        operationId: copyStatus
        responses:
          "404": {description: Not found, content: {application/json: {schema: {type: string}}}}
components:
  schemas:
    Order: {type: object, properties: {status: {type: string}}}
    Unused: {type: object, properties: {children: {type: array, items: {$ref: "#/components/schemas/Unused/properties/children"}}}}
    Loop: {allOf: [{type: object}, {$ref: "#/components/schemas/Loop/allOf/1"}]}
`))
	require.NoError(t, err)
	code, err := Generate(spec, Configuration{
		PackageName:   "api",
		Generate:      GenerateOptions{Client: true},
		OutputOptions: OutputOptions{IncludeOperationIDs: []string{"getStatus"}},
	})
	require.NoError(t, err)
	assert.Contains(t, code, "func NewGetStatusRequest(")
}

func TestNestedRefToACallback(t *testing.T) {
	spec, err := openapi3.NewLoader().LoadFromData([]byte(`openapi: 3.0.3
info: {title: t, version: "1"}
paths:
  /orders:
    post:
      operationId: addOrder
      requestBody: {content: {application/json: {schema: {$ref: "#/components/schemas/Order/properties/status"}}}}
      responses: {"204": {description: Added}}
      callbacks: {changed: {$ref: "#/paths/~1refunds/post/callbacks/changed"}}
  /refunds:
    post:
      operationId: addRefund
      responses: {"204": {description: Added}}
      callbacks: {changed: {"{$url}": {post: {operationId: changed, responses: {"204": {description: Received}}}}}}
components:
  schemas:
    Order: {type: object, properties: {status: {type: string}}}
`))
	require.NoError(t, err)
	code, err := Generate(spec, Configuration{PackageName: "api", Generate: GenerateOptions{Models: true, EmbeddedSpec: true}})
	require.ErrorContains(t, err, "#/paths/~1refunds/post/callbacks/changed points inside a component or a path")
	assert.Empty(t, code)
}

func TestNestedRefsThatCantBeReplaced(t *testing.T) {
	levels := func(n int) string {
		var schemas strings.Builder
		for i := range n {
			next := fmt.Sprintf("{$ref: '#/components/schemas/S%d/properties/p'}", i+1)
			fmt.Fprintf(&schemas, "S%d: {properties: {p: {properties: {a: %s, b: %s}}}}, ", i, next, next)
		}
		return schemas.String()
	}
	var examples strings.Builder
	for i := range 101 {
		fmt.Fprintf(&examples, "E%d: {$ref: '#/components/responses/Order/content/application~1json/examples/Long'}, ", i)
	}
	for name, components := range map[string]string{
		"discriminator in another allOf member": `
			schemas: {
				Cat: {type: object, properties: {kind: {type: string}}},
				Holder: {type: object, properties: {cat: {$ref: "#/components/schemas/Cat"}}},
				Pet: {allOf: [
					{type: object, discriminator: {propertyName: kind, mapping: {feline: "#/components/schemas/Holder/properties/cat"}}},
					{anyOf: [{$ref: "#/components/schemas/Holder/properties/cat"}]}]}}`,
		"discriminator without a mapping": `
			schemas: {
				Cat: {type: object, properties: {kind: {type: string}}},
				Holder: {type: object, properties: {cat: {$ref: "#/components/schemas/Cat"}}},
				Pet: {discriminator: {propertyName: kind}, oneOf: [{$ref: "#/components/schemas/Holder/properties/cat"}]}}`,
		"component in an extension": `
			x-schemas: {Status: {type: string, enum: [open, paid]}},
			schemas: {
				Order: {type: object, properties: {status: {$ref: "#/components/x-schemas/Status"}}},
				Invoice: {type: object, properties: {status: {$ref: "#/components/schemas/Order/properties/status"}}}}`,
		"circle on the way": `
			responses: {A: {$ref: "#/components/responses/B", summary: {code: {type: string}}}, B: {$ref: "#/components/responses/A"}},
			schemas: {Order: {type: object, properties: {code: {$ref: "#/components/responses/A/summary/code"}}}}`,
		"part that needs no Go type": `
			schemas: {
				Order: {type: object, properties: {code: {type: string}}},
				Invoice: {type: object, properties: {code: {$ref: "#/components/schemas/Order/properties/code"}}},
				Limited: {allOf: [{$ref: "#/components/schemas/Order/properties/code", maxLength: 5}, {type: string}]}}`,
		"schema that leads to itself": `
			schemas: {
				Order: {type: object, properties: {code: {type: string}}},
				Invoice: {type: object, properties: {code: {$ref: "#/components/schemas/Order/properties/code"}}},
				Loop: {allOf: [{type: object}, {$ref: "#/components/schemas/Loop/allOf/1"}]}}`,
		"twice as many schemas at each level": `
			schemas: {` + levels(70) + `S70: {properties: {p: {type: string}}}}`,
		"note next to a header example": `
			responses: {Order: {description: OK, content: {application/json: {examples: {Empty: {value: {}}}}}}},
			headers: {Count: {schema: {type: integer}, examples: {Empty: {$ref: "#/components/responses/Order/content/application~1json/examples/Empty", x-note: a}}}},
			schemas: {
				Order: {type: object, properties: {code: {type: string}}},
				Invoice: {type: object, properties: {code: {$ref: "#/components/schemas/Order/properties/code"}}}}`,
		"long text at the last level": `
			schemas: {` + levels(13) + `S13: {properties: {p: {type: string, description: ` + strings.Repeat("a", 1000) + `}}}}`,
		"long example in many places": `
			responses: {Order: {description: OK, content: {application/json: {examples: {Long: {value: ` + strings.Repeat("a", 100_000) + `}}}}}},
			examples: {` + examples.String() + `},
			schemas: {
				Order: {type: object, properties: {code: {type: string}}},
				Invoice: {type: object, properties: {code: {$ref: "#/components/schemas/Order/properties/code"}}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := generateFromParts(t, "", components)
			require.ErrorIs(t, err, errNestedRef)
		})
	}
}

func TestNestedRefsThatNeedNoTypeStay(t *testing.T) {
	const schemas = `
		Base: {type: object, properties: {tag: {x-go-type: string}}},
		Mixed: {type: [string, object], properties: {tag: {$ref: "#/components/schemas/Base/properties/tag"}}},
		Thing: {allOf: [{$ref: "#/components/schemas/Base/properties/tag"}], properties: {id: {type: string}}}`

	code, spec, err := generateFromParts(t, "", "schemas: {"+schemas+"}")
	require.NoError(t, err)
	assert.Contains(t, code, "type Thing struct {")
	for _, ref := range []*openapi3.SchemaRef{spec.Components.Schemas["Mixed"].Value.Properties["tag"], spec.Components.Schemas["Thing"].Value.AllOf[0]} {
		assert.Equal(t, "#/components/schemas/Base/properties/tag", ref.Ref)
	}
}

func TestOnlyOneNestedRef(t *testing.T) {
	const (
		components = `schemas: {Order: {type: object, properties: {code: {type: string}}}}`
		schema     = `{$ref: "#/components/schemas/Order/properties/code"}`
		target     = `/b: {get: {operationId: b, parameters: [{name: q, in: query, schema: {type: string}}], responses: {"200": {description: OK}}}}`
	)
	for name, paths := range map[string]string{
		"parameter":           `/a: {get: {operationId: a, parameters: [{$ref: "#/paths/~1b/get/parameters/0"}], responses: {}}}, ` + target,
		"parameter of a path": `/a: {parameters: [{$ref: "#/paths/~1b/get/parameters/0"}], get: {operationId: a, responses: {}}}, ` + target,
		"parameter schema":    `/a: {get: {operationId: a, parameters: [{name: q, in: query, schema: ` + schema + `}], responses: {}}}`,
		"parameter content":   `/a: {get: {operationId: a, parameters: [{name: q, in: query, content: {application/json: {schema: ` + schema + `}}}], responses: {}}}`,
		"request body":        `/a: {post: {operationId: a, requestBody: {content: {application/json: {schema: ` + schema + `}}}, responses: {}}}`,
		"response":            `/a: {get: {operationId: a, responses: {"200": {$ref: "#/paths/~1b/get/responses/200"}}}}, ` + target,
		"response schema":     `/a: {get: {operationId: a, responses: {"200": {description: OK, content: {application/json: {schema: ` + schema + `}}}}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := generateFromParts(t, paths, components)
			require.NoError(t, err)
		})
	}
}

func generateFromParts(t *testing.T, paths, components string) (string, *openapi3.T, error) {
	path := filepath.Join(t.TempDir(), "spec.yaml")
	require.NoError(t, os.WriteFile(path, []byte("{openapi: 3.1.0, info: {title: t, version: '1'}, paths: {"+paths+"}, components: {"+strings.ReplaceAll(components, "\t", " ")+"}}"), 0o600))
	spec, err := util.LoadSwagger(path)
	require.NoError(t, err)
	code, err := Generate(spec, Configuration{
		PackageName:   "api",
		Generate:      GenerateOptions{Models: true, Client: true, ChiServer: true, Strict: true},
		OutputOptions: OutputOptions{SkipPrune: true},
	})
	return code, spec, err
}

func TestCircleOfNestedRefsGivesTheSameErrorEachTime(t *testing.T) {
	const size = 40
	var schemas strings.Builder
	for i := range size {
		next := fmt.Sprintf("{$ref: '#/components/schemas/S%d/properties/p'}", (i+1)%size)
		fmt.Fprintf(&schemas, "S%d: {properties: {p: {properties: {a: %s, b: %s}}}}, ", i, next, next)
	}
	var first string
	for range 10 {
		spec, err := openapi3.NewLoader().LoadFromData([]byte("{openapi: 3.0.3, info: {title: t, version: '1'}, paths: {}, components: {schemas: {" + schemas.String() + "}}}"))
		require.NoError(t, err)
		_, err = Generate(spec, Configuration{PackageName: "api", Generate: GenerateOptions{Models: true}, OutputOptions: OutputOptions{SkipPrune: true}})
		require.ErrorContains(t, err, "can't be written inline")
		if first == "" {
			first = err.Error()
		}
		assert.Equal(t, first, err.Error())
	}
}

func TestNestedRefsGiveTheSameResultEachTime(t *testing.T) {
	for name, schemas := range map[string]string{
		"components that refer to each other": `{
			A: {$ref: "#/components/schemas/B", x-names: {name: {type: string}}},
			B: {$ref: "#/components/schemas/A"},
			C: {properties: {name: {$ref: "#/components/schemas/A/x-names/name"}}}}`,
		"part of its own target": `{
			A: {allOf: [{$ref: "#/components/schemas/A/allOf/1/not/oneOf/1"}, {not: {oneOf: [{}, {$ref: "#/components/schemas/A/allOf/1/not"}]}}]}}`,
		"two refs to what they are in": `{
			A: {allOf: [{$ref: "#/components/schemas/A/allOf/1/properties/a"}, {properties: {a: {allOf: [{$ref: "#/components/schemas/A/allOf/1"}, {$ref: "#/components/schemas/A/allOf/1"}]}}}]}}`,
		"value that is not the target": `{
			A: {properties: {a: {properties: {a: {}}}}},
			B: {oneOf: [{properties: {a: {$ref: "#/components/schemas/B/oneOf/0/properties/b/properties/a"}, b: {$ref: "#/components/schemas/A/properties/a", properties: {a: {$ref: "#/components/schemas/B"}}}}}, {}]}}`,
		"value that is not the target of the target": `{
			A: {properties: {a: {properties: {a: {$ref: "#/components/schemas/A/properties/b"}}}, b: {}}},
			B: {oneOf: [{properties: {a: {$ref: "#/components/schemas/B/oneOf/0/properties/b/properties/a"}, b: {$ref: "#/components/schemas/A/properties/a", properties: {a: {$ref: "#/components/schemas/B"}}}}}, {}]}}`,
		"target with a limit that leads back": `{
			A: {not: {properties: {a: {}, b: {$ref: "#/components/schemas/A/not/properties/a", additionalProperties: {$ref: "#/components/schemas/A/not"}}}}},
			B: {properties: {a: {$ref: "#/components/schemas/A/not/properties/b"}}}}`,
		"targets that lead back, but not their values": `{
			A: {properties: {a: {not: {$ref: "#/components/schemas/B/properties/a"}}, b: {properties: {a: {properties: {b: {$ref: "#/components/schemas/B/definitions/a/oneOf/1/properties/a"}}}}}}},
			B: {definitions: {a: {oneOf: [{}, {$ref: "#/components/schemas/A", properties: {a: {}}}]}}, properties: {a: {$ref: "#/components/schemas/A/properties/b/properties/a/properties/b"}}}}`,
		"values that lead back in another way": `{
			A: {properties: {a: {$ref: "#/components/schemas/B/allOf/0/oneOf/0"}, b: {}}},
			B: {allOf: [{oneOf: [{$ref: "#/components/schemas/D/properties/a"}, {}]}, {}]},
			C: {properties: {a: {$ref: "#/components/schemas/A", properties: {a: {}, b: {properties: {b: {$ref: "#/components/schemas/C/properties/a/properties/a"}}}}}}},
			D: {properties: {a: {not: {$ref: "#/components/schemas/C/properties/a/properties/b"}}}}}`,
		"target that leads back, but not its value": `{
			A: {properties: {a: {properties: {a: {$ref: "#/components/schemas/B/properties/a"}}}}},
			B: {properties: {a: {$ref: "#/components/schemas/C/properties/a/properties/a"}}},
			C: {properties: {a: {$ref: "#/components/schemas/A", properties: {a: {}}}}}}`,
		"path through a ref to what the ref is in": `{
			A: {$ref: "#/components/schemas/B/properties/a", properties: {a: {}}},
			B: {properties: {a: {properties: {a: {$ref: "#/components/schemas/A/properties/a"}}}}}}`,
		"ref without a value": `{
			A: {properties: {a: {$ref: "#/components/schemas/C/definitions/a"}}},
			B: {not: {$ref: "#/components/schemas/C/definitions/a"}},
			C: {definitions: {a: {properties: {a: {$ref: "#/components/schemas/B/not"}}}}}}`,
		"path that the target does not have": `{
			A: {$ref: "#/components/schemas/B", allOf: [{}, {}]},
			B: {allOf: [{}]},
			C: {properties: {a: {$ref: "#/components/schemas/A/allOf/1"}}}}`,
		"path that leads back to the ref": `{
			A: {definitions: {d: {properties: {a: {$ref: "#/components/schemas/A/properties/b/properties/a"}}}},
				properties: {b: {$ref: "#/components/schemas/A/definitions/d", properties: {a: {}}}}}}`,
	} {
		for _, version := range []string{"3.0.3", "3.1.0"} {
			t.Run(name+" in "+version, func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "spec.yaml")
				require.NoError(t, os.WriteFile(path, []byte("{openapi: "+version+", info: {title: t, version: '1'}, paths: {}, components: {schemas: "+strings.ReplaceAll(schemas, "\t", " ")+"}}"), 0o600))
				var first string
				for range 20 {
					spec, err := util.LoadSwagger(path)
					require.NoError(t, err)
					resolveNestedRefs(spec)
					visited := 0
					require.NoError(t, walkSwagger(spec, func(ref RefWrapper) (bool, error) {
						visited++
						return ref.Ref == "" && visited < 1000, nil
					}))
					require.Less(t, visited, 1000, "a schema contains itself")
					resolved, err := spec.MarshalJSON()
					require.NoError(t, err)
					if first == "" {
						first = string(resolved)
					}
					require.Equal(t, first, string(resolved))
				}
			})
		}
	}
}

func TestNestedRefsToLeaveAsTheyAre(t *testing.T) {
	loader := openapi3.NewLoader()
	loader.IsExternalRefsAllowed = true
	loader.ReadFromURIFunc = func(*openapi3.Loader, *url.URL) ([]byte, error) {
		return []byte(`openapi: 3.1.0
info: {title: other, version: "1"}
paths:
  /changed:
    post:
      operationId: orderChanged
      requestBody:
        content:
          application/json:
            schema: {$ref: "#/components/schemas/Order/properties/customer"}
      responses:
        "204": {description: Received}
components:
  responses:
    Changed: {description: Changed, content: {application/json: {schema: {$ref: "#/components/schemas/Order/properties/customer"}}}}
  schemas:
    Customer: {type: object}
    Order:
      type: object
      properties:
        id: {type: integer}
        customer: {$ref: "#/components/schemas/Customer"}
        payer: {$ref: "#/components/schemas/Order/properties/customer"}
`), nil
	}
	spec, err := loader.LoadFromData([]byte(`openapi: 3.1.0
info: {title: t, version: "1"}
paths:
  /changed: {$ref: "other.yaml#/paths/~1changed"}
  /moved: {$ref: "#/paths/~1changed"}
  /orders:
    post:
      operationId: addOrder
      parameters:
        - {name: code, in: query, schema: {type: string}}
      responses:
        "204": {description: Added}
      callbacks:
        added:
          "{$request.body#/url}":
            post:
              operationId: orderAdded
              responses:
                "204": {description: Received}
              callbacks:
                again: {$ref: "#/paths/~1orders/post/callbacks/added"}
    put:
      operationId: putOrder
      parameters:
        - {$ref: "#/paths/~1orders/post/parameters/0", x-order: 1}
      responses:
        "404": {$ref: "#/paths/~1orders/post/responses/204", description: Not found}
        "500": {$ref: "#/components/responses/Changed"}
components:
  responses:
    Changed: {$ref: "other.yaml#/components/responses/Changed"}
  schemas:
    Customer: {type: object}
    Order:
      type: object
      properties:
        id: {type: object, properties: {code: {type: string}}}
        customer: {$ref: "#/components/schemas/Customer"}
        described: {$ref: "#/components/schemas/Customer", description: Who pays}
    Payee:
      oneOf: [{$ref: "#/components/schemas/Order/properties/customer"}, {$ref: "#/components/schemas/Customer"}]
      discriminator: {propertyName: kind, mapping: {payer: "#/components/schemas/Order/properties/customer"}}
    External: {$ref: "other.yaml#/components/schemas/Order"}
    Refund:
      type: object
      properties:
        order: {$ref: "other.yaml#/components/schemas/Order"}
        orderID: {$ref: "#/components/schemas/Refund/properties/order/properties/id"}
        sameOrder: {$ref: "#/components/schemas/Refund/properties/order"}
        local: {$ref: "#/components/schemas/External"}
        localID: {$ref: "#/components/schemas/Refund/properties/local/properties/id"}
        limited: {$ref: "#/components/schemas/Order/properties/id", minProperties: 1}
        described: {$ref: "#/components/schemas/Order/properties/described"}
        parent:
          type: object
          properties:
            payer: {$ref: "#/components/schemas/Order/properties/customer", properties: {refund: {$ref: "#/components/schemas/Refund/properties/parent"}}}
`))
	require.NoError(t, err)
	before, err := spec.MarshalJSON()
	require.NoError(t, err)
	resolveNestedRefs(spec)
	after, err := spec.MarshalJSON()
	require.NoError(t, err)
	assert.JSONEq(t, string(before), string(after))
	for _, path := range []string{"/changed", "/moved"} {
		body := spec.Paths.Value(path).Post.RequestBody.Value.Content["application/json"]
		assert.Equal(t, "#/components/schemas/Order/properties/customer", body.Schema.Ref)
	}
	external := spec.Components.Responses["Changed"].Value.Content["application/json"]
	assert.Equal(t, "#/components/schemas/Order/properties/customer", external.Schema.Ref)
	order := spec.Components.Schemas["Refund"].Value.Properties["order"]
	assert.Equal(t, "#/components/schemas/Order/properties/customer", order.Value.Properties["payer"].Ref)
}
