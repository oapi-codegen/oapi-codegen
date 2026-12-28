package codegen

import (
	"go/format"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const contentTypesVendoredSpec = `
openapi: "3.0.0"
info:
  version: 1.0.0
  title: Content types test
paths:
  /pets:
    post:
      operationId: addPet
      requestBody:
        required: true
        content:
          application/vnd.mycompany.v1+json:
            schema:
              $ref: '#/components/schemas/Pet'
      responses:
        '200':
          description: ok
          content:
            application/vnd.mycompany.v1+json:
              schema:
                $ref: '#/components/schemas/Pet'
components:
  schemas:
    Pet:
      type: object
      properties:
        name:
          type: string
`

func contentTypesTestConfiguration(contentTypes map[string][]string) Configuration {
	return Configuration{
		PackageName: "api",
		Generate: GenerateOptions{
			StdHTTPServer: true,
			Strict:        true,
			Client:        true,
			Models:        true,
		},
		OutputOptions: OutputOptions{
			ContentTypes: contentTypes,
		},
	}
}

func TestContentTypesShortName(t *testing.T) {
	loader := openapi3.NewLoader()
	swagger, err := loader.LoadFromData([]byte(contentTypesVendoredSpec))
	require.NoError(t, err)

	code, err := Generate(swagger, contentTypesTestConfiguration(map[string][]string{
		"V1": {`^application/vnd\.mycompany\.v1\+json$`},
	}))
	require.NoError(t, err)

	_, err = format.Source([]byte(code))
	require.NoError(t, err)

	// Request body model and client method use the short name.
	assert.Contains(t, code, "type AddPetV1RequestBody = Pet")
	assert.Contains(t, code, "AddPetWithV1Body(")
	// Client response wrapper field uses the short name and is deserialized
	// as JSON (derived from the media type, not the name).
	assert.Contains(t, code, "V1200 *Pet")
	assert.Contains(t, code, "response.V1200 = &dest")
	assert.Contains(t, code, "runtime.JSONUnmarshal(bodyBytes, &dest)")
	// Strict server envelope uses the short name.
	assert.Contains(t, code, "type AddPet200V1Response Pet")
}

func TestContentTypesUnsetKeepsDefaultNames(t *testing.T) {
	loader := openapi3.NewLoader()
	swagger, err := loader.LoadFromData([]byte(contentTypesVendoredSpec))
	require.NoError(t, err)

	code, err := Generate(swagger, contentTypesTestConfiguration(nil))
	require.NoError(t, err)

	assert.NotContains(t, code, "V1200")
	assert.NotContains(t, code, "AddPetV1RequestBody")
}

func TestStrictWildcardJSONResponseSkipFmt(t *testing.T) {
	const spec = `
openapi: "3.0.0"
info: {title: Wildcard JSON response, version: 1.0.0}
paths:
  /things:
    get:
      operationId: getThing
      responses:
        default:
          description: A JSON response
          content:
            application/*+json:
              schema: {type: string}
`
	for _, tt := range []struct {
		name   string
		server GenerateOptions
		want   string
	}{
		{"fiber", GenerateOptions{FiberServer: true}, "ctx.JSON(&response.Body, contentType)"},
		{"fiber v3", GenerateOptions{FiberV3Server: true}, "ctx.JSON(&response.Body, contentType)"},
		{"iris", GenerateOptions{IrisServer: true}, `ctx.ResponseWriter().Header().Set("Content-Type", contentType)`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			resetGlobalState(t)
			code := generateSpec(t, spec, func(c *Configuration) {
				c.Generate = tt.server
				c.Generate.Strict = true
				c.OutputOptions.SkipFmt = true
			})

			// SkipFmt leaves imports untouched. Parse without letting goimports
			// supply a missing import for the fallback.
			src, err := format.Source([]byte(code))
			require.NoError(t, err)
			assert.NotContains(t, code, "cmp.")
			visitor := visitorOf(t, string(src), "GetThingdefaultApplicationWildcardPlusJSONResponse")
			assert.Contains(t, visitor, `contentType := response.ContentType
	if contentType == "" {
		contentType = "application/json"
	}`)
			assert.Contains(t, visitor, tt.want)
		})
	}
}

