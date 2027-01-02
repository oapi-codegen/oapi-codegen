package codegen

import (
	"encoding/json"
	"fmt"
	"go/parser"
	"go/scanner"
	"go/token"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/require"
)

// sinkAuditSpec is an OpenAPI document that uses every part of the
// specification whose text the generator copies into the Go source it
// writes. Each such text is a marker: an id and a plain value between section
// signs. The audit appends, to the values of chosen markers, text that would
// end the Go construct the value is written into (a string literal, a struct
// tag, a comment).
const sinkAuditSpec = `{
  "openapi": "§openapi:3.0.3§",
  "info": {"title": "§info_title:Audit§", "version": "§info_version:1.0§", "description": "§info_description:about§"},
  "servers": [
    {
      "url": "https://{§server_variable:env§}.example.com/§server_url:v1§",
      "description": "§server_description:production§",
      "x-go-name": "§server_x_go_name:Production§",
      "variables": {"§server_variable:env§": {"default": "§server_variable_default:a§", "enum": ["§server_variable_default:a§", "§server_variable_enum:b§"],
        "description": "§server_variable_description:which§"}}
    }
  ],
  "security": [{"§security_scheme:oauth§": ["§security_scope:read§"]}],
  "paths": {
    "/things/{§path_param:id§}/§path_segment:sub§": {
      "parameters": [
        {"name": "§path_param:id§", "in": "path", "required": true, "style": "§path_param_style:simple§",
         "schema": {"type": "string", "format": "§path_param_format:fmt§"}},
        {"name": "§shared_param:X-Trace§", "in": "header", "style": "§shared_param_style:simple§", "schema": {"type": "string"}}
      ],
      "get": {
        "operationId": "§operation_id:getThing§",
        "summary": "§operation_summary:summary§",
        "description": "§operation_description:description§",
        "tags": ["§tag:things§"],
        "security": [{"§security_scheme:oauth§": ["§security_scope:read§"]}],
        "parameters": [
          {"name": "§query_param:q§", "in": "query", "style": "§query_param_style:form§", "description": "§param_description:a filter§",
           "x-go-name": "§param_x_go_name:Query§",
           "schema": {"type": "string", "format": "§query_param_format:fmt§"}},
          {"name": "§required_query_param:r§", "in": "query", "required": true, "schema": {"type": "integer"}},
          {"name": "§object_query_param:filter§", "in": "query", "style": "deepObject", "explode": true,
           "schema": {"type": "object", "properties": {"§object_query_param_property:a§": {"type": "string"}}}},
          {"name": "§content_query_param:blob§", "in": "query",
           "content": {"application/json": {"schema": {"type": "object", "properties": {"k": {"type": "string"}}}}}},
          {"name": "§header_param:X-Header§", "in": "header", "style": "§header_param_style:simple§",
           "schema": {"type": "string", "format": "§header_param_format:fmt§"}},
          {"name": "§required_header_param:X-Required§", "in": "header", "required": true, "schema": {"type": "string"}},
          {"name": "§cookie_param:session§", "in": "cookie", "style": "§cookie_param_style:form§", "schema": {"type": "string"}},
          {"name": "§required_cookie_param:must§", "in": "cookie", "required": true, "schema": {"type": "string"}},
          {"$ref": "#/components/parameters/§component_parameter:Limit§"}
        ],
        "responses": {
          "200": {
            "description": "§response_description:found§",
            "headers": {
              "§response_header:X-Rate§": {"style": "§response_header_style:simple§", "description": "§response_header_description:rate§",
               "schema": {"type": "integer", "format": "§response_header_format:int32§"}},
              "X-Shared": {"$ref": "#/components/headers/§component_header:Shared§"}
            },
            "content": {
              "application/json": {"schema": {"$ref": "#/components/schemas/§schema_name:Thing§"}},
              "application/json; profile=§response_json_content_type:audit§": {"schema": {"$ref": "#/components/schemas/§schema_name:Thing§"}},
              "§response_content_type:application/x-audit§": {"schema": {"type": "string"}}
            }
          },
          "404": {"$ref": "#/components/responses/§component_response:NotFound§"},
          "default": {"description": "error", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/Pet"}}}}
        },
        "callbacks": {
          "§callback_name:onEvent§": {
            "{$request.query.url}/§callback_expression:event§": {
              "post": {
                "operationId": "§callback_operation_id:eventHappened§",
                "summary": "§callback_summary:summary§",
                "parameters": [
                  {"name": "§callback_query_param:sig§", "in": "query", "style": "§callback_query_param_style:form§", "schema": {"type": "string"}},
                  {"name": "§callback_header_param:X-Sig§", "in": "header", "style": "§callback_header_param_style:simple§", "schema": {"type": "string"}}
                ],
                "requestBody": {"content": {"application/json": {"schema": {"$ref": "#/components/schemas/§schema_name:Thing§"}}}},
                "responses": {"200": {"description": "ok"}}
              },
              "additionalOperations": {
                "§callback_additional_operation:NOTIFY§": {"operationId": "eventNotified", "responses": {"200": {"description": "ok"}}}
              }
            }
          }
        }
      },
      "post": {
        "operationId": "§second_operation_id:createThing§",
        "requestBody": {
          "description": "§request_body_description:the thing§",
          "content": {
            "application/json": {"schema": {"$ref": "#/components/schemas/§schema_name:Thing§"}},
            "application/json; profile=§request_json_content_type:audit§": {"schema": {"$ref": "#/components/schemas/§schema_name:Thing§"}},
            "§request_content_type:application/x-audit§": {"schema": {"type": "string"}},
            "multipart/form-data": {"schema": {"type": "object", "properties": {"§multipart_property:file§": {"type": "string", "format": "binary"}}}},
            "application/x-www-form-urlencoded": {"schema": {"type": "object", "properties": {"§form_property:field§": {"type": "string"}}}},
            "text/plain": {"schema": {"type": "string"}}
          }
        },
        "responses": {
          "201": {"description": "created", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/Extensible"}}}},
          "4XX": {"description": "§range_response_description:refused§", "content": {"text/plain": {"schema": {"type": "string"}}}}
        }
      },
      "put": {
        "operationId": "replaceThing",
        "requestBody": {"$ref": "#/components/requestBodies/§component_request_body:ThingBody§"},
        "responses": {"204": {"description": "replaced"}}
      },
      "additionalOperations": {
        "§additional_operation:PURGE§": {"operationId": "purgeThing", "responses": {"204": {"description": "purged"}}}
      }
    }
  },
  "webhooks": {
    "§webhook_name:thingChanged§": {
      "post": {
        "operationId": "§webhook_operation_id:thingChanged§",
        "parameters": [
          {"name": "§webhook_query_param:attempt§", "in": "query", "style": "§webhook_query_param_style:form§", "schema": {"type": "integer"}},
          {"name": "§webhook_header_param:X-Hook§", "in": "header", "style": "§webhook_header_param_style:simple§", "schema": {"type": "string"}}
        ],
        "requestBody": {"content": {"application/json": {"schema": {"$ref": "#/components/schemas/§schema_name:Thing§"}}}},
        "responses": {"200": {"description": "ok"}}
      },
      "additionalOperations": {
        "§webhook_additional_operation:NOTIFY§": {"operationId": "thingNotified", "responses": {"200": {"description": "ok"}}}
      }
    }
  },
  "components": {
    "securitySchemes": {
      "§security_scheme:oauth§": {"type": "http", "scheme": "bearer", "description": "§security_scheme_description:a token§"}
    },
    "parameters": {
      "§component_parameter:Limit§": {"name": "§component_parameter_name:limit§", "in": "query", "style": "§component_parameter_style:form§", "schema": {"type": "integer"}}
    },
    "headers": {
      "§component_header:Shared§": {"style": "§component_header_style:simple§", "schema": {"type": "string"}}
    },
    "requestBodies": {
      "§component_request_body:ThingBody§": {"content": {"application/json": {"schema": {"$ref": "#/components/schemas/§schema_name:Thing§"}}}}
    },
    "responses": {
      "§component_response:NotFound§": {
        "description": "§component_response_description:missing§",
        "headers": {"§component_response_header:X-Why§": {"schema": {"type": "string"}}},
        "content": {"application/json": {"schema": {"type": "object", "properties": {"§inline_response_property:reason§": {"type": "string"}}}}}
      }
    },
    "schemas": {
      "§schema_name:Thing§": {
        "type": "object",
        "title": "§schema_title:A thing§",
        "description": "§schema_description:a thing§",
        "required": ["§required_property:name§"],
        "properties": {
          "§required_property:name§": {"type": "string", "description": "§property_description:its name§", "format": "§property_format:fmt§",
            "default": "§property_default:anonymous§", "pattern": "§property_pattern:^a§"},
          "§optional_property:note§": {"type": "string", "x-deprecated-reason": "§deprecated_reason:use name§", "deprecated": true},
          "kind": {"type": "string", "enum": ["§enum_value:small§", "large"]},
          "level": {"type": "string", "enum": ["low", "high"], "x-enum-varnames": ["§enum_varname:Low§", "High"]},
          "grade": {"type": "string", "enum": ["pass", "fail"], "x-enumNames": ["§enum_name:Pass§", "Fail"]},
          "color": {"type": "string", "oneOf": [{"const": "§const_value:red§", "title": "§const_title:Red§"}, {"const": "blue", "title": "Blue"}]},
          "nested": {"type": "object", "properties": {"§nested_property:inner§": {"type": "integer"}}},
          "list": {"type": "array", "items": {"type": "object", "properties": {"§array_item_property:entry§": {"type": "string"}}}},
          "renamed": {"type": "string", "x-go-name": "§x_go_name:Renamed§"},
          "§honoured_property:kept§": {"type": "string", "x-oapi-codegen-only-honour-go-name": true},
          "honoured": {"type": "string", "x-go-name": "§honoured_x_go_name:keptName§", "x-oapi-codegen-only-honour-go-name": true},
          "typed": {"type": "string", "x-go-type": "§x_go_type:string§"},
          "imported": {"type": "string", "x-go-type": "audit.Value",
            "x-go-type-import": {"path": "§x_go_type_import_path:example.com/audit§", "name": "§x_go_type_import_name:audit§"}},
          "tagged": {"type": "string", "x-oapi-codegen-extra-tags": {"§extra_tag_key:validate§": "§extra_tag_value:required§"}}
        }
      },
      "Extensible": {
        "type": "object",
        "x-go-type-name": "§x_go_type_name:ExtensibleThing§",
        "properties": {"§additional_properties_sibling:known§": {"type": "string"}},
        "additionalProperties": {"type": "integer"}
      },
      "Cat": {"type": "object", "required": ["§discriminator_property:petType§"],
        "properties": {"§discriminator_property:petType§": {"type": "string"}, "§cat_property:lives§": {"type": "integer"}}},
      "§implicit_variant:Dog§": {"type": "object", "required": ["§discriminator_property:petType§"],
        "properties": {"§discriminator_property:petType§": {"type": "string"}, "bark": {"type": "string"}}},
      "Pet": {
        "oneOf": [{"$ref": "#/components/schemas/Cat"}, {"$ref": "#/components/schemas/§implicit_variant:Dog§"}],
        "discriminator": {"propertyName": "§discriminator_property:petType§", "mapping": {"§discriminator_mapping_key:cat§": "#/components/schemas/Cat"}}
      },
      "PetWithFields": {
        "type": "object",
        "properties": {"§union_sibling_property:owner§": {"type": "string"}},
        "oneOf": [{"$ref": "#/components/schemas/Cat"}, {"$ref": "#/components/schemas/§implicit_variant:Dog§"}],
        "discriminator": {"propertyName": "§discriminator_property:petType§", "mapping": {"§discriminator_mapping_key:cat§": "#/components/schemas/Cat"}}
      },
      "Circle": {"type": "object", "required": ["sides"], "properties": {"sides": {"type": "integer"}, "radius": {"type": "number"}}},
      "Square": {"type": "object", "required": ["sides"], "properties": {"sides": {"type": "integer"}, "edge": {"type": "number"}}},
      "Shape": {
        "oneOf": [{"$ref": "#/components/schemas/Circle"}, {"$ref": "#/components/schemas/Square"}],
        "discriminator": {"propertyName": "sides", "mapping": {"§number_discriminator_mapping_key:1§": "#/components/schemas/Circle", "4": "#/components/schemas/Square"}}
      },
      "Combined": {
        "allOf": [
          {"$ref": "#/components/schemas/§schema_name:Thing§"},
          {"type": "object", "properties": {"§all_of_property:extra§": {"type": "string"}}}
        ]
      },
      "Loose": {"anyOf": [{"type": "string"}, {"type": "object", "properties": {"§any_of_property:loose§": {"type": "string"}}}]}
    }
  }
}`

