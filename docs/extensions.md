# OpenAPI Extensions

As well as the core OpenAPI support, `oapi-codegen` also supports the following OpenAPI extensions, as denoted by the [OpenAPI Specification Extensions](https://spec.openapis.org/oas/v3.0.3#specification-extensions).

## `x-go-type` / `x-go-type-import`

Override the generated type definition (and optionally, add an import from another package).

Using the `x-go-type` (and optionally, `x-go-type-import` when you need to import another package) allows overriding the type that `oapi-codegen` determined the generated type should be.

We can see this at play with the following schemas:

```yaml
components:
  schemas:
    Client:
      type: object
      required:
        - name
      properties:
        name:
          type: string
        id:
          type: number
    ClientWithExtension:
      type: object
      required:
        - name
      properties:
        name:
          type: string
          # this is a bit of a contrived example, as you could instead use
          # `format: uuid` but it explains how you'd do this when there may be
          # a clash, for instance if you already had a `uuid` package that was
          # being imported, or ...
          x-go-type: googleuuid.UUID
          x-go-type-import:
            path: github.com/google/uuid
            name: googleuuid
        id:
          type: number
          # ... this is also a bit of a contrived example, as you could use
          # `type: integer` but in the case that you know better than what
          # oapi-codegen is generating, like so:
          x-go-type: int64
```

From here, we now get two different models:

```go
// Client defines model for Client.
type Client struct {
	Id   *float32 `json:"id,omitempty"`
	Name string   `json:"name"`
}

// ClientWithExtension defines model for ClientWithExtension.
type ClientWithExtension struct {
	Id   *int64          `json:"id,omitempty"`
	Name googleuuid.UUID `json:"name"`
}
```

You can see this in more detail in [the example code](../examples/extensions/xgotype/).

## `x-go-type-skip-optional-pointer`

Do not add a pointer type for optional fields in structs.

> [!TIP]
> If you prefer this behaviour, and prefer to not have to annotate your whole OpenAPI spec for this behaviour, you can use `output-options.prefer-skip-optional-pointer=true` to default this behaviour for all fields.
>
> It is then possible to override this on a per-type/per-field basis where necessary.

By default, `oapi-codegen` will generate a pointer for optional fields.

Using the `x-go-type-skip-optional-pointer` extension allows omitting that pointer.

We can see this at play with the following schemas:

```yaml
components:
  schemas:
    Client:
      type: object
      required:
        - name
      properties:
        name:
          type: string
        id:
          type: number
    ClientWithExtension:
      type: object
      required:
        - name
      properties:
        name:
          type: string
        id:
          type: number
          x-go-type-skip-optional-pointer: true
```

From here, we now get two different models:

```go
// Client defines model for Client.
type Client struct {
	Id   *float32 `json:"id,omitempty"`
	Name string   `json:"name"`
}

// ClientWithExtension defines model for ClientWithExtension.
type ClientWithExtension struct {
	Id   float32 `json:"id,omitempty"`
	Name string  `json:"name"`
}
```

You can see this in more detail in [the example code](../examples/extensions/xgotypeskipoptionalpointer/).

## `x-go-name`

Override the generated name of a field or a type.

By default, `oapi-codegen` will attempt to generate the name of fields and types in as best a way it can.

However, sometimes, the name doesn't quite fit what your codebase standards are, or the intent of the field, so you can override it with `x-go-name`.

We can see this at play with the following schemas:

```yaml
openapi: "3.0.0"
info:
  version: 1.0.0
  title: x-go-name
components:
  schemas:
    Client:
      type: object
      required:
        - name
      properties:
        name:
          type: string
        id:
          type: number
    ClientWithExtension:
      type: object
      # can be used on a type
      x-go-name: ClientRenamedByExtension
      required:
        - name
      properties:
        name:
          type: string
        id:
          type: number
          # or on a field
          x-go-name: AccountIdentifier
```

From here, we now get two different models:

```go
// Client defines model for Client.
type Client struct {
	Id   *float32 `json:"id,omitempty"`
	Name string   `json:"name"`
}

// ClientRenamedByExtension defines model for ClientWithExtension.
type ClientRenamedByExtension struct {
	AccountIdentifier *float32 `json:"id,omitempty"`
	Name              string   `json:"name"`
}
```

You can see this in more detail in [the example code](../examples/extensions/xgoname/).

### Properties which get the same field name

Two properties of one object can get the same field name. Go identifiers can't contain most of the characters a JSON property name can, so `host-fqdn` and `host_fqdn` are both `HostFqdn`:

```yaml
    Info:
      type: object
      properties:
        host-fqdn:
          type: string
        host_fqdn:
          type: string
```

A struct can't declare a field twice, so `oapi-codegen` reports an error which names the properties. There are two ways to resolve it.

Name one of the fields yourself:

```yaml
        host-fqdn:
          type: string
          x-go-name: HostFqdnDashed
```

Or set `resolve-type-name-collisions` under `output-options` (see [configuration.md](configuration.md)), and each of the properties is renamed with a short hash of its JSON name:

```go
type Info struct {
	HostFqdn_cea8c90 *string `json:"host-fqdn,omitempty"`
	HostFqdn_bcac5e8 *string `json:"host_fqdn,omitempty"`
}
```

Every property in the collision is renamed, and none of them keeps `HostFqdn`. That way a field's name depends only on its own property, and doesn't change, or come to mean a different property, as others are added to the spec. A field named with `x-go-name` is never renamed, so you can still pick the names you care about and leave the rest to the option.

The same applies to a property named `additionalProperties` in an object which allows additional properties, as the field which holds those is called `AdditionalProperties`.

### On a response

On an entry in `components/responses`, `x-go-name` names the model type that is generated for the response's content. The types a strict server declares for that response keep the name of the component:

```yaml
components:
  responses:
    Conflict:
      description: Conflict
      x-go-name: ConflictDetails
      content:
        application/json:
          schema:
            type: object
            properties:
              resource:
                type: string
```

Here the model type is `ConflictDetails`, which is what a client decodes the response into, and the strict server's response type is `ConflictJSONResponse`.

## `x-go-type-name`

Override the generated name of a type.

> [!NOTE]
> Notice that this is subtly different to the `x-go-name`, which also applies to _fields_ within `struct`s.

By default, `oapi-codegen` will attempt to generate the name of types in as best a way it can.

However, sometimes, the name doesn't quite fit what your codebase standards are, or the intent of the field, so you can override it with `x-go-name`.

We can see this at play with the following schemas:

```yaml
openapi: "3.0.0"
info:
  version: 1.0.0
  title: x-go-type-name
components:
  schemas:
    Client:
      type: object
      required:
        - name
      properties:
        name:
          type: string
        id:
          type: number
    ClientWithExtension:
      type: object
      x-go-type-name: ClientRenamedByExtension
      required:
        - name
      properties:
        name:
          type: string
        id:
          type: number
          # NOTE attempting a `x-go-type-name` here is a no-op, as we're not producing a _type_ only a _field_
          x-go-type-name: ThisWillNotBeUsed
```

From here, we now get two different models and a type alias:

```go
// Client defines model for Client.
type Client struct {
	Id   *float32 `json:"id,omitempty"`
	Name string   `json:"name"`
}

// ClientWithExtension defines model for ClientWithExtension.
type ClientWithExtension = ClientRenamedByExtension

// ClientRenamedByExtension defines model for ClientWithExtension.
type ClientRenamedByExtension struct {
	Id   *float32 `json:"id,omitempty"`
	Name string   `json:"name"`
}
```

You can see this in more detail in [the example code](../examples/extensions/xgotypename/).

### One name in several places

A schema with `x-go-type-name` can be reached from several places: it may be nested in a shared response, request body or parameter that several operations use, or be written out in more than one operation. Wherever the schemas are the same, the name stands for one type, which is declared once.

If two schemas that differ carry the same `x-go-type-name`, generation fails with a `duplicate typename` error, and one of them needs another name.

## `x-omitempty`

Force the presence of the JSON tag `omitempty` on a field.

In a case that you may want to add the JSON struct tag `omitempty` to types that don't have one generated by default - for instance a required field - you can use the `x-omitempty` extension.

We can see this at play with the following schemas:

```yaml
openapi: "3.0.0"
info:
  version: 1.0.0
  title: x-omitempty
components:
  schemas:
    Client:
      type: object
      required:
        - name
      properties:
        name:
          type: string
        id:
          type: number
    ClientWithExtension:
      type: object
      required:
        - name
      properties:
        name:
          type: string
          # for some reason, you may want this behaviour, even though it's a required field
          x-omitempty: true
        id:
          type: number
```

From here, we now get two different models:

```go
// Client defines model for Client.
type Client struct {
	Id   *float32 `json:"id,omitempty"`
	Name string   `json:"name"`
}

// ClientWithExtension defines model for ClientWithExtension.
type ClientWithExtension struct {
	Id   *float32 `json:"id,omitempty"`
	Name string   `json:"name,omitempty"`
}
```

You can see this in more detail in [the example code](../examples/extensions/xomitempty/).

## `x-omitzero`

Force the presence of the JSON tag `omitzero` on a field.

> [!NOTE]
> `omitzero` was added in Go 1.24. If you're not using Go 1.24 in your project, this won't work.

In a case that you may want to add the JSON struct tag `omitzero` to types, you can use the `x-omitzero` extension.

We can see this at play with the following schemas:

```yaml
openapi: "3.0.0"
info:
  version: 1.0.0
  title: x-omitzero
components:
  schemas:
    Client:
      type: object
      required:
        - name
      properties:
        name:
          type: string
        id:
          type: number
    ClientWithExtension:
      type: object
      required:
        - name
      properties:
        name:
          type: string
        id:
          type: number
          x-omitzero: true
```

From here, we now get two different models:

```go
// Client defines model for Client.
type Client struct {
	Id   *float32 `json:"id,omitempty"`
	Name string   `json:"name"`
}

// ClientWithExtension defines model for ClientWithExtension.
type ClientWithExtension struct {
	Id   *float32 `json:"id,omitempty,omitzero"`
	Name string   `json:"name"`
}
```

You can see this in more detail in [the example code](../examples/extensions/xomitzero/).

## `x-go-json-ignore`

When (un)marshaling JSON, ignore field(s).

By default, `oapi-codegen` will generate `json:"..."` struct tags for all fields in a struct, so JSON (un)marshaling works.

However, sometimes, you want to omit fields, which can be done with the `x-go-json-ignore` extension.

We can see this at play with the following schemas:

```yaml
openapi: "3.0.0"
info:
  version: 1.0.0
  title: x-go-json-ignore
components:
  schemas:
    Client:
      type: object
      required:
        - name
      properties:
        name:
          type: string
        complexField:
          type: object
          properties:
            name:
              type: string
            accountName:
              type: string
          # ...
    ClientWithExtension:
      type: object
      required:
        - name
      properties:
        name:
          type: string
        complexField:
          type: object
          properties:
            name:
              type: string
            accountName:
              type: string
          # ...
          x-go-json-ignore: true
```

From here, we now get two different models:

```go
// Client defines model for Client.
type Client struct {
	ComplexField *struct {
		AccountName *string `json:"accountName,omitempty"`
		Name        *string `json:"name,omitempty"`
	} `json:"complexField,omitempty"`
	Name string `json:"name"`
}

// ClientWithExtension defines model for ClientWithExtension.
type ClientWithExtension struct {
	ComplexField *struct {
		AccountName *string `json:"accountName,omitempty"`
		Name        *string `json:"name,omitempty"`
	} `json:"-"`
	Name string `json:"name"`
}
```

Notice that the `ComplexField` is still generated in full, but the type will then be ignored with JSON marshalling.

You can see this in more detail in [the example code](../examples/extensions/xgojsonignore/).

## `x-oapi-codegen-extra-tags`

Generate arbitrary struct tags to fields.

If you're making use of a field's struct tags to i.e. apply validation, decide whether something should be logged, etc, you can use `x-oapi-codegen-extra-tags` to set additional tags for your generated types.

We can see this at play with the following schemas:

```yaml
openapi: "3.0.0"
info:
  version: 1.0.0
  title: x-oapi-codegen-extra-tags
components:
  schemas:
    Client:
      type: object
      required:
        - name
        - id
      properties:
        name:
          type: string
        id:
          type: number
    ClientWithExtension:
      type: object
      required:
        - name
        - id
      properties:
        name:
          type: string
        id:
          type: number
          x-oapi-codegen-extra-tags:
            validate: "required,min=1,max=256"
            safe-to-log: "true"
            gorm: primarykey
```

From here, we now get two different models:

```go
// Client defines model for Client.
type Client struct {
	Id   float32 `json:"id"`
	Name string  `json:"name"`
}

// ClientWithExtension defines model for ClientWithExtension.
type ClientWithExtension struct {
	Id   float32 `gorm:"primarykey" json:"id" safe-to-log:"true" validate:"required,min=1,max=256"`
	Name string  `json:"name"`
}
```

You can see this in more detail in [the example code](../examples/extensions/xoapicodegenextratags/).

## `x-enum-varnames` / `x-enumNames`

Override generated variable names for enum constants.

When consuming an enum value from an external system, the name may not produce a nice variable name. Using the `x-enum-varnames` extension allows overriding the name of the generated variable names.

We can see this at play with the following schemas:

```yaml
openapi: "3.0.0"
info:
  version: 1.0.0
  title: x-enumNames and x-enum-varnames
components:
  schemas:
    ClientType:
      type: string
      enum:
        - ACT
        - EXP
    ClientTypeWithNamesExtension:
      type: string
      enum:
        - ACT
        - EXP
      x-enumNames:
        - Active
        - Expired
    ClientTypeWithVarNamesExtension:
      type: string
      enum:
        - ACT
        - EXP
      x-enum-varnames:
        - Active
        - Expired
```

From here, we now get two different forms of the same enum definition.

```go
// Defines values for ClientType.
const (
	ACT ClientType = "ACT"
	EXP ClientType = "EXP"
)

// Defines values for ClientTypeWithNamesExtension.
const (
	ClientTypeWithNamesExtensionActive  ClientTypeWithNamesExtension = "ACT"
	ClientTypeWithNamesExtensionExpired ClientTypeWithNamesExtension = "EXP"
)

// Defines values for ClientTypeWithVarNamesExtension.
const (
	ClientTypeWithVarNamesExtensionActive  ClientTypeWithVarNamesExtension = "ACT"
	ClientTypeWithVarNamesExtensionExpired ClientTypeWithVarNamesExtension = "EXP"
)

// ClientType defines model for ClientType.
type ClientType string

// ClientTypeWithNamesExtension defines model for ClientTypeWithNamesExtension.
type ClientTypeWithNamesExtension string

// ClientTypeWithVarNamesExtension defines model for ClientTypeWithVarNamesExtension.
type ClientTypeWithVarNamesExtension string
```

You can see this in more detail in [the example code](../examples/extensions/xenumnames/).

## `x-go-enum-ci`

Generate case-insensitive enum validation in the `Valid()` method of a string enum.

By default, `Valid()` checks exact equality against each enum constant. Setting `x-go-enum-ci: true` switches `Valid()` to compare values using `strings.EqualFold`, while keeping the generated constant values unchanged.

```yaml
openapi: "3.0.0"
info:
  version: 1.0.0
  title: x-go-enum-ci
components:
  schemas:
    Status:
      type: string
      x-go-enum-ci: true
      enum:
        - active
        - inactive
```

From here, we get:

```go
// Defines values for Status.
const (
	Active   Status = "active"
	Inactive Status = "inactive"
)

// Valid indicates whether the value is a known member of the Status enum.
func (e Status) Valid() bool {
	switch {
	case strings.EqualFold(string(e), string(Active)):
		return true
	case strings.EqualFold(string(e), string(Inactive)):
		return true
	default:
		return false
	}
}
```

`x-go-enum-ci` accepts a boolean and is only supported on string enums. It has no effect when `output-options.skip-enum-validate` is `true` or on open enums (which do not generate a `Valid()` method).

## `x-deprecated-reason`

Add a GoDoc deprecation warning to a type.

When an OpenAPI type is deprecated, a deprecation warning can be added in the GoDoc using `x-deprecated-reason`.

We can see this at play with the following schemas:

```yaml
openapi: "3.0.0"
info:
  version: 1.0.0
  title: x-deprecated-reason
components:
  schemas:
    Client:
      type: object
      required:
        - name
      properties:
        name:
          type: string
        id:
          type: number
    ClientWithExtension:
      type: object
      required:
        - name
      properties:
        name:
          type: string
          deprecated: true
          x-deprecated-reason: Don't use because reasons
        id:
          type: number
          # NOTE that this doesn't generate, as no `deprecated: true` is set
          x-deprecated-reason: NOTE you shouldn't see this, as you've not deprecated this field
```

From here, we now get two different forms of the same enum definition.

```go
// Client defines model for Client.
type Client struct {
	Id   *float32 `json:"id,omitempty"`
	Name string   `json:"name"`
}

// ClientWithExtension defines model for ClientWithExtension.
type ClientWithExtension struct {
	Id *float32 `json:"id,omitempty"`
	// Deprecated: Don't use because reasons
	Name string `json:"name"`
}
```

Notice that because we've not set `deprecated: true` to the `name` field, it doesn't generate a deprecation warning.

You can see this in more detail in [the example code](../examples/extensions/xdeprecatedreason/).

## `x-order`

Explicitly order struct fields.

Whether you like certain fields being ordered before others, or you want to perform more efficient packing of your structs, the `x-order` extension is here for you.

Note that `x-order` is 1-indexed - `x-order: 0` is not a valid value.

We can see this at play with the following schemas:

```yaml
openapi: "3.0.0"
info:
  version: 1.0.0
  title: x-order
components:
  schemas:
    Client:
      type: object
      required:
        - name
      properties:
        a_name:
          type: string
        id:
          type: number
    ClientWithExtension:
      type: object
      required:
        - name
      properties:
        a_name:
          type: string
          x-order: 2
        id:
          type: number
          x-order: 1
```

From here, we now get two different forms of the same type definition.

```go
// Client defines model for Client.
type Client struct {
	AName *string  `json:"a_name,omitempty"`
	Id    *float32 `json:"id,omitempty"`
}

// ClientWithExtension defines model for ClientWithExtension.
type ClientWithExtension struct {
	Id    *float32 `json:"id,omitempty"`
	AName *string  `json:"a_name,omitempty"`
}
```

You can see this in more detail in [the example code](../examples/extensions/xorder/).

## `x-oapi-codegen-only-honour-go-name`

Only honour the `x-go-name` when generating field names.

> [!WARNING]
> Using this option may lead to cases where `oapi-codegen`'s rewriting of field names to prevent clashes with other types, or to prevent including characters that may not be valid Go field names.

In some cases, you may not want use the inbuilt options for converting an OpenAPI field name to a Go field name, such as the `name-normalizer: "ToCamelCaseWithInitialisms"`, and instead trust the name that you've defined for the type better.

In this case, you can use `x-oapi-codegen-only-honour-go-name` to enforce this, alongside specifying the `allow-unexported-struct-field-names` compatibility option.

This allows you to take a spec such as:

```yaml
openapi: "3.0.0"
info:
  version: 1.0.0
  title: x-oapi-codegen-only-honour-go-name
components:
  schemas:
    TypeWithUnexportedField:
      description: A struct will be output where one of the fields is not exported
      properties:
        name:
          type: string
        id:
          type: string
          # NOTE that there is an explicit usage of a lowercase character
          x-go-name: accountIdentifier
          x-oapi-codegen-extra-tags:
            json: "-"
          x-oapi-codegen-only-honour-go-name: true
```

And we'll generate:

```go
// TypeWithUnexportedField A struct will be output where one of the fields is not exported
type TypeWithUnexportedField struct {
	accountIdentifier *string `json:"-"`
	Name              *string `json:"name,omitempty"`
}
```

You can see this in more detail in [the example code](../examples/extensions/xoapicodegenonlyhonourgoname).

## `x-oapi-codegen-enum-merge`

Choose how the enums of an `allOf`'s members combine, with `compatibility.schema-merging-behavior: v3`.

A value matches an `allOf` when it matches every member, so `v3` keeps only the enum values the members have in common, and reports an error when they have none. Some specs use `allOf` to add values to an enum instead. Set `x-oapi-codegen-enum-merge: union` on the schema with the `allOf`, or on a member's property that refines a property, to keep all the members' values:

```yaml
openapi: "3.0.0"
info:
  version: 1.0.0
  title: x-oapi-codegen-enum-merge
components:
  schemas:
    Status:
      type: string
      enum:
        - active
        - inactive
    ExtendedStatus:
      x-oapi-codegen-enum-merge: union
      allOf:
        - $ref: '#/components/schemas/Status'
        - enum:
            - archived
```

From here, we now get:

```go
// Defines values for ExtendedStatus.
const (
	ExtendedStatusActive   ExtendedStatus = "active"
	ExtendedStatusArchived ExtendedStatus = "archived"
	ExtendedStatusInactive ExtendedStatus = "inactive"
)

// ExtendedStatus defines model for ExtendedStatus.
type ExtendedStatus string
```

The other value, `intersection`, is the default. `v2` ignores the extension: it always keeps all the values. `v1` doesn't merge enums at all: it embeds the member's type. Validators read the `allOf` literally, so a service that validates requests against the spec has to accept the extra values some other way. See [How `allOf`, `anyOf` and `oneOf` become Go types](schema-merging.md#enums).