func TestContentTypesRenamesBuiltinWithoutChangingBehavior(t *testing.T) {
	spec := `
openapi: "3.0.0"
info:
  version: 1.0.0
  title: Content types form test
paths:
  /login:
    post:
      operationId: login
      requestBody:
        required: true
        content:
          application/x-www-form-urlencoded:
            schema:
              type: object
              properties:
                user:
                  type: string
      responses:
        '204':
          description: no content
`
	loader := openapi3.NewLoader()
	swagger, err := loader.LoadFromData([]byte(spec))
	require.NoError(t, err)

	// Renaming a built-in means adding the new key and disabling the default
	// one; leaving both matching is an ambiguity error (checked below).
	code, err := Generate(swagger, contentTypesTestConfiguration(map[string][]string{
		"Form":     {`^application/x-www-form-urlencoded$`},
		"Formdata": {},
	}))
	require.NoError(t, err)

	_, err = format.Source([]byte(code))
	require.NoError(t, err)

	// The type names use the custom short name instead of "Formdata"...
	assert.Contains(t, code, "LoginFormRequestBody")
	assert.NotContains(t, code, "LoginFormdataRequestBody")
	// ...but form handling is still derived from the media type.
	assert.Contains(t, code, "runtime.BindForm")
	assert.Contains(t, code, "runtime.MarshalForm")

	// Without disabling the default key, the media type matches under both
	// short names.
	_, err = Generate(swagger, contentTypesTestConfiguration(map[string][]string{
		"Form": {`^application/x-www-form-urlencoded$`},
	}))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "multiple short names")
	assert.Contains(t, err.Error(), "Formdata")
}

func TestContentTypesGeneratesModelForUnsupportedMediaType(t *testing.T) {
	spec := `
openapi: "3.0.0"
info:
  version: 1.0.0
  title: Content types csv test
paths:
  /report:
    post:
      operationId: uploadReport
      requestBody:
        required: true
        content:
          text/csv:
            schema:
              type: string
      responses:
        '200':
          description: the processed report
          content:
            text/csv:
              schema:
                type: string
`
	loader := openapi3.NewLoader()
	swagger, err := loader.LoadFromData([]byte(spec))
	require.NoError(t, err)

	// Without a mapping, text/csv gets no model at all.
	code, err := Generate(swagger, contentTypesTestConfiguration(nil))
	require.NoError(t, err)
	assert.NotContains(t, code, "UploadReportCSVRequestBody")

	code, err = Generate(swagger, contentTypesTestConfiguration(map[string][]string{
		"CSV": {`^text/csv$`},
	}))
	require.NoError(t, err)

	_, err = format.Source([]byte(code))
	require.NoError(t, err)

	// The model is generated with the short name, but the wire-level handling
	// stays the generic io.Reader passthrough.
	assert.Contains(t, code, "type UploadReportCSVBody = string")
	assert.Contains(t, code, "type UploadReportCSVRequestBody = UploadReportCSVBody")
	assert.Contains(t, code, "Body io.Reader")
	assert.NotContains(t, code, "NewUploadReportRequestWithCSVBody")

	// On the response side the mapping affects naming only: typed client
	// response fields are generated solely for media types we know how to
	// deserialize (JSON, YAML, XML), so the mapped CSV response exposes just
	// the raw body — no CSV200 field and no unmarshal case.
	assert.Contains(t, code, "ParseUploadReportResponse")
	assert.NotContains(t, code, "CSV200")
	assert.NotContains(t, code, "response.CSV200")
}

