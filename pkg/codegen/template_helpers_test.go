package codegen

import (
	"bytes"
	"testing"
	"text/template"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIsCustomHTTPMethod(t *testing.T) {
	for _, m := range []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "CONNECT", "OPTIONS", "TRACE"} {
		assert.False(t, isCustomHTTPMethod(m), m)
	}
	// OpenAPI 3.2's fixed `query` field and additionalOperations keys.
	for _, m := range []string{"QUERY", "PURGE", "LINK", "get"} {
		assert.True(t, isCustomHTTPMethod(m), m)
	}
}

func TestHasPrefixHasSuffixTemplateFuncs(t *testing.T) {
	tmpl := template.Must(template.New("t").Funcs(TemplateFunctions).Parse(
		`{{ if hasPrefix . "Get" }}p{{ end }}{{ if hasSuffix . "Response" }}s{{ end }}`))

	for in, want := range map[string]string{
		"GetPetResponse": "ps",
		"GetPet":         "p",
		"PetResponse":    "s",
		"Pet":            "",
	} {
		var buf bytes.Buffer
		require.NoError(t, tmpl.Execute(&buf, in))
		assert.Equal(t, want, buf.String(), in)
	}
}

func responseWithHeaders(statusCode string, withHeaders bool) ResponseDefinition {
	response := ResponseDefinition{StatusCode: statusCode}
	if withHeaders {
		response.Headers = []ResponseHeaderDefinition{{GoName: "H"}}
	}
	return response
}

func responseStatusCodes(responses []ResponseDefinition) []string {
	codes := make([]string, len(responses))
	for i, response := range responses {
		codes[i] = response.StatusCode
	}
	return codes
}

func TestResponsesForHeaderSwitch(t *testing.T) {
	tests := []struct {
		name      string
		responses []ResponseDefinition
		want      []string
	}{
		{
			name: "headerless 202 beside a default with headers",
			responses: []ResponseDefinition{
				responseWithHeaders("202", false),
				responseWithHeaders("default", true),
			},
			want: []string{"202", "default"},
		},
		{
			name: "headerless 202 beside a 2XX with headers",
			responses: []ResponseDefinition{
				responseWithHeaders("202", false),
				responseWithHeaders("2XX", true),
			},
			want: []string{"202", "2XX"},
		},
		{
			name: "headerless 202 and 2XX beside a default with headers",
			responses: []ResponseDefinition{
				responseWithHeaders("default", true),
				responseWithHeaders("2XX", false),
				responseWithHeaders("202", false),
			},
			want: []string{"202", "2XX", "default"},
		},
		{
			name: "most specific first, whatever order they are declared in",
			responses: []ResponseDefinition{
				responseWithHeaders("default", true),
				responseWithHeaders("2XX", true),
				responseWithHeaders("404", true),
				responseWithHeaders("202", true),
			},
			want: []string{"202", "2XX", "404", "default"},
		},
		{
			name: "headerless 400 beside a 200 with headers",
			responses: []ResponseDefinition{
				responseWithHeaders("200", true),
				responseWithHeaders("400", false),
			},
			want: []string{"200", "400"},
		},
		{
			name: "headerless default is left out",
			responses: []ResponseDefinition{
				responseWithHeaders("200", true),
				responseWithHeaders("default", false),
			},
			want: []string{"200"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := responsesForHeaderSwitch(tt.responses)
			assert.Equal(t, tt.want, responseStatusCodes(got))
		})
	}
}

func TestServerTypeName(t *testing.T) {
	prev := globalState.options.OutputOptions
	t.Cleanup(func() { globalState.options.OutputOptions = prev })

	globalState.options.OutputOptions.ServerNamePrefix = ""
	globalState.options.OutputOptions.ServerNameSuffix = ""
	assert.Equal(t, "StrictServerInterface", serverTypeName("StrictServerInterface"))

	globalState.options.OutputOptions.ServerNamePrefix = "Users"
	globalState.options.OutputOptions.ServerNameSuffix = "V2"
	assert.Equal(t, "UsersStrictServerInterfaceV2", serverTypeName("StrictServerInterface"))
}

func TestCustomHTTPMethods(t *testing.T) {
	// Standard-only specs yield nil so templates gated on the result emit
	// nothing and existing generated code stays byte-identical.
	assert.Nil(t, customHTTPMethods([]OperationDefinition{{Method: "GET"}, {Method: "POST"}}))

	got := customHTTPMethods([]OperationDefinition{
		{Method: "QUERY"},
		{Method: "GET"},
		{Method: "PURGE"},
		{Method: "QUERY"},
	})
	assert.Equal(t, []string{"PURGE", "QUERY"}, got)
}
