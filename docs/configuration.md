# Configuration Reference

`oapi-codegen` is configured using a YAML configuration file.

This page is a structural overview. The authoritative, always-current reference for every setting is:

- the GoDoc for [`codegen.Configuration`](https://pkg.go.dev/github.com/oapi-codegen/oapi-codegen/v2/pkg/codegen#Configuration), which documents each field alongside its YAML key
- [the JSON Schema](../configuration-schema.json), which gives your editor autocompletion, hover documentation and validation via the Language Server Protocol (LSP)

To get the IDE experience, add this line to the top of your configuration file:

```yaml
# yaml-language-server: $schema=https://raw.githubusercontent.com/oapi-codegen/oapi-codegen/v2.9.0/configuration-schema.json
package: api
# ...
```

# Structure at a glance

Every setting is shown below with its default value. Each section links to the GoDoc describing its settings in detail.

<pre>
# Required: Go package name
package: api

# What to generate (only one server type at a time).
# If the `generate` block is omitted entirely, it defaults to generating
# an Echo server with models and an embedded spec.
# See <a href="https://pkg.go.dev/github.com/oapi-codegen/oapi-codegen/v2/pkg/codegen#GenerateOptions">GenerateOptions</a>
generate:
  chi-server: false
  echo-server: false
  echo5-server: false      # requires Go 1.25+
  fiber-server: false
  fiber-v3-server: false   # requires Go 1.25+
  gin-server: false
  gorilla-server: false
  iris-server: false
  std-http-server: false
  strict-server: false     # used alongside one of the server types above
  client: false
  models: false
  embedded-spec: false
  server-urls: false

# Backward compatibility settings. These preserve backward-compatible
# behavior when a bug fix or improvement changes generated output.
# See <a href="https://pkg.go.dev/github.com/oapi-codegen/oapi-codegen/v2/pkg/codegen#CompatibilityOptions">CompatibilityOptions</a>
compatibility:
  schema-merging-behavior: v2   # v1, v2 or v3: how allOf, anyOf and oneOf become Go types; see <a href="schema-merging.md">schema-merging.md</a>
  old-merge-schemas: false      # deprecated: an alias for schema-merging-behavior: v1
  old-allof-sibling-merging: false
  old-enum-conflicts: false
  old-aliasing: false
  disable-flatten-additional-properties: false
  disable-required-readonly-as-pointer: false
  always-prefix-enum-values: false
  apply-chi-middleware-first-to-last: false
  apply-gorilla-middleware-first-to-last: false
  circular-reference-limit: 0   # deprecated: no longer used
  allow-unexported-struct-field-names: false
  preserve-original-operation-id-casing-in-embedded-spec: false
  disable-enum-value-conflict-resolution: false
  headers-implicitly-required: false
  enable-auth-scopes-on-context: false
  sort-handler-registrations: false
  overlays-use-yaml-jsonpath: false  # read every overlay target in the pre-v2.9.0 JSONPath dialect instead of RFC 9535 (whole overlay, no per-target detection)
  old-param-type-mapping: false      # type parameters with `content` as before #2731 and #2732: $ref'd ones that are not JSON by their component's name (clients and servers for them do not compile), and JSON media types other than application/json as strings

# Output modification options
# See <a href="https://pkg.go.dev/github.com/oapi-codegen/oapi-codegen/v2/pkg/codegen#OutputOptions">OutputOptions</a>
output-options:
  include-tags: []
  exclude-tags: []
  include-operation-ids: []
  exclude-operation-ids: []
  exclude-schemas: []
  skip-fmt: false
  skip-prune: false
  name-normalizer: ""
  initialism-overrides: false
  additional-initialisms: []
  response-type-suffix: ""
  client-type-name: ""
  nullable-type: false
  disable-type-aliases-for-type: []
  resolve-type-name-collisions: false   # also resolves colliding struct field names; not renamed, to keep existing configurations working
  prefer-skip-optional-pointer: false
  prefer-skip-optional-pointer-with-omitzero: false
  prefer-skip-optional-pointer-on-container-types: false
  skip-enum-validate: false
  skip-enum-values: false
  skip-enum-via-oneof: false
  skip-open-enum-via-union: false   # true: an anyOf/oneOf of a primitive and the same primitive with an enum stays a union, instead of the primitive plus constants
  lenient-union-accessors: false   # schema-merging-behavior v3 only: see <a href="schema-merging.md#variants-with-additionalproperties-false">schema-merging.md</a>
  generate-types-for-anonymous-schemas: false
  # How OpenAPI type/format combinations map to Go types; user-specified
  # mappings are merged on top of these defaults.
  type-mapping:
    integer:
      default:
        type: int
      formats:
        int:    { type: int }
        int8:   { type: int8 }
        int16:  { type: int16 }
        int32:  { type: int32 }
        int64:  { type: int64 }
        uint:   { type: uint }
        uint8:  { type: uint8 }
        uint16: { type: uint16 }
        uint32: { type: uint32 }
        uint64: { type: uint64 }
    number:
      default:
        type: float32
      formats:
        float:  { type: float32 }
        double: { type: float64 }
    boolean:
      default:
        type: bool
    string:
      default:
        type: string
      formats:
        byte:      { type: "[]byte" }
        email:     { type: openapi_types.Email }
        date:      { type: openapi_types.Date }
        date-time: { type: time.Time, import: time }
        json:      { type: json.RawMessage, import: encoding/json }
        uuid:      { type: openapi_types.UUID }
        binary:    { type: openapi_types.File }
  # Superseded by struct-tags: a `yaml` entry there takes precedence over this flag
  yaml-tags: false
  # Configure generated struct tags. Entries are merged by name on top of the
  # defaults shown below, so redefining `json` replaces its template while new
  # names add tags. Values are Go text/templates over the variables
  # .FieldName, .IsOptional, .OmitEmpty, .OmitZero and .NeedsFormTag; a
  # template that renders empty suppresses the tag on that field. Tags are
  # emitted in alphabetical order. Per-field x-oapi-codegen-extra-tags and
  # x-go-json-ignore are applied on top of the rendered tags.
  struct-tags:
    tags:
      - name: json
        template: '{{.FieldName}}{{if .OmitEmpty}},omitempty{{end}}{{if .OmitZero}},omitzero{{end}}'
      - name: form
        template: '{{if .NeedsFormTag}}{{.FieldName}}{{if .OmitEmpty}},omitempty{{end}}{{end}}'
      # Additional tags can be added, e.g.:
      # - name: db
      #   template: '{{.FieldName}}'
  client-response-bytes-function: false
  # Make the Parse...Response functions of ClientWithResponses return
  # ErrOapiCodegenClientUnexpectedResponse, together with the response, for a
  # response which matches none of the responses the spec declares for the
  # operation. The error is declared in the generated code, for errors.Is.
  # By default such a response is returned without an error and with no typed
  # field set.
  # Responses are matched as they are without this setting, which decides
  # only what happens to one that matches nothing. A response with a typed
  # field is matched by its status code and by a Content-Type of its format:
  # a JSON response matches any Content-Type containing "json", unless its
  # status code declares several JSON media types, which are then told apart
  # by the whole Content-Type.
  # A response whose declared media types are not all unmarshaled into typed
  # fields (one without a schema, or one which is not JSON, YAML or XML) is
  # accepted with any Content-Type, and a default response without content
  # declares every response.
  client-response-error-on-unexpected-response: false
  skip-client-response-content-type: false
  skip-response-body-getters: false
  streaming-content-types: []
  # Short names for media types, used in generated type names. Keys are the
  # tag spliced into type names (e.g. the JSON in FindPetsJSONRequestBody),
  # values are regex patterns matched against request/response media types.
  # Matching media types get models generated and named with the short name.
  # User entries are merged on top of these defaults by key replacement
  # (an empty list disables a key); unmatched media types keep the
  # remaining built-in behavior.
  # A key ending in +json also declares its media types as JSON:
  # `AmzJSON+json: ['^application/x-amz-json-1\.1$']` names types with
  # AmzJSON, and that media type is typed by its schema and encoded and
  # decoded as JSON, in request bodies, responses and parameters with
  # `content`. Without the marker a key only names types. application/json
  # and media types with a +json suffix are JSON under any short name, or
  # none.
  # See <a href="content-types.md">content-types.md</a>
  content-types:
    JSON:      ['^application/json$']
    Formdata:  ['^application/x-www-form-urlencoded$']
    Multipart: ['^multipart/']
    Text:      ['^text/plain$']
  user-templates: {}
  # OpenAPI Overlay applied to the spec before generation
  overlay:
    path: ""
    strict: true

# External reference to Go package mapping, used when
# <a href="../README.md#import-mapping">splitting specs across multiple packages</a>
import-mapping: {}

# Remote documents that external $refs may be fetched from while the spec is
# loaded: each entry is a $ref URL without its fragment, or "*" for any URL.
# Empty by default: remote references are refused and only local files are
# followed. See <a href="../README.md#remote-references">remote references</a>
allow-remote-refs-from: []

# Additional Go imports to add to the generated code
additional-imports: []
</pre>