func TestContentTypesAmbiguousMatchErrors(t *testing.T) {
	loader := openapi3.NewLoader()
	swagger, err := loader.LoadFromData([]byte(contentTypesVendoredSpec))
	require.NoError(t, err)

	_, err = Generate(swagger, contentTypesTestConfiguration(map[string][]string{
		"Mine":  {`^application/vnd\.mycompany\.`},
		"AnyV1": {`\.v1\+json$`},
	}))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "multiple short names")
	assert.Contains(t, err.Error(), "AnyV1")
	assert.Contains(t, err.Error(), "Mine")
}

func TestContentTypesValidation(t *testing.T) {
	badRegex := OutputOptions{ContentTypes: map[string][]string{
		"JSON": {`[`},
	}}
	problems := badRegex.Validate()
	require.Contains(t, problems, "content-types")
	assert.Contains(t, problems["content-types"], "invalid content-types pattern")

	badName := OutputOptions{ContentTypes: map[string][]string{
		"not-a-go-name": {`^application/json$`},
	}}
	problems = badName.Validate()
	require.Contains(t, problems, "content-types")
	assert.Contains(t, problems["content-types"], "not usable in Go type names")

	ok := OutputOptions{ContentTypes: map[string][]string{
		"V1": {`^application/vnd\.mycompany\.v1\+json$`},
	}}
	assert.Empty(t, ok.Validate())
}

func TestContentTypeNameTagsTagFor(t *testing.T) {
	// With no user entries, the defaults apply.
	m, err := compileContentTypeNameTags(nil)
	require.NoError(t, err)

	for contentType, want := range map[string]string{
		"application/json":                  "JSON",
		"application/x-www-form-urlencoded": "Formdata",
		"multipart/form-data":               "Multipart",
		"multipart/mixed":                   "Multipart",
		"text/plain":                        "Text",
		// Vendored JSON isn't part of the mapping; callers derive its name
		// from the media type.
		"application/vnd.api+json": "",
		"text/csv":                 "",
	} {
		tag, err := m.TagFor(contentType)
		require.NoError(t, err)
		assert.Equal(t, want, tag, contentType)
	}

	// User entries replace default keys wholesale.
	m, err = compileContentTypeNameTags(map[string][]string{
		"JSON": {`^application/vnd\.foo\+json$`},
		"Text": {},
	})
	require.NoError(t, err)

	tag, err := m.TagFor("application/vnd.foo+json")
	require.NoError(t, err)
	assert.Equal(t, "JSON", tag)

	// application/json no longer matches the replaced JSON key...
	tag, err = m.TagFor("application/json")
	require.NoError(t, err)
	assert.Equal(t, "", tag)

	// ...and an empty list disables a key.
	tag, err = m.TagFor("text/plain")
	require.NoError(t, err)
	assert.Equal(t, "", tag)

	// Untouched defaults survive the merge.
	tag, err = m.TagFor("multipart/form-data")
	require.NoError(t, err)
	assert.Equal(t, "Multipart", tag)
}