var sinkAuditMarker = regexp.MustCompile(`§([a-z0-9_]+):([^§]*)§`)

// sinkAuditFields lists the ids of the markers in sinkAuditSpec.
func sinkAuditFields() []string {
	seen := map[string]bool{}
	for _, m := range sinkAuditMarker.FindAllStringSubmatch(sinkAuditSpec, -1) {
		seen[m[1]] = true
	}
	delete(seen, "openapi")
	fields := make([]string, 0, len(seen))
	for id := range seen {
		fields = append(fields, id)
	}
	sort.Strings(fields)
	return fields
}

// renderSinkAuditSpec returns sinkAuditSpec for the given OpenAPI version,
// with every marker replaced by its own text, followed by what plant returns
// for the marker's id.
func renderSinkAuditSpec(version string, plant func(field string) string) string {
	return sinkAuditMarker.ReplaceAllStringFunc(sinkAuditSpec, func(marker string) string {
		m := sinkAuditMarker.FindStringSubmatch(marker)
		value := m[2]
		if m[1] == "openapi" {
			value = version
		} else if plant != nil {
			value += plant(m[1])
		}
		quoted, err := json.Marshal(value)
		if err != nil {
			panic(err)
		}
		return string(quoted[1 : len(quoted)-1])
	})
}