// A media type is JSON if it is application/json or has a +json suffix,
// whatever short name it has, or if it is listed under the JSON short name.
func TestIsJSONMediaType(t *testing.T) {
	tests := []struct {
		name      string
		mapping   map[string][]string
		mediaType string
		want      bool
	}{
		{name: "application/json", mediaType: "application/json", want: true},
		{name: "with a charset", mediaType: "application/json; charset=utf-8", want: true},
		{name: "+json suffix", mediaType: "application/vnd.api+json", want: true},
		{name: "not JSON", mediaType: "application/x-thing", want: false},
		{name: "text/plain", mediaType: "text/plain", want: false},
		{name: "text/json", mediaType: "text/json", want: false},
		{name: "JSON lines", mediaType: "application/jsonl", want: false},
		{
			// A key without the marker only names types, JSON included.
			name:      "listed under JSON",
			mapping:   map[string][]string{"JSON": {`^application/json$`, `^application/x-thing$`}},
			mediaType: "application/x-thing",
			want:      false,
		},
		{
			name:      "listed under JSON with the +json marker",
			mapping:   map[string][]string{"JSON+json": {`^application/json$`, `^application/x-thing$`}},
			mediaType: "application/x-thing",
			want:      true,
		},
		{
			name:      "listed under a short name with the +json marker",
			mapping:   map[string][]string{"Thing+json": {`^application/x-thing$`}},
			mediaType: "application/x-thing",
			want:      true,
		},
		{
			// The marker says so of its own key alone.
			name:      "listed under a short name next to one with the marker",
			mapping:   map[string][]string{"Thing+json": {`^application/x-thing$`}, "Other": {`^application/x-other$`}},
			mediaType: "application/x-other",
			want:      false,
		},
		{
			name:      "listed under another short name",
			mapping:   map[string][]string{"Thing": {`^application/x-thing$`}},
			mediaType: "application/x-thing",
			want:      false,
		},
		{
			// Emptying the JSON short name renames the types of
			// application/json; it is JSON all the same.
			name:      "application/json under another short name",
			mapping:   map[string][]string{"JSON": {}, "Json": {`^application/json$`}},
			mediaType: "application/json",
			want:      true,
		},
		{
			name:      "+json suffix under another short name",
			mapping:   map[string][]string{"V1": {`^application/vnd\.mycompany\.v1\+json$`}},
			mediaType: "application/vnd.mycompany.v1+json",
			want:      true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resetGlobalState(t)
			tags, err := compileContentTypeNameTags(tt.mapping)
			require.NoError(t, err)
			globalState.contentTypeNameTags = tags

			assert.Equal(t, tt.want, isJSONMediaType(tt.mediaType))
		})
	}
}

// A media type cannot be listed under JSON and under a short name of its
// own: matching under two short names is an error, whichever they are.
func TestContentTypeListedUnderJSONAndAnotherShortName(t *testing.T) {
	tags, err := compileContentTypeNameTags(map[string][]string{
		"JSON":  {`^application/json$`, `^application/x-thing$`},
		"Thing": {`^application/x-thing$`},
	})
	require.NoError(t, err)

	_, err = tags.TagFor("application/x-thing")
	require.ErrorContains(t, err, "multiple short names: JSON, Thing")
}

const contentTypesCollisionResponseSpec = `
openapi: "3.0.0"
info:
  version: 1.0.0
  title: Two JSON media types on one response
paths:
  /things:
    get:
      operationId: getThing
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/Thing'
            application/x-thing:
              schema:
                $ref: '#/components/schemas/Thing'
components:
  schemas:
    Thing:
      type: object
      properties:
        name:
          type: string
`

const contentTypesCollisionBodySpec = `
openapi: "3.0.0"
info:
  version: 1.0.0
  title: Two JSON media types on one request body
paths:
  /things:
    post:
      operationId: postThing
      requestBody:
        content:
          application/json:
            schema:
              $ref: '#/components/schemas/Thing'
          application/x-thing:
            schema:
              $ref: '#/components/schemas/Thing'
      responses:
        '204':
          description: OK
components:
  schemas:
    Thing:
      type: object
      properties:
        name:
          type: string
`