// plantIn returns a function for renderSinkAuditSpec that plants text in the
// given fields and nothing in the others.
func plantIn(fields []string, text string) func(string) string {
	return func(field string) string {
		if slices.Contains(fields, field) {
			return text
		}
		return ""
	}
}

// sinkAuditCanary is a name the generator never writes on its own. Each
// payload is built so that the name is a Go identifier token exactly when the
// payload has left the construct it was written into.
const sinkAuditCanary = "zzcanary"

var sinkAuditPayloads = []struct{ name, text string }{
	{"double quote", `"+zzcanary()+"`},
	{"backslash", `\`},
	{"backtick", "`+zzcanary()+`"},
	{"newline", "\nzzcanary()\n"},
	{"semicolon", ";zzcanary();"},
}

// sinkAuditConfigs are the configurations the audit generates with: every
// generator, and the options that change how names from the spec are
// written.
var sinkAuditConfigs = []struct {
	name     string
	generate GenerateOptions
	adjust   func(*Configuration)
	// both is set for the configurations that are also run with the spec
	// as OpenAPI 3.0. The others are run with it as 3.1 only, which adds
	// the webhooks to everything 3.0 has.
	both bool
}{
	{name: "models", generate: GenerateOptions{Models: true, EmbeddedSpec: true}, both: true},
	{name: "models, names verbatim", generate: GenerateOptions{Models: true}, adjust: func(c *Configuration) {
		c.OutputOptions.Naming.ExplicitNames = ExplicitNamesVerbatim
	}},
	{name: "models, unexported field names", generate: GenerateOptions{Models: true}, adjust: func(c *Configuration) {
		c.Compatibility.AllowUnexportedStructFieldNames = true
	}},
	{name: "models, yaml tags", generate: GenerateOptions{Models: true}, adjust: func(c *Configuration) {
		c.OutputOptions.EnableYamlTags = true
		c.OutputOptions.NullableType = true
	}},
	{name: "models, v1 merge", generate: GenerateOptions{Models: true}, adjust: func(c *Configuration) {
		c.Compatibility.SchemaMergingBehavior = SchemaMergingV1
	}},
	{name: "models, v3 merge", generate: GenerateOptions{Models: true}, adjust: func(c *Configuration) {
		c.Compatibility.SchemaMergingBehavior = SchemaMergingV3
	}},
	{name: "client", generate: GenerateOptions{Client: true, Models: true}, both: true},
	{name: "chi", generate: GenerateOptions{ChiServer: true, Models: true}, adjust: func(c *Configuration) {
		c.Compatibility.EnableAuthScopesOnContext = true
	}},
	{name: "chi, strict", generate: GenerateOptions{ChiServer: true, Strict: true, Models: true}, both: true},
	{name: "std-http", generate: GenerateOptions{StdHTTPServer: true, Models: true}},
	{name: "gorilla", generate: GenerateOptions{GorillaServer: true, Models: true}},
	{name: "echo, strict", generate: GenerateOptions{EchoServer: true, Strict: true, Models: true}},
	{name: "echo5", generate: GenerateOptions{Echo5Server: true, Models: true}},
	{name: "gin, strict", generate: GenerateOptions{GinServer: true, Strict: true, Models: true}},
	{name: "fiber, strict", generate: GenerateOptions{FiberServer: true, Strict: true, Models: true}},
	{name: "fiber v3", generate: GenerateOptions{FiberV3Server: true, Models: true}},
	{name: "iris, strict", generate: GenerateOptions{IrisServer: true, Strict: true, Models: true}},
	{name: "server URLs", generate: GenerateOptions{ServerURLs: true}},
}

// sinkAuditGenerate generates code for a rendering of sinkAuditSpec without
// validating the spec's text and without formatting the output, so that the
// result is exactly what the templates and the encoders wrote. Nothing is
// pruned either: every part of the spec is generated. loaded is false when
// the document could not be loaded at all, which happens when the planted
// text makes a $ref unresolvable.
func sinkAuditGenerate(spec string, generate GenerateOptions, adjust func(*Configuration)) (code string, loaded bool, err error) {
	swagger, err := openapi3.NewLoader().LoadFromData([]byte(spec))
	if err != nil {
		return "", false, err
	}
	config := Configuration{
		PackageName:   "audit",
		Generate:      generate,
		OutputOptions: OutputOptions{SkipFmt: true, SkipPrune: true},
	}
	if adjust != nil {
		adjust(&config)
	}
	code, err = generateWithoutValidation(swagger, config)
	return code, true, err
}

func generateWithoutValidation(swagger *openapi3.T, opts Configuration) (string, error) {
	return generate(swagger, opts, false)
}

// sinkAuditCheck reports what is wrong with generated source: a syntax error,
// or the canary appearing as an identifier. It returns "" for sound source.
func sinkAuditCheck(src string) string {
	fset := token.NewFileSet()
	if _, err := parser.ParseFile(fset, "audit.go", src, parser.SkipObjectResolution); err != nil {
		return "syntax error: " + describeSourceError(src, err)
	}
	var s scanner.Scanner
	file := fset.AddFile("scan.go", fset.Base(), len(src))
	s.Init(file, []byte(src), nil, 0)
	for {
		pos, tok, lit := s.Scan()
		if tok == token.EOF {
			return ""
		}
		if tok == token.IDENT && lit == sinkAuditCanary {
			line := fset.Position(pos).Line
			return fmt.Sprintf("the payload is code at line %d: %s", line, sourceLine(src, line))
		}
	}
}

func describeSourceError(src string, err error) string {
	if list, ok := err.(scanner.ErrorList); ok && len(list) > 0 {
		return fmt.Sprintf("%s at line %d: %s", list[0].Msg, list[0].Pos.Line, sourceLine(src, list[0].Pos.Line))
	}
	return err.Error()
}

func sourceLine(src string, line int) string {
	lines := strings.Split(src, "\n")
	if line < 1 || line > len(lines) {
		return ""
	}
	text := strings.TrimSpace(lines[line-1])
	if len(text) > 160 {
		text = text[:160] + "…"
	}
	return text
}

// TestGeneratedSourceIsSoundForAnySpecText plants, in every part of a spec
// whose text reaches the generated source, text that would end a Go string
// literal, struct tag or comment, and checks for every generator that the
// output is still well-formed Go in which the planted text is not code. The
// validation of the spec is turned off: the generated source has to be sound
// because of how the text is written into it, not because of what the
// validation happens to reject or to reach.
func TestGeneratedSourceIsSoundForAnySpecText(t *testing.T) {
	audit := sinkAudit{refused: map[string]bool{}}
	for _, version := range []string{"3.1.0", "3.0.3"} {
		for _, config := range sinkAuditConfigs {
			if version == "3.0.3" && !config.both {
				continue
			}
			t.Run(version+"/"+config.name, func(t *testing.T) {
				audit.version, audit.generate, audit.adjust = version, config.generate, config.adjust
				code, loaded, err := sinkAuditGenerate(renderSinkAuditSpec(version, nil), config.generate, config.adjust)
				require.True(t, loaded, "the plain spec does not load: %v", err)
				require.NoError(t, err, "the plain spec does not generate")
				require.Empty(t, sinkAuditCheck(code), "the plain spec generates unsound source")

				for _, payload := range sinkAuditPayloads {
					audit.payloadName, audit.payload = payload.name, payload.text
					// The fields that have refused some text are likely to
					// refuse this one too, and would make the generation
					// of all the others fail with them.
					var rest []string
					for _, field := range sinkAuditFields() {
						if audit.refused[field] {
							audit.plant(t, []string{field})
						} else {
							rest = append(rest, field)
						}
					}
					audit.plant(t, rest)
				}
			})
		}
	}
}

// sinkAudit is the state of one run of the audit: what is being generated,
// the text being planted, and the fields seen to refuse text.
type sinkAudit struct {
	version              string
	generate             GenerateOptions
	adjust               func(*Configuration)
	payloadName, payload string
	refused              map[string]bool
}

// plant plants the text in all of fields at once and checks the generated
// source. Planting it in one field at a time takes minutes, and almost every
// field is fine, so the fields are only told apart when there is something
// to tell: when the source is unsound, to name the fields responsible, and
// when generation fails, because the text one field refuses would otherwise
// hide what the others do with it. Then the fields are halved until what is
// left is one field.
func (a *sinkAudit) plant(t *testing.T, fields []string) {
	if len(fields) == 0 {
		return
	}
	code, loaded, err := sinkAuditGenerate(renderSinkAuditSpec(a.version, plantIn(fields, a.payload)), a.generate, a.adjust)
	var problem string
	if loaded && err == nil {
		if problem = sinkAuditCheck(code); problem == "" {
			return
		}
	}
	if len(fields) > 1 {
		half := len(fields) / 2
		a.plant(t, fields[:half])
		a.plant(t, fields[half:])
		return
	}
	if problem == "" {
		// The document or the generator refuses the text, so it reaches
		// no source.
		a.refused[fields[0]] = true
		return
	}
	t.Errorf("%s with a %s: %s", fields[0], a.payloadName, problem)
}

// sinkAuditUnwritten are the markers whose text the generator does not write
// anywhere today. They stay in the spec so that the audit covers them the
// day it does.
var sinkAuditUnwritten = []string{
	"callback_expression",
	"component_header",
	"component_response_description",
	"cookie_param_style",
	"info_description",
	"info_version",
	"property_default",
	"property_format",
	"property_pattern",
	"range_response_description",
	"request_body_description",
	"response_description",
	"response_header_description",
	"schema_title",
	"security_scheme_description",
	"tag",
}

// TestSinkAuditReachesTheGeneratedSource checks the audit itself: text
// planted in a marker has to show up in the source of some generator, or the
// audit would pass for that marker without having looked at anything.
func TestSinkAuditReachesTheGeneratedSource(t *testing.T) {
	fields := sinkAuditFields()
	token := func(field string) string {
		if field == "number_discriminator_mapping_key" {
			// Text after the number makes the key a string for the v1 and
			// v2 merges, which write it, and an error for v3. A digit keeps
			// it a number, which all of them write.
			return "7"
		}
		return fmt.Sprintf("zzreach%03dx", slices.Index(fields, field))
	}
	written := map[string]bool{}
	for _, version := range []string{"3.0.3", "3.1.0"} {
		for _, config := range sinkAuditConfigs {
			code, loaded, err := sinkAuditGenerate(renderSinkAuditSpec(version, token), config.generate, config.adjust)
			require.True(t, loaded, "%s: the spec does not load: %v", config.name, err)
			require.NoError(t, err, config.name)
			code = strings.ToLower(code)
			for _, field := range fields {
				if field != "number_discriminator_mapping_key" && strings.Contains(code, token(field)) {
					written[field] = true
				}
			}
			if strings.Contains(code, "case 17:") {
				written["number_discriminator_mapping_key"] = true
			}
		}
	}
	for _, field := range fields {
		switch unwritten := slices.Contains(sinkAuditUnwritten, field); {
		case !written[field] && !unwritten:
			t.Errorf("the text of %s reaches no generated source: the audit does not cover it", field)
		case written[field] && unwritten:
			t.Errorf("the text of %s is written to the generated source: remove it from sinkAuditUnwritten", field)
		}
	}
}