// Two JSON media types of one request body or one response which have the
// same short name would be given the same type, field and method names. A
// media type listed under JSON shares that name with application/json, so
// the generator says so instead of writing code which does not compile
// (issue #2744).
func TestContentTypesJSONShortNameCollision(t *testing.T) {
	listedUnderJSON := map[string][]string{"JSON+json": {`^application/json$`, `^application/x-thing$`}}

	generate := func(t *testing.T, spec string, opts GenerateOptions, contentTypes map[string][]string) error {
		t.Helper()
		resetGlobalState(t)
		swagger, err := openapi3.NewLoader().LoadFromData([]byte(spec))
		require.NoError(t, err)
		_, err = Generate(swagger, Configuration{
			PackageName:   "api",
			Generate:      opts,
			OutputOptions: OutputOptions{ContentTypes: contentTypes},
		})
		return err
	}

	t.Run("request body", func(t *testing.T) {
		// The ...RequestBody type is declared with the models, so this
		// cannot compile whatever else is generated.
		err := generate(t, contentTypesCollisionBodySpec, GenerateOptions{Models: true}, listedUnderJSON)
		require.ErrorContains(t, err, `request body of PostThing: the JSON media types "application/json" and "application/x-thing" both have the short name "JSON"`)
		assert.ErrorContains(t, err, "give each a short name of its own in output-options.content-types")
	})

	t.Run("response, with a client", func(t *testing.T) {
		err := generate(t, contentTypesCollisionResponseSpec, GenerateOptions{Client: true, Models: true}, listedUnderJSON)
		require.ErrorContains(t, err, `response 200 of GetThing: the JSON media types "application/json" and "application/x-thing" both have the short name "JSON"`)
	})

	t.Run("response, with a strict server", func(t *testing.T) {
		err := generate(t, contentTypesCollisionResponseSpec, GenerateOptions{StdHTTPServer: true, Strict: true, Models: true}, listedUnderJSON)
		require.ErrorContains(t, err, `response 200 of GetThing: the JSON media types "application/json" and "application/x-thing" both have the short name "JSON"`)
	})

	t.Run("response, with neither", func(t *testing.T) {
		// Nothing is declared per response media type here, so there is
		// nothing to collide, and this has always compiled.
		require.NoError(t, generate(t, contentTypesCollisionResponseSpec, GenerateOptions{Models: true}, listedUnderJSON))
		require.NoError(t, generate(t, contentTypesCollisionResponseSpec, GenerateOptions{StdHTTPServer: true, Models: true}, listedUnderJSON))
	})

	t.Run("two vendored types under a short name of the user's", func(t *testing.T) {
		// Not new with the JSON short name: any two JSON media types under
		// one short name collide.
		err := generate(t, strings.ReplaceAll(contentTypesCollisionBodySpec, "application/x-thing", "application/problem+json"),
			GenerateOptions{Models: true},
			map[string][]string{"JSON": {`^application/json$`, `^application/problem\+json$`}})
		require.ErrorContains(t, err, `"application/json" and "application/problem+json" both have the short name "JSON"`)
	})

	t.Run("without the mapping", func(t *testing.T) {
		// application/x-thing is not JSON then, and is passed along as it is.
		for _, spec := range []string{contentTypesCollisionBodySpec, contentTypesCollisionResponseSpec} {
			require.NoError(t, generate(t, spec, GenerateOptions{StdHTTPServer: true, Strict: true, Client: true, Models: true}, nil))
		}
	})

	t.Run("under JSON without the marker", func(t *testing.T) {
		// The short name alone does not make application/x-thing JSON, so a
		// client has one typed field for this response, as it always had.
		require.NoError(t, generate(t, contentTypesCollisionResponseSpec, GenerateOptions{Client: true, Models: true},
			map[string][]string{"JSON": {`^application/json$`, `^application/x-thing$`}}))
	})
}

// A key of the mapping is a short name, or a short name and the +json marker,
// which says that its media types are JSON. The marker is no part of the
// short name.
func TestContentTypesJSONMarker(t *testing.T) {
	t.Run("the short name is the key without the marker", func(t *testing.T) {
		tags, err := compileContentTypeNameTags(map[string][]string{"Thing+json": {`^application/x-thing$`}})
		require.NoError(t, err)

		tag, err := tags.TagFor("application/x-thing")
		require.NoError(t, err)
		assert.Equal(t, "Thing", tag)
		assert.True(t, tags.IsJSON("application/x-thing"))
	})

	t.Run("a key with the marker replaces the default of that short name", func(t *testing.T) {
		tags, err := compileContentTypeNameTags(map[string][]string{"JSON+json": {`^application/x-thing$`}})
		require.NoError(t, err)

		tag, err := tags.TagFor("application/x-thing")
		require.NoError(t, err)
		assert.Equal(t, "JSON", tag)

		// The default pattern of JSON went with the entry it replaced.
		tag, err = tags.TagFor("application/json")
		require.NoError(t, err)
		assert.Empty(t, tag)
	})

	t.Run("one short name, with and without the marker", func(t *testing.T) {
		_, err := compileContentTypeNameTags(map[string][]string{
			"Thing":      {`^application/x-thing$`},
			"Thing+json": {`^application/x-other$`},
		})
		require.ErrorContains(t, err, `content-types keys "Thing" and "Thing+json" are both the short name "Thing"`)
	})

	for _, key := range []string{"Thing+yaml", "Thing+JSON", "+json", "Thing+json+json", "Thing +json"} {
		t.Run("not a key: "+key, func(t *testing.T) {
			_, err := compileContentTypeNameTags(map[string][]string{key: {`^application/x-thing$`}})
			require.ErrorContains(t, err, "is not usable in Go type names")
			assert.ErrorContains(t, err, `its key may end in "+json"`)
		})
	}
}

// With a short name of its own, a media type which is JSON by the +json
// marker can be used next to application/json on one request body and on one
// response: nothing is declared twice.
func TestContentTypesJSONMarkerNextToApplicationJSON(t *testing.T) {
	for _, spec := range []string{contentTypesCollisionBodySpec, contentTypesCollisionResponseSpec} {
		resetGlobalState(t)
		swagger, err := openapi3.NewLoader().LoadFromData([]byte(spec))
		require.NoError(t, err)

		code, err := Generate(swagger, contentTypesTestConfiguration(map[string][]string{
			"XThing+json": {`^application/x-thing$`},
		}))
		require.NoError(t, err)
		_, err = format.Source([]byte(code))
		require.NoError(t, err)

		if spec == contentTypesCollisionBodySpec {
			assert.Contains(t, code, "type PostThingJSONRequestBody = Thing")
			assert.Contains(t, code, "type PostThingXThingRequestBody = Thing")
			assert.Contains(t, code, "XThingBody *PostThingXThingRequestBody")
		} else {
			assert.Contains(t, code, "JSON200 *Thing")
			assert.Contains(t, code, "XThing200 *Thing")
			assert.Contains(t, code, "type GetThing200XThingResponse Thing")
		}
	}
}

// A client finds the response of a media type which the configuration
// declares as JSON by its media type, and that of application/json by "json"
// in the Content-Type, as when it is alone. The first comes first, or a
// declared media type with "json" in its name, here text/json, would be
// taken for application/json.
func TestContentTypesJSONMarkerResponseCases(t *testing.T) {
	resetGlobalState(t)
	spec := strings.ReplaceAll(contentTypesCollisionResponseSpec, "application/x-thing", "text/json")
	swagger, err := openapi3.NewLoader().LoadFromData([]byte(spec))
	require.NoError(t, err)

	code, err := Generate(swagger, contentTypesTestConfiguration(map[string][]string{
		"TextJSON+json": {`^text/json$`},
	}))
	require.NoError(t, err)

	byMediaType := strings.Index(code, `strings.EqualFold(strings.TrimSpace(strings.SplitN(rsp.Header.Get("Content-Type"), ";", 2)[0]), "text/json") && rsp.StatusCode == 200`)
	byJSON := strings.Index(code, `strings.Contains(rsp.Header.Get("Content-Type"), "json") && rsp.StatusCode == 200`)
	require.NotEqual(t, -1, byMediaType, "text/json is found by its media type")
	require.NotEqual(t, -1, byJSON, `application/json is found by "json"`)
	assert.Less(t, byMediaType, byJSON)
	assert.NotContains(t, code, `rsp.Header.Get("Content-Type") == "application/json"`)
}
