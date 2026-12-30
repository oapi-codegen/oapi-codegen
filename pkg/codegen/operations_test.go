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
	"go/format"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"text/template"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIsJson(t *testing.T) {
	type test struct {
		name       string
		mediaTypes []string
		want       bool
	}

	suite := []test{
		{
			name:       "When no MediaType, returns false",
			mediaTypes: []string{},
			want:       false,
		},
		{
			name:       "When not a JSON MediaType, returns false",
			mediaTypes: []string{"application/pdf"},
			want:       false,
		},
		{
			name:       "When more than one MediaTypes, returns false",
			mediaTypes: []string{"application/pdf", "application/json"},
			want:       false,
		},
		{
			name:       "When MediaType ends with json, but isn't JSON, returns false",
			mediaTypes: []string{"application/notjson"},
			want:       false,
		},
		{
			name:       "When MediaType is application/json, returns true",
			mediaTypes: []string{"application/json"},
			want:       true,
		},
		{
			name:       "When MediaType is application/json-patch+json, returns true",
			mediaTypes: []string{"application/json-patch+json"},
			want:       true,
		},
		{
			name:       "When MediaType is application/vnd.api+json, returns true",
			mediaTypes: []string{"application/vnd.api+json"},
			want:       true,
		},
	}
	for _, test := range suite {
		t.Run(test.name, func(t *testing.T) {
			pd := ParameterDefinition{
				Spec: &openapi3.Parameter{
					Content: make(map[string]*openapi3.MediaType),
				},
			}
			for _, mediaType := range test.mediaTypes {
				pd.Spec.Content[mediaType] = nil
			}

			got := pd.IsJson()

			if got != test.want {
				t.Fatalf("IsJson validation failed. Want [%v] Got [%v]", test.want, got)
			}

		})
	}
}

func TestGenerateDefaultOperationID(t *testing.T) {
	type test struct {
		op      string
		path    string
		want    string
		wantErr bool
	}

	suite := []test{
		{
			op:      http.MethodGet,
			path:    "/v1/foo/bar",
			want:    "GetV1FooBar",
			wantErr: false,
		},
		{
			op:      http.MethodGet,
			path:    "/v1/foo/bar/",
			want:    "GetV1FooBar",
			wantErr: false,
		},
		{
			op:      http.MethodPost,
			path:    "/v1",
			want:    "PostV1",
			wantErr: false,
		},
		{
			op:      http.MethodPost,
			path:    "v1",
			want:    "PostV1",
			wantErr: false,
		},
		{
			path:    "v1",
			want:    "",
			wantErr: true,
		},
		{
			path:    "",
			want:    "PostV1",
			wantErr: true,
		},
	}

	for _, test := range suite {
		got, err := generateDefaultOperationID(test.op, test.path)
		if err != nil {
			if !test.wantErr {
				t.Fatalf("did not expected error but got %v", err)
			}
		}

		if test.wantErr {
			return
		}
		if got != test.want {
			t.Fatalf("Operation ID generation error. Want [%v] Got [%v]", test.want, got)
		}
	}
}

func TestSummaryAsComment(t *testing.T) {
	tests := []struct {
		name    string
		summary string
		prefix  string
		want    string
	}{
		{
			name:    "empty summary returns empty string",
			summary: "",
			prefix:  "GetFoo",
			want:    "",
		},
		{
			name:    "single line summary with prefix",
			summary: "Get a foo",
			prefix:  "GetFoo",
			want:    "// GetFoo Get a foo",
		},
		{
			name:    "single line summary with empty prefix",
			summary: "Get a foo",
			prefix:  "",
			want:    "// Get a foo",
		},
		{
			name:    "multiline summary with prefix only prefixes first line",
			summary: "Get a foo\nReturns the foo resource",
			prefix:  "GetFoo",
			want:    "// GetFoo Get a foo\n// Returns the foo resource",
		},
		{
			name:    "trailing newline is trimmed",
			summary: "Get a foo\n\r",
			prefix:  "GetFoo",
			want:    "// GetFoo Get a foo",
		},
		{
			name:    "CRLF line endings are treated as newlines",
			summary: "Get a foo\r\nReturns the foo resource",
			prefix:  "GetFoo",
			want:    "// GetFoo Get a foo\n// Returns the foo resource",
		},
		{
			name:    "bare CR is treated as a newline, not left in output",
			summary: "Get a foo\rReturns the foo resource",
			prefix:  "GetFoo",
			want:    "// GetFoo Get a foo\n// Returns the foo resource",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			op := OperationDefinition{Summary: tt.summary}
			got := op.SummaryAsComment(tt.prefix)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestDeprecationComment(t *testing.T) {
	tests := []struct {
		name string
		op   *OperationDefinition
		want string
	}{
		{
			name: "nil spec returns empty string",
			op:   &OperationDefinition{Spec: nil},
			want: "",
		},
		{
			name: "non-deprecated operation returns empty string",
			op: &OperationDefinition{
				Spec: &openapi3.Operation{Deprecated: false},
			},
			want: "",
		},
		{
			name: "deprecated operation without x-deprecated-reason uses default message",
			op: &OperationDefinition{
				Spec: &openapi3.Operation{Deprecated: true},
			},
			want: "// Deprecated: this operation has been marked as deprecated upstream, but no `x-deprecated-reason` was set",
		},
		{
			name: "deprecated operation with x-deprecated-reason uses the reason",
			op: &OperationDefinition{
				Spec: &openapi3.Operation{
					Deprecated: true,
					Extensions: map[string]any{
						"x-deprecated-reason": "Use /v2/foo instead.",
					},
				},
			},
			want: "// Deprecated: Use /v2/foo instead.",
		},
		{
			name: "deprecated operation with non-string x-deprecated-reason falls back to default message",
			op: &OperationDefinition{
				Spec: &openapi3.Operation{
					Deprecated: true,
					Extensions: map[string]any{
						"x-deprecated-reason": 42,
					},
				},
			},
			want: "// Deprecated: this operation has been marked as deprecated upstream, but no `x-deprecated-reason` was set",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, tt.op.DeprecationComment())
		})
	}
}

func TestOperationDefinition_GenerateFunctionComment(t *testing.T) {
	opWithBody := func(summary string) OperationDefinition {
		return OperationDefinition{
			OperationId: "GetFoo",
			Method:      "GET",
			Path:        "/foo",
			Summary:     summary,
			Spec: &openapi3.Operation{
				RequestBody: &openapi3.RequestBodyRef{},
			},
		}
	}
	opWithoutBody := func(summary string) OperationDefinition {
		return OperationDefinition{
			OperationId: "GetFoo",
			Method:      "GET",
			Path:        "/foo",
			Summary:     summary,
			Spec:        &openapi3.Operation{},
		}
	}
	opWithDescription := func(summary, description string) OperationDefinition {
		return OperationDefinition{
			OperationId: "GetFoo",
			Method:      "GET",
			Path:        "/foo",
			Summary:     summary,
			Spec:        &openapi3.Operation{Description: description},
		}
	}
	opWithBodyAndDescription := func(summary, description string) OperationDefinition {
		return OperationDefinition{
			OperationId: "GetFoo",
			Method:      "GET",
			Path:        "/foo",
			Summary:     summary,
			Spec: &openapi3.Operation{
				Description: description,
				RequestBody: &openapi3.RequestBodyRef{},
			},
		}
	}

	tests := []struct {
		name                    string
		op                      OperationDefinition
		originalFunctionName    string
		functionSuffix          string
		isFunctionWithResponses bool
		want                    string
	}{
		{
			name:                    "no summary, no body, not with responses",
			op:                      opWithoutBody(""),
			originalFunctionName:    "GetFoo",
			functionSuffix:          "",
			isFunctionWithResponses: false,
			want:                    "// GetFoo performs a GET /foo (the `GetFoo` operationId) request.",
		},
		{
			name:                    "no summary, no body, with responses",
			op:                      opWithoutBody(""),
			originalFunctionName:    "GetFoo",
			functionSuffix:          "WithResponse",
			isFunctionWithResponses: true,
			want: "// GetFooWithResponse performs a GET /foo (the `GetFoo` operationId) request.\n" +
				"//\n" +
				"// Returns a wrapper object for the known response body format(s).",
		},
		{
			name:                    "no summary, has body, not with responses",
			op:                      opWithBody(""),
			originalFunctionName:    "GetFoo",
			functionSuffix:          "",
			isFunctionWithResponses: false,
			want: "// GetFoo performs a GET /foo (the `GetFoo` operationId) request,\n" +
				"// with any type of body and a specified content type.",
		},
		{
			name:                    "no summary, has body, with responses",
			op:                      opWithBody(""),
			originalFunctionName:    "GetFoo",
			functionSuffix:          "WithResponse",
			isFunctionWithResponses: true,
			want: "// GetFooWithResponse performs a GET /foo (the `GetFoo` operationId) request,\n" +
				"// with any type of body and a specified content type.\n" +
				"//\n" +
				"// Returns a wrapper object for the known response body format(s).",
		},
		{
			name:                    "has summary, no body, not with responses",
			op:                      opWithoutBody("Get a foo"),
			originalFunctionName:    "GetFoo",
			functionSuffix:          "",
			isFunctionWithResponses: false,
			want: "// GetFoo Get a foo\n" +
				"//\n" +
				"// Corresponds with GET /foo (the `GetFoo` operationId).",
		},
		{
			name:                    "has summary, no body, with responses",
			op:                      opWithoutBody("Get a foo"),
			originalFunctionName:    "GetFoo",
			functionSuffix:          "WithResponse",
			isFunctionWithResponses: true,
			want: "// GetFooWithResponse Get a foo\n" +
				"//\n" +
				"// Returns a wrapper object for the known response body format(s).\n" +
				"//\n" +
				"// Corresponds with GET /foo (the `GetFoo` operationId).",
		},
		{
			name:                    "has summary, has body, not with responses",
			op:                      opWithBody("Get a foo"),
			originalFunctionName:    "GetFoo",
			functionSuffix:          "",
			isFunctionWithResponses: false,
			want: "// GetFoo Get a foo\n" +
				"//\n" +
				"// Takes any type of body and a specified content type.\n" +
				"//\n" +
				"// Corresponds with GET /foo (the `GetFoo` operationId).",
		},
		{
			name:                    "has summary, has body, with responses",
			op:                      opWithBody("Get a foo"),
			originalFunctionName:    "GetFoo",
			functionSuffix:          "WithResponse",
			isFunctionWithResponses: true,
			want: "// GetFooWithResponse Get a foo\n" +
				"//\n" +
				"// Takes any type of body and a specified content type, and returns a wrapper object for the known response body format(s).\n" +
				"//\n" +
				"// Corresponds with GET /foo (the `GetFoo` operationId).",
		},
		{
			name:                    "no summary, description, no body, not with responses",
			op:                      opWithDescription("", "Detailed description."),
			originalFunctionName:    "GetFoo",
			functionSuffix:          "",
			isFunctionWithResponses: false,
			want: "// GetFoo performs a GET /foo (the `GetFoo` operationId) request.\n" +
				"//\n" +
				"// Detailed description.",
		},
		{
			name:                    "no summary, description, no body, with responses",
			op:                      opWithDescription("", "Detailed description."),
			originalFunctionName:    "GetFoo",
			functionSuffix:          "WithResponse",
			isFunctionWithResponses: true,
			want: "// GetFooWithResponse performs a GET /foo (the `GetFoo` operationId) request.\n" +
				"//\n" +
				"// Detailed description.\n" +
				"//\n" +
				"// Returns a wrapper object for the known response body format(s).",
		},
		{
			name:                    "no summary, description, has body, not with responses",
			op:                      opWithBodyAndDescription("", "Detailed description."),
			originalFunctionName:    "GetFoo",
			functionSuffix:          "",
			isFunctionWithResponses: false,
			want: "// GetFoo performs a GET /foo (the `GetFoo` operationId) request,\n" +
				"// with any type of body and a specified content type.\n" +
				"//\n" +
				"// Detailed description.",
		},
		{
			name:                    "has summary, description, no body, not with responses",
			op:                      opWithDescription("Get a foo", "Detailed description."),
			originalFunctionName:    "GetFoo",
			functionSuffix:          "",
			isFunctionWithResponses: false,
			want: "// GetFoo Get a foo\n" +
				"//\n" +
				"// Detailed description.\n" +
				"//\n" +
				"// Corresponds with GET /foo (the `GetFoo` operationId).",
		},
		{
			name:                    "has summary, description, no body, with responses",
			op:                      opWithDescription("Get a foo", "Detailed description."),
			originalFunctionName:    "GetFoo",
			functionSuffix:          "WithResponse",
			isFunctionWithResponses: true,
			want: "// GetFooWithResponse Get a foo\n" +
				"//\n" +
				"// Detailed description.\n" +
				"//\n" +
				"// Returns a wrapper object for the known response body format(s).\n" +
				"//\n" +
				"// Corresponds with GET /foo (the `GetFoo` operationId).",
		},
		{
			name:                    "has summary, description, has body, with responses",
			op:                      opWithBodyAndDescription("Get a foo", "Detailed description."),
			originalFunctionName:    "GetFoo",
			functionSuffix:          "WithResponse",
			isFunctionWithResponses: true,
			want: "// GetFooWithResponse Get a foo\n" +
				"//\n" +
				"// Detailed description.\n" +
				"//\n" +
				"// Takes any type of body and a specified content type, and returns a wrapper object for the known response body format(s).\n" +
				"//\n" +
				"// Corresponds with GET /foo (the `GetFoo` operationId).",
		},
		{
			name:                    "no summary, description, has body, with responses",
			op:                      opWithBodyAndDescription("", "Detailed description."),
			originalFunctionName:    "GetFoo",
			functionSuffix:          "WithResponse",
			isFunctionWithResponses: true,
			want: "// GetFooWithResponse performs a GET /foo (the `GetFoo` operationId) request,\n" +
				"// with any type of body and a specified content type.\n" +
				"//\n" +
				"// Detailed description.\n" +
				"//\n" +
				"// Returns a wrapper object for the known response body format(s).",
		},
		{
			name:                    "has summary, description, has body, not with responses",
			op:                      opWithBodyAndDescription("Get a foo", "Detailed description."),
			originalFunctionName:    "GetFoo",
			functionSuffix:          "",
			isFunctionWithResponses: false,
			want: "// GetFoo Get a foo\n" +
				"//\n" +
				"// Detailed description.\n" +
				"//\n" +
				"// Takes any type of body and a specified content type.\n" +
				"//\n" +
				"// Corresponds with GET /foo (the `GetFoo` operationId).",
		},
		{
			name:                    "multiline description is rendered correctly",
			op:                      opWithDescription("Get a foo", "Line one.\nLine two."),
			originalFunctionName:    "GetFoo",
			functionSuffix:          "",
			isFunctionWithResponses: false,
			want: "// GetFoo Get a foo\n" +
				"//\n" +
				"// Line one.\n" +
				"// Line two.\n" +
				"//\n" +
				"// Corresponds with GET /foo (the `GetFoo` operationId).",
		},
		{
			name: "multiline summary strips embedded newlines in individual parts",
			op: OperationDefinition{
				OperationId: "GetFoo",
				Method:      "GET",
				Path:        "/foo",
				Summary:     "Line one\nLine two",
				Spec:        &openapi3.Operation{},
			},
			originalFunctionName:    "GetFoo",
			functionSuffix:          "",
			isFunctionWithResponses: false,
			want: "// GetFoo Line one\n" +
				"// Line two\n" +
				"//\n" +
				"// Corresponds with GET /foo (the `GetFoo` operationId).",
		},
		{
			name:                    "CRLF in summary does not inject code",
			op:                      opWithoutBody("Get a foo\r\nLine two"),
			originalFunctionName:    "GetFoo",
			functionSuffix:          "",
			isFunctionWithResponses: false,
			want: "// GetFoo Get a foo\n" +
				"// Line two\n" +
				"//\n" +
				"// Corresponds with GET /foo (the `GetFoo` operationId).",
		},
		{
			name:                    "bare CR in summary does not inject code",
			op:                      opWithoutBody("Get a foo\rLine two"),
			originalFunctionName:    "GetFoo",
			functionSuffix:          "",
			isFunctionWithResponses: false,
			want: "// GetFoo Get a foo\n" +
				"// Line two\n" +
				"//\n" +
				"// Corresponds with GET /foo (the `GetFoo` operationId).",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.op.GenerateFunctionComment(tt.originalFunctionName, tt.functionSuffix, tt.isFunctionWithResponses)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestRequestBodyDefinition_GenerateFunctionComment(t *testing.T) {
	parentWithSummary := OperationDefinition{
		OperationId: "CreateFoo",
		Method:      "POST",
		Path:        "/foo",
		Summary:     "Create a foo",
		Spec:        &openapi3.Operation{},
	}
	parentNoSummary := OperationDefinition{
		OperationId: "CreateFoo",
		Method:      "POST",
		Path:        "/foo",
		Spec:        &openapi3.Operation{},
	}
	parentWithSummaryAndDescription := OperationDefinition{
		OperationId: "CreateFoo",
		Method:      "POST",
		Path:        "/foo",
		Summary:     "Create a foo",
		Spec:        &openapi3.Operation{Description: "Detailed description."},
	}
	parentNoSummaryWithDescription := OperationDefinition{
		OperationId: "CreateFoo",
		Method:      "POST",
		Path:        "/foo",
		Spec:        &openapi3.Operation{Description: "Detailed description."},
	}
	body := RequestBodyDefinition{
		ContentType: "application/json",
	}

	tests := []struct {
		name                    string
		body                    RequestBodyDefinition
		originalFunctionName    string
		parent                  OperationDefinition
		functionSuffix          string
		isFunctionWithResponses bool
		want                    string
	}{
		{
			name:                    "no summary, not with responses",
			body:                    body,
			parent:                  parentNoSummary,
			originalFunctionName:    "CreateFoo",
			functionSuffix:          "WithJSONBody",
			isFunctionWithResponses: false,
			want: "// CreateFooWithJSONBody performs a POST /foo (the `CreateFoo` operationId) request.\n" +
				"// Takes a body of the `application/json` content type.",
		},
		{
			name:                    "no summary, with responses",
			body:                    body,
			parent:                  parentNoSummary,
			originalFunctionName:    "CreateFoo",
			functionSuffix:          "WithJSONBodyWithResponse",
			isFunctionWithResponses: true,
			want: "// CreateFooWithJSONBodyWithResponse performs a POST /foo (the `CreateFoo` operationId) request.\n" +
				"// Takes a body of the `application/json` content type, and returns a wrapper object for the known response body format(s).",
		},
		{
			name:                    "has summary, not with responses",
			body:                    body,
			parent:                  parentWithSummary,
			originalFunctionName:    "CreateFoo",
			functionSuffix:          "WithJSONBody",
			isFunctionWithResponses: false,
			want: "// CreateFooWithJSONBody Create a foo\n" +
				"//\n" +
				"// Takes a body of the `application/json` content type.\n" +
				"//\n" +
				"// Corresponds with POST /foo (the `CreateFoo` operationId).",
		},
		{
			name:                    "has summary, with responses",
			body:                    body,
			parent:                  parentWithSummary,
			originalFunctionName:    "CreateFoo",
			functionSuffix:          "WithJSONBodyWithResponse",
			isFunctionWithResponses: true,
			want: "// CreateFooWithJSONBodyWithResponse Create a foo\n" +
				"//\n" +
				"// Takes a body of the `application/json` content type, and returns a wrapper object for the known response body format(s).\n" +
				"//\n" +
				"// Corresponds with POST /foo (the `CreateFoo` operationId).",
		},
		{
			name:                    "no summary, description, not with responses",
			body:                    body,
			parent:                  parentNoSummaryWithDescription,
			originalFunctionName:    "CreateFoo",
			functionSuffix:          "WithJSONBody",
			isFunctionWithResponses: false,
			want: "// CreateFooWithJSONBody performs a POST /foo (the `CreateFoo` operationId) request.\n" +
				"// Takes a body of the `application/json` content type.\n" +
				"//\n" +
				"// Detailed description.",
		},
		{
			name:                    "no summary, description, with responses",
			body:                    body,
			parent:                  parentNoSummaryWithDescription,
			originalFunctionName:    "CreateFoo",
			functionSuffix:          "WithJSONBodyWithResponse",
			isFunctionWithResponses: true,
			want: "// CreateFooWithJSONBodyWithResponse performs a POST /foo (the `CreateFoo` operationId) request.\n" +
				"// Takes a body of the `application/json` content type, and returns a wrapper object for the known response body format(s).\n" +
				"//\n" +
				"// Detailed description.",
		},
		{
			name:                    "has summary, description, not with responses",
			body:                    body,
			parent:                  parentWithSummaryAndDescription,
			originalFunctionName:    "CreateFoo",
			functionSuffix:          "WithJSONBody",
			isFunctionWithResponses: false,
			want: "// CreateFooWithJSONBody Create a foo\n" +
				"//\n" +
				"// Detailed description.\n" +
				"//\n" +
				"// Takes a body of the `application/json` content type.\n" +
				"//\n" +
				"// Corresponds with POST /foo (the `CreateFoo` operationId).",
		},
		{
			name:                    "has summary, description, with responses",
			body:                    body,
			parent:                  parentWithSummaryAndDescription,
			originalFunctionName:    "CreateFoo",
			functionSuffix:          "WithJSONBodyWithResponse",
			isFunctionWithResponses: true,
			want: "// CreateFooWithJSONBodyWithResponse Create a foo\n" +
				"//\n" +
				"// Detailed description.\n" +
				"//\n" +
				"// Takes a body of the `application/json` content type, and returns a wrapper object for the known response body format(s).\n" +
				"//\n" +
				"// Corresponds with POST /foo (the `CreateFoo` operationId).",
		},
		{
			name: "CRLF in parent summary does not inject code",
			body: body,
			parent: OperationDefinition{
				OperationId: "CreateFoo",
				Method:      "POST",
				Path:        "/foo",
				Summary:     "Create a foo\r\nLine two",
				Spec:        &openapi3.Operation{},
			},
			originalFunctionName:    "CreateFoo",
			functionSuffix:          "WithJSONBody",
			isFunctionWithResponses: false,
			want: "// CreateFooWithJSONBody Create a foo\n" +
				"// Line two\n" +
				"//\n" +
				"// Takes a body of the `application/json` content type.\n" +
				"//\n" +
				"// Corresponds with POST /foo (the `CreateFoo` operationId).",
		},
		{
			name: "bare CR in parent summary does not inject code",
			body: body,
			parent: OperationDefinition{
				OperationId: "CreateFoo",
				Method:      "POST",
				Path:        "/foo",
				Summary:     "Create a foo\rLine two",
				Spec:        &openapi3.Operation{},
			},
			originalFunctionName:    "CreateFoo",
			functionSuffix:          "WithJSONBody",
			isFunctionWithResponses: false,
			want: "// CreateFooWithJSONBody Create a foo\n" +
				"// Line two\n" +
				"//\n" +
				"// Takes a body of the `application/json` content type.\n" +
				"//\n" +
				"// Corresponds with POST /foo (the `CreateFoo` operationId).",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.body.GenerateFunctionComment(tt.originalFunctionName, tt.parent, tt.functionSuffix, tt.isFunctionWithResponses)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestJsonTag(t *testing.T) {
	t.Run("required param with no extra tags", func(t *testing.T) {
		pd := ParameterDefinition{
			SpecName: "foo",
			Required: true,
			Spec:     &openapi3.Parameter{},
		}
		assert.Equal(t, "`json:\"foo\"`", pd.JsonTag())
	})

	t.Run("optional param with no extra tags", func(t *testing.T) {
		pd := ParameterDefinition{
			SpecName: "foo",
			Required: false,
			Spec:     &openapi3.Parameter{},
		}
		assert.Equal(t, "`json:\"foo,omitempty\"`", pd.JsonTag())
	})

	t.Run("extra tags at parameter level", func(t *testing.T) {
		pd := ParameterDefinition{
			SpecName: "foo",
			Required: true,
			Spec: &openapi3.Parameter{
				Extensions: map[string]any{
					"x-oapi-codegen-extra-tags": map[string]any{
						"validate": "required",
						"db":       "foo_col",
					},
				},
			},
		}
		assert.Equal(t, "`db:\"foo_col\" json:\"foo\" validate:\"required\"`", pd.JsonTag())
	})

	t.Run("extra tags at schema level", func(t *testing.T) {
		pd := ParameterDefinition{
			SpecName: "foo",
			Required: true,
			Spec: &openapi3.Parameter{
				Schema: &openapi3.SchemaRef{
					Value: &openapi3.Schema{
						Extensions: map[string]any{
							"x-oapi-codegen-extra-tags": map[string]any{
								"validate": "required",
							},
						},
					},
				},
			},
		}
		assert.Equal(t, "`json:\"foo\" validate:\"required\"`", pd.JsonTag())
	})

	t.Run("parameter level takes precedence over schema level", func(t *testing.T) {
		pd := ParameterDefinition{
			SpecName: "foo",
			Required: true,
			Spec: &openapi3.Parameter{
				Extensions: map[string]any{
					"x-oapi-codegen-extra-tags": map[string]any{
						"validate": "param-level",
					},
				},
				Schema: &openapi3.SchemaRef{
					Value: &openapi3.Schema{
						Extensions: map[string]any{
							"x-oapi-codegen-extra-tags": map[string]any{
								"validate": "schema-level",
								"db":       "foo_col",
							},
						},
					},
				},
			},
		}
		// Parameter-level "validate" wins, schema-level "db" is kept
		assert.Equal(t, "`db:\"foo_col\" json:\"foo\" validate:\"param-level\"`", pd.JsonTag())
	})
}

// TestGenerateFunctionComment_GofmtHeading tests that a description emitted as
// a standalone one-line paragraph with no terminal punctuation causes gofmt
// (Go ≥ 1.19) to promote it to an old-style heading ("// # <text>").  This
// applies both when summary == description (fix #1: drop the duplicate) and
// when they differ but the description still looks like a heading (fix #2:
// append a period).  These tests pin the current broken behaviour so we can
// verify both fixes eliminate the "// # " lines.
func TestGenerateFunctionComment_GofmtHeading(t *testing.T) {
	tests := []struct {
		name    string
		comment string
	}{
		{
			name: "OperationDefinition: summary equals description",
			comment: func() string {
				op := OperationDefinition{
					OperationId: "ValidatePets",
					Method:      "POST",
					Path:        "/pets:validate",
					Summary:     "Validate pets",
					Spec:        &openapi3.Operation{Description: "Validate pets"},
				}
				return op.GenerateFunctionComment("ValidatePets", "", false)
			}(),
		},
		{
			name: "RequestBodyDefinition: summary equals description",
			comment: func() string {
				parent := OperationDefinition{
					OperationId: "ValidatePets",
					Method:      "POST",
					Path:        "/pets:validate",
					Summary:     "Validate pets",
					Spec:        &openapi3.Operation{Description: "Validate pets"},
				}
				body := RequestBodyDefinition{ContentType: "application/json"}
				return body.GenerateFunctionComment("ValidatePets", parent, "WithJSONBody", false)
			}(),
		},
		{
			name: "OperationDefinition: description differs from summary but still looks like a heading",
			comment: func() string {
				op := OperationDefinition{
					OperationId: "ValidatePets",
					Method:      "POST",
					Path:        "/pets:validate",
					Summary:     "Validate pets",
					Spec:        &openapi3.Operation{Description: "Validates all pets in the store"},
				}
				return op.GenerateFunctionComment("ValidatePets", "", false)
			}(),
		},
		{
			name: "RequestBodyDefinition: description differs from summary but still looks like a heading",
			comment: func() string {
				parent := OperationDefinition{
					OperationId: "ValidatePets",
					Method:      "POST",
					Path:        "/pets:validate",
					Summary:     "Validate pets",
					Spec:        &openapi3.Operation{Description: "Validates all pets in the store"},
				}
				body := RequestBodyDefinition{ContentType: "application/json"}
				return body.GenerateFunctionComment("ValidatePets", parent, "WithJSONBody", false)
			}(),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Wrap the comment in a minimal valid Go source file so that
			// go/format treats it as a doc comment on a top-level declaration,
			// which is where gofmt's old-style heading promotion fires.
			src := "package p\n\n" + tt.comment + "\nfunc F() {}\n"
			formatted, err := format.Source([]byte(src))
			require.NoError(t, err)
			assert.NotContains(t, string(formatted), "// #",
				"gofmt must not promote any description paragraph to a heading")
		})
	}
}

func TestNewInitiatorTemplateDataRejectsPathParams(t *testing.T) {
	_, err := NewInitiatorTemplateData("Webhook", []OperationDefinition{
		{
			OperationId: "PetUpdated",
			PathParams:  []ParameterDefinition{{SpecName: "petId"}},
		},
	})
	require.ErrorContains(t, err, "path parameters")

	data, err := NewInitiatorTemplateData("Callback", []OperationDefinition{
		{OperationId: "PetUpdated"},
	})
	require.NoError(t, err)
	assert.Equal(t, "Callback", data.Prefix)
	assert.Equal(t, "callback", data.PrefixLower)
}

// buildStrictTestTrees loads the real embedded templates and per-framework
// clones the same way Generate() does, for exercising GenerateStrictServer.
func buildStrictTestTrees(t *testing.T) (*template.Template, map[string]*template.Template) {
	t.Helper()
	funcs := make(template.FuncMap, len(TemplateFunctions)+1)
	for k, v := range TemplateFunctions {
		funcs[k] = v
	}
	// Generate() injects "opts" before loading templates; stub it here.
	funcs["opts"] = func() Configuration { return Configuration{} }
	base := template.New("codegen").Funcs(funcs)
	require.NoError(t, LoadTemplates(templates, base))
	clones, err := buildServerTemplates(templates, base)
	require.NoError(t, err)
	return base, clones
}

func TestGenerateStrictServerInterfaceDedup(t *testing.T) {
	base, clones := buildStrictTestTrees(t)
	ops := []OperationDefinition{{OperationId: "Ping"}}

	// A single enabled server emits the interface exactly once.
	out, err := GenerateStrictServer(base, clones, ops, Configuration{
		Generate: GenerateOptions{ChiServer: true},
	})
	require.NoError(t, err)
	assert.Equal(t, 1, strings.Count(out, "type StrictServerInterface interface"))

	// Configuration.Validate() permits only one server type; the strict
	// generator enforces the same invariant for direct API callers, since
	// every interface template declares the same package-level type names.
	for name, generate := range map[string]GenerateOptions{
		"fiber v2+v3": {FiberServer: true, FiberV3Server: true},
		"echo+fiber":  {EchoServer: true, FiberServer: true},
		"chi+gin":     {ChiServer: true, GinServer: true},
	} {
		_, err = GenerateStrictServer(base, clones, ops, Configuration{Generate: generate})
		require.ErrorContains(t, err, "only one server type", name)
	}
}

func TestStrictServerResponseReceiverCompatibility(t *testing.T) {
	const spec = `
openapi: "3.0.3"
info: {title: t, version: "1"}
paths:
  /any:
    get:
      operationId: AnyResponse
      responses:
        "200":
          description: Any response
          content:
            application/json:
              schema: {}
  /any-ref:
    get:
      operationId: AnyRefResponse
      responses:
        "200":
          description: Referenced any response
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/AnyPayload"
  /interface:
    get:
      operationId: InterfaceResponse
      responses:
        "200":
          description: Interface response
          content:
            application/json:
              schema:
                x-go-type: "interface{ Value() string }"
  /pointer:
    get:
      operationId: PointerResponse
      responses:
        "200":
          description: Pointer response
          content:
            application/json:
              schema:
                x-go-type: "*string"
  /external:
    get:
      operationId: ExternalResponse
      responses:
        "200":
          description: External named response
          content:
            application/json:
              schema:
                x-go-type: external.Response
                x-go-type-import:
                  name: external
                  path: example.com/external
  /external-generic:
    get:
      operationId: ExternalGenericResponse
      responses:
        "200":
          description: External generic response
          content:
            application/json:
              schema:
                x-go-type: external.Response[string]
                x-go-type-import:
                  name: external
                  path: example.com/external
  /local:
    get:
      operationId: LocalResponse
      responses:
        "200":
          description: Local named response
          content:
            application/json:
              schema:
                x-go-type: UserResponse
  /local-ref:
    get:
      operationId: LocalRefResponse
      responses:
        "200":
          description: Referenced local named response
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/LocalUserPayload"
  /multipart:
    get:
      operationId: MultipartResponse
      responses:
        "200":
          description: Multipart response
          content:
            multipart/form-data:
              schema: {}
components:
  schemas:
    AnyPayload: {}
    LocalUserPayload:
      x-go-type: UserResponse
`

	servers := []struct {
		name     string
		generate GenerateOptions
	}{
		{name: "standard", generate: GenerateOptions{ChiServer: true}},
		{name: "fiber", generate: GenerateOptions{FiberServer: true}},
		{name: "iris", generate: GenerateOptions{IrisServer: true}},
	}

	for _, server := range servers {
		t.Run(server.name, func(t *testing.T) {
			swagger, err := openapi3.NewLoader().LoadFromData([]byte(spec))
			require.NoError(t, err)

			server.generate.Models = true
			server.generate.Strict = true
			code, err := Generate(swagger, Configuration{
				PackageName: "api",
				Generate:    server.generate,
			})
			require.NoError(t, err)
			assert.Contains(t, code, "type AnyResponse200JSONResponse struct {\n\tBody any\n}")
			assert.Contains(t, code, "type AnyRefResponse200JSONResponse struct {\n\tBody AnyPayload\n}")
			assert.Contains(t, code, "type InterfaceResponse200JSONResponse struct {\n\tBody interface{ Value() string }\n}")
			assert.Contains(t, code, "type PointerResponse200JSONResponse struct {\n\tBody *string\n}")
			assert.Contains(t, code, "type ExternalResponse200JSONResponse external.Response")
			assert.NotContains(t, code, "type ExternalResponse200JSONResponse struct {")
			assert.Contains(t, code, "type ExternalGenericResponse200JSONResponse external.Response[string]")
			assert.NotContains(t, code, "type ExternalGenericResponse200JSONResponse struct {")
			assert.Contains(t, code, "type LocalResponse200JSONResponse UserResponse")
			assert.NotContains(t, code, "type LocalResponse200JSONResponse struct {")
			assert.Contains(t, code, "type LocalRefResponse200JSONResponse LocalUserPayload")
			assert.NotContains(t, code, "type LocalRefResponse200JSONResponse struct {")
			assert.Contains(t, code, "type MultipartResponse200MultipartResponse func(writer *multipart.Writer) error")
			assert.NotContains(t, code, "type MultipartResponse200MultipartResponse struct {")
		})
	}
}

func TestStrictServerResolvedExternalResponseReceiverCompatibility(t *testing.T) {
	const spec = `
openapi: "3.0.3"
info: {title: t, version: "1"}
paths:
  /empty:
    get:
      operationId: ExternalEmptyResponse
      responses:
        "200":
          description: External empty response
          content:
            application/json:
              schema:
                $ref: "./external.yaml#/components/schemas/EmptyPayload"
  /interface:
    get:
      operationId: ExternalInterfaceResponse
      responses:
        "200":
          description: External interface response
          content:
            application/json:
              schema:
                $ref: "./external.yaml#/components/schemas/InterfacePayload"
  /pointer:
    get:
      operationId: ExternalPointerResponse
      responses:
        "200":
          description: External pointer response
          content:
            application/json:
              schema:
                $ref: "./external.yaml#/components/schemas/PointerPayload"
  /concrete:
    get:
      operationId: ExternalConcreteResponse
      responses:
        "200":
          description: External concrete response
          content:
            application/json:
              schema:
                $ref: "./external.yaml#/components/schemas/ConcretePayload"
`
	const externalSpec = `
openapi: "3.0.3"
info: {title: external, version: "1"}
paths: {}
components:
  schemas:
    EmptyPayload: {}
    InterfacePayload:
      x-go-type: "interface{ Value() string }"
    PointerPayload:
      x-go-type: "*string"
    ConcretePayload:
      type: object
      properties:
        value: {type: string}
`

	servers := []struct {
		name     string
		generate GenerateOptions
	}{
		{name: "standard", generate: GenerateOptions{ChiServer: true}},
		{name: "fiber", generate: GenerateOptions{FiberServer: true}},
		{name: "iris", generate: GenerateOptions{IrisServer: true}},
	}

	for _, server := range servers {
		t.Run(server.name, func(t *testing.T) {
			loader := openapi3.NewLoader()
			loader.IsExternalRefsAllowed = true
			loader.ReadFromURIFunc = func(_ *openapi3.Loader, _ *url.URL) ([]byte, error) {
				return []byte(externalSpec), nil
			}
			swagger, err := loader.LoadFromDataWithPath([]byte(spec), &url.URL{Path: "root.yaml"})
			require.NoError(t, err)

			server.generate.Models = true
			server.generate.Strict = true
			code, err := Generate(swagger, Configuration{
				PackageName: "api",
				Generate:    server.generate,
				ImportMapping: map[string]string{
					"./external.yaml": "example.com/external",
				},
			})
			require.NoError(t, err)
			assert.Contains(t, code, "type ExternalEmptyResponse200JSONResponse struct {\n\tBody externalRef0.EmptyPayload\n}")
			assert.Contains(t, code, "type ExternalInterfaceResponse200JSONResponse struct {\n\tBody externalRef0.InterfacePayload\n}")
			assert.Contains(t, code, "type ExternalPointerResponse200JSONResponse struct {\n\tBody externalRef0.PointerPayload\n}")
			assert.Contains(t, code, "type ExternalConcreteResponse200JSONResponse externalRef0.ConcretePayload")
			assert.NotContains(t, code, "type ExternalConcreteResponse200JSONResponse struct {")
		})
	}
}

// Media types the strict server passes on as an io.Reader share the request
// object's Body field, which is declared once, and ContentType then tells
// which of them the request was sent with (issue #1858).
func TestRequestObjectBodiesShareBodyField(t *testing.T) {
	op := OperationDefinition{Bodies: []RequestBodyDefinition{
		{ContentType: "application/json", NameTag: "JSON"},
		{ContentType: "image/jpeg"},
		{ContentType: "image/png"},
	}}
	assert.Equal(t, op.Bodies[:2], op.RequestObjectBodies())
	assert.True(t, op.HasMaskedRequestContentTypes())

	single := OperationDefinition{Bodies: op.Bodies[:2]}
	assert.Equal(t, single.Bodies, single.RequestObjectBodies())
	assert.False(t, single.HasMaskedRequestContentTypes())
}

func TestGoTypeNeedsBodyWrapper(t *testing.T) {
	for _, tt := range []struct {
		name     string
		goType   string
		receiver bool
		embedded bool
	}{
		{name: "any", goType: "any", receiver: true, embedded: false},
		{name: "error", goType: "error", receiver: true, embedded: false},
		{name: "interface", goType: "interface{ Value() string }", receiver: true, embedded: false},
		{name: "pointer", goType: "*string", receiver: true, embedded: true},
		{name: "parenthesized pointer", goType: "(*string)", receiver: true, embedded: true},
		{name: "external named", goType: "external.Response", receiver: false, embedded: false},
		{name: "external generic", goType: "external.Response[string]", receiver: false, embedded: false},
		{name: "local named", goType: "UserResponse", receiver: false, embedded: false},
		{name: "local generic", goType: "Response[string]", receiver: false, embedded: false},
		{name: "builtin", goType: "string", receiver: false, embedded: false},
		{name: "slice", goType: "[]string", receiver: false, embedded: false},
		{name: "map", goType: "map[string]any", receiver: false, embedded: false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.receiver, goTypeNeedsBodyWrapper(tt.goType, false), "as a method receiver")
			assert.Equal(t, tt.embedded, goTypeNeedsBodyWrapper(tt.goType, true), "as an embedded field")
		})
	}
}

// A components/responses envelope is embedded in the response struct of each
// operation that reaches it through $ref. Embedding an interface compiles, so
// an untyped or interface envelope keeps its direct type; only a pointer,
// which cannot be embedded, is wrapped.
func TestStrictServerReusableResponseEnvelopeCompatibility(t *testing.T) {
	const spec = `
openapi: "3.1.0"
info: {title: t, version: "1"}
paths:
  /untyped:
    get:
      operationId: UntypedOp
      responses:
        "200": {$ref: "#/components/responses/Untyped"}
  /multi:
    get:
      operationId: MultiOp
      responses:
        "200": {$ref: "#/components/responses/Multi"}
  /interface:
    get:
      operationId: InterfaceOp
      responses:
        "200": {$ref: "#/components/responses/Interface"}
  /pointer:
    get:
      operationId: PointerOp
      responses:
        "200": {$ref: "#/components/responses/Pointer"}
components:
  responses:
    Untyped:
      description: Untyped
      content:
        application/json:
          schema: {}
    Multi:
      description: Lowered to any
      content:
        application/json:
          schema: {type: [string, number]}
    Interface:
      description: Interface
      content:
        application/json:
          schema:
            x-go-type: "interface{ Value() string }"
    Pointer:
      description: Pointer
      content:
        application/json:
          schema:
            x-go-type: "*string"
`

	servers := []struct {
		name     string
		generate GenerateOptions
	}{
		{name: "standard", generate: GenerateOptions{ChiServer: true}},
		{name: "fiber", generate: GenerateOptions{FiberServer: true}},
		{name: "iris", generate: GenerateOptions{IrisServer: true}},
	}

	for _, server := range servers {
		t.Run(server.name, func(t *testing.T) {
			code := generateSpec(t, spec, func(c *Configuration) {
				c.Generate = server.generate
				c.Generate.Models = true
				c.Generate.Strict = true
			})
			assert.Contains(t, code, "type UntypedJSONResponse any\n")
			assert.Contains(t, code, "type MultiJSONResponse any\n")
			assert.Contains(t, code, "type InterfaceJSONResponse interface{ Value() string }\n")
			assert.Contains(t, code, "type PointerJSONResponse struct {\n\tBody *string\n}")

			for _, name := range []string{"Untyped", "Multi", "Interface", "Pointer"} {
				assert.Contains(t, code, "type "+name+"Op200JSONResponse struct{ "+name+"JSONResponse }")
			}
			// The embedded envelope itself is encoded, or its Body when it
			// has one. Only the pointer envelope has a Body here.
			assert.Contains(t, code, "response.UntypedJSONResponse)")
			assert.Contains(t, code, "response.Body)")
			assert.NotContains(t, code, "response.PointerJSONResponse)")
		})
	}
}

// A composition lowered to an untyped member's type is wrapped. How a
// composition is lowered depends on the schema-merging behavior, so the
// member is identified by the type the generator emitted; every behavior
// lowers these to the member's type, v1 since #2590.
func TestStrictServerComposedResponseReceiverCompatibility(t *testing.T) {
	const spec = `
openapi: "3.1.0"
info: {title: t, version: "1"}
paths:
  /allof:
    get:
      operationId: AllOfOp
      responses:
        "200":
          description: ok
          content:
            application/json:
              schema:
                allOf:
                  - $ref: "#/components/schemas/Untyped"
  /allof-sibling:
    get:
      operationId: AllOfSiblingOp
      responses:
        "200":
          description: ok
          content:
            application/json:
              schema:
                allOf:
                  - $ref: "#/components/schemas/Untyped"
                  - description: More
  /wrapped:
    get:
      operationId: WrappedOp
      responses:
        "200":
          description: ok
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Wrapped"
  /nullable:
    get:
      operationId: NullableOp
      responses:
        "200":
          description: ok
          content:
            application/json:
              schema:
                oneOf:
                  - $ref: "#/components/schemas/Untyped"
                  - type: "null"
  /nullable-anyof:
    get:
      operationId: NullableAnyOfOp
      responses:
        "200":
          description: ok
          content:
            application/json:
              schema:
                anyOf:
                  - $ref: "#/components/schemas/Untyped"
                  - type: "null"
  /named:
    get:
      operationId: NamedOp
      responses:
        "200":
          description: ok
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Named"
components:
  schemas:
    Untyped: {}
    Wrapped:
      allOf:
        - $ref: "#/components/schemas/Untyped"
    Named:
      x-go-type-name: NamedType
`

	wrapped := []string{"AllOfOp", "AllOfSiblingOp", "WrappedOp", "NullableOp", "NullableAnyOfOp", "NamedOp"}
	for _, behavior := range []string{SchemaMergingV1, SchemaMergingV2, SchemaMergingV3} {
		t.Run(behavior, func(t *testing.T) {
			code := generateSpec(t, spec, func(c *Configuration) {
				c.Compatibility.SchemaMergingBehavior = behavior
				c.Generate.StdHTTPServer = true
				c.Generate.Strict = true
			})
			for _, op := range wrapped {
				assert.Contains(t, code, "type "+op+"200JSONResponse struct {\n\tBody ", op)
			}
		})
	}
}

func TestResponseContentUsesSchemaReceiver(t *testing.T) {
	for _, tt := range []struct {
		contentType string
		expected    bool
	}{
		{contentType: "application/json", expected: true},
		{contentType: "application/x-www-form-urlencoded", expected: true},
		{contentType: "text/plain", expected: true},
		{contentType: "multipart/form-data", expected: false},
		{contentType: "application/octet-stream", expected: false},
	} {
		t.Run(tt.contentType, func(t *testing.T) {
			content := ResponseContentDefinition{ContentType: tt.contentType}
			assert.Equal(t, tt.expected, content.usesSchemaReceiver())
		})
	}
}

// Text and form bodies are written from the response value just as JSON
// bodies are, so an untyped one needs a Body field too. A reusable text
// envelope is redeclared as the receiver of each operation that reaches it
// through $ref, while a form envelope is embedded like a JSON one.
func TestStrictServerTextAndFormResponseReceiverCompatibility(t *testing.T) {
	const spec = `
openapi: "3.0.3"
info: {title: t, version: "1"}
paths:
  /text-untyped:
    get:
      operationId: TextUntypedOp
      responses:
        "200":
          description: ok
          content:
            text/plain:
              schema: {}
  /text-no-schema:
    get:
      operationId: TextNoSchemaOp
      responses:
        "200":
          description: ok
          content:
            text/plain: {}
  /text-string:
    get:
      operationId: TextStringOp
      responses:
        "200":
          description: ok
          content:
            text/plain:
              schema: {type: string}
  /text-ref:
    get:
      operationId: TextRefOp
      responses:
        "200": {$ref: "#/components/responses/UntypedText"}
  /form-untyped:
    get:
      operationId: FormUntypedOp
      responses:
        "200":
          description: ok
          content:
            application/x-www-form-urlencoded:
              schema: {}
  /form-object:
    get:
      operationId: FormObjectOp
      responses:
        "200":
          description: ok
          content:
            application/x-www-form-urlencoded:
              schema:
                type: object
                properties:
                  name: {type: string}
  /form-ref:
    get:
      operationId: FormRefOp
      responses:
        "200": {$ref: "#/components/responses/UntypedForm"}
components:
  responses:
    UntypedText:
      description: Untyped text
      content:
        text/plain:
          schema: {}
    UntypedForm:
      description: Untyped form
      content:
        application/x-www-form-urlencoded:
          schema: {}
`

	servers := []struct {
		name     string
		generate GenerateOptions
	}{
		{name: "standard", generate: GenerateOptions{ChiServer: true}},
		{name: "fiber", generate: GenerateOptions{FiberServer: true}},
		{name: "iris", generate: GenerateOptions{IrisServer: true}},
	}

	for _, server := range servers {
		t.Run(server.name, func(t *testing.T) {
			code := generateSpec(t, spec, func(c *Configuration) {
				c.Generate = server.generate
				c.Generate.Models = true
				c.Generate.Strict = true
			})
			assert.Contains(t, code, "type TextUntypedOp200TextResponse struct {\n\tBody any\n}")
			assert.Contains(t, code, "type TextNoSchemaOp200TextResponse struct {\n\tBody any\n}")
			assert.Contains(t, code, "type TextStringOp200TextResponse string\n")
			assert.Contains(t, code, "type UntypedTextTextResponse struct {\n\tBody any\n}")
			assert.Contains(t, code, "type TextRefOp200TextResponse UntypedTextTextResponse\n")
			assert.Contains(t, visitorOf(t, code, "TextUntypedOp200TextResponse"), "fmt.Sprint(response.Body)")
			assert.Contains(t, visitorOf(t, code, "TextRefOp200TextResponse"), "fmt.Sprint(response.Body)")

			assert.Contains(t, code, "type FormUntypedOp200FormdataResponse struct {\n\tBody any\n}")
			assert.Contains(t, code, "type FormObjectOp200FormdataResponse struct {\n\tName *string")
			assert.Contains(t, visitorOf(t, code, "FormUntypedOp200FormdataResponse"), "runtime.MarshalForm(response.Body, nil)")
			// Only the shape of an embedded form envelope is pinned here, not
			// how its visitor marshals it.
			assert.Contains(t, code, "type UntypedFormFormdataResponse any\n")
			assert.Contains(t, code, "type FormRefOp200FormdataResponse struct{ UntypedFormFormdataResponse }")
		})
	}
}

// visitorOf returns the source of the strict response visitor declared on
// receiver.
func visitorOf(t *testing.T, code, receiver string) string {
	t.Helper()
	start := strings.Index(code, "func (response "+receiver+") Visit")
	require.GreaterOrEqual(t, start, 0, "no visitor for %s", receiver)
	end := strings.Index(code[start:], "\n}\n")
	require.GreaterOrEqual(t, end, 0, "unterminated visitor for %s", receiver)
	return code[start : start+end]
}

func TestResponseContentCanUseDirectResponseType(t *testing.T) {
	for _, tt := range []struct {
		name     string
		content  ResponseContentDefinition
		expected bool
	}{
		{
			name:     "supported schema receiver",
			content:  ResponseContentDefinition{ContentType: "application/json"},
			expected: true,
		},
		{
			name: "wrapped schema receiver",
			content: ResponseContentDefinition{
				ContentType:      "application/json",
				NeedsBodyWrapper: true,
			},
			expected: false,
		},
		{
			name:     "multipart callback",
			content:  ResponseContentDefinition{ContentType: "multipart/form-data"},
			expected: true,
		},
		{
			name:     "multipart wildcard needs ContentType",
			content:  ResponseContentDefinition{ContentType: "multipart/*"},
			expected: false,
		},
		{
			name:     "unsupported reader",
			content:  ResponseContentDefinition{ContentType: "application/octet-stream"},
			expected: false,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expected, tt.content.CanUseDirectResponseType())
		})
	}
}

func TestResponseContentConvertsJSONEnvelope(t *testing.T) {
	jsonContent := func(schema Schema) ResponseContentDefinition {
		return ResponseContentDefinition{ContentType: "application/json", NameTag: "JSON", Schema: schema}
	}
	for _, tt := range []struct {
		name          string
		content       ResponseContentDefinition
		isRef         bool
		isExternalRef bool
		expected      bool
	}{
		{
			name:     "format type",
			content:  jsonContent(Schema{GoType: "time.Time"}),
			expected: true,
		},
		{
			name:     "x-go-type in this package",
			content:  jsonContent(Schema{GoType: "CustomEvent"}),
			expected: true,
		},
		{
			name:     "generic x-go-type",
			content:  jsonContent(Schema{GoType: "Box[Pet]"}),
			expected: true,
		},
		{
			name:     "external $ref schema, declared as a defined type",
			content:  jsonContent(Schema{RefType: "externalRef0.Pet"}),
			expected: true,
		},
		{
			name:     "local $ref schema, declared as an alias",
			content:  jsonContent(Schema{RefType: "Pet"}),
			expected: false,
		},
		{
			name:     "components/responses envelope over an external $ref, an alias",
			content:  jsonContent(Schema{RefType: "externalRef0.Pet"}),
			isRef:    true,
			expected: false,
		},
		{
			name:     "components/responses envelope over a format type",
			content:  jsonContent(Schema{GoType: "time.Time"}),
			isRef:    true,
			expected: true,
		},
		{
			name:          "external components/responses envelope over a qualified type",
			content:       jsonContent(Schema{GoType: "time.Time"}),
			isRef:         true,
			isExternalRef: true,
			expected:      true,
		},
		{
			name:          "external components/responses envelope over a type of its own package",
			content:       jsonContent(Schema{GoType: "CustomEvent"}),
			isRef:         true,
			isExternalRef: true,
			expected:      false,
		},
		{
			name:     "inline object",
			content:  jsonContent(Schema{GoType: "struct {\n\tName *string `json:\"name,omitempty\"`\n}"}),
			expected: false,
		},
		{
			name:     "array",
			content:  jsonContent(Schema{GoType: "[]time.Time"}),
			expected: false,
		},
		{
			name:     "map",
			content:  jsonContent(Schema{GoType: "map[string]any"}),
			expected: false,
		},
		{
			name:     "predeclared type",
			content:  jsonContent(Schema{GoType: "string"}),
			expected: false,
		},
		{
			name:     "generated MarshalJSON delegator",
			content:  jsonContent(Schema{GoType: "Foo", HasAdditionalProperties: true}),
			expected: false,
		},
		{
			name: "not JSON",
			content: ResponseContentDefinition{
				ContentType: "text/plain",
				NameTag:     "Text",
				Schema:      Schema{GoType: "time.Time"},
			},
			expected: false,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expected, tt.content.ConvertsJSONEnvelope(tt.isRef, tt.isExternalRef))
		})
	}
}

func TestInitiatorPathParamsRejectedAtExtraction(t *testing.T) {
	webhookSpec := `
openapi: "3.1.0"
info: {title: t, version: "1"}
webhooks:
  petUpdated:
    post:
      parameters:
        - name: petId
          in: path
          required: true
          schema: {type: string}
      responses:
        '200': {description: OK}
paths: {}
`
	callbackSpec := `
openapi: "3.0.0"
info: {title: t, version: "1"}
paths:
  /subscribe:
    post:
      callbacks:
        petUpdated:
          '{$request.body#/callbackUrl}':
            post:
              parameters:
                - name: petId
                  in: path
                  required: true
                  schema: {type: string}
              responses:
                '200': {description: OK}
      responses:
        '200': {description: OK}
`
	for name, spec := range map[string]string{"webhook": webhookSpec, "callback": callbackSpec} {
		t.Run(name, func(t *testing.T) {
			swagger, err := openapi3.NewLoader().LoadFromData([]byte(spec))
			require.NoError(t, err)
			_, err = Generate(swagger, Configuration{
				PackageName: "api",
				Generate:    GenerateOptions{Models: true},
			})
			require.ErrorContains(t, err, `path parameter "petId"`)
		})
	}
}

// TestSharedUnionParameterName: a union parameter shared by a path item has
// no operation name in its path, so its union type is <Name>Param. A bare
// Id would collide with the schema of that name.
func TestSharedUnionParameterName(t *testing.T) {
	const spec = `openapi: 3.0.0
info: {title: repro, version: "1.0.0"}
paths:
  /things/{id}:
    parameters:
      - name: id
        in: path
        required: true
        schema:
          anyOf:
            - type: string
              format: uuid
            - type: string
    get:
      operationId: getThing
      responses:
        '200': {description: ok}
  /other:
    get:
      operationId: getOther
      parameters:
        - name: q
          in: query
          schema:
            oneOf:
              - type: integer
              - type: string
      responses:
        '200': {description: ok}
components:
  schemas:
    Id:
      type: object
      properties:
        value: {type: string}
`
	code := generateSpec(t, spec)
	assert.Contains(t, code, "type Id struct {")
	assert.Contains(t, code, "type IdParam struct {")
	assert.Contains(t, code, "type Id0 = openapi_types.UUID", "members keep their names")
	assert.Contains(t, code, "type GetOtherParamsQ struct {", "an operation's own parameters are prefixed by it")
}

// TestOperationTypeNameCollidingWithComponent: a type declared for an
// operation under a component type's name is a generation error, rather than
// generated code that does not compile.
func TestOperationTypeNameCollidingWithComponent(t *testing.T) {
	const spec = `openapi: 3.0.0
info: {title: repro, version: "1.0.0"}
paths:
  /things/{id}:
    parameters:
      - name: id
        in: path
        required: true
        schema:
          anyOf:
            - type: integer
            - type: string
    get:
      operationId: getThing
      responses:
        '200': {description: ok}
components:
  schemas:
    IdParam:
      type: object
      properties:
        value: {type: string}
`
	_, err := generateSpecErr(spec)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "duplicate typename 'IdParam'")
	assert.Contains(t, err.Error(), "operation GetThing")
}

// TestComponentUnionParameter: a oneOf parameter under components/parameters
// names its members after itself and declares them. They used to be named from
// an empty path (N0, N1) and never declared.
func TestComponentUnionParameter(t *testing.T) {
	const spec = `openapi: 3.0.0
info: {title: repro, version: "1.0.0"}
paths:
  /things:
    get:
      operationId: getThings
      parameters:
        - $ref: '#/components/parameters/Filter'
      responses:
        '200': {description: ok}
components:
  parameters:
    Filter:
      name: filter
      in: query
      schema:
        oneOf:
          - type: integer
          - type: string
`
	code := generateSpec(t, spec)
	assert.Contains(t, code, "type Filter struct {")
	assert.Contains(t, code, "type Filter0 = int")
	assert.Contains(t, code, "type Filter1 = string")
	assert.Contains(t, code, "func (t Filter) AsFilter0() (Filter0, error)")
	assert.Contains(t, code, "Filter *Filter")
	assert.NotContains(t, code, "N0")
}

func TestIsPassThrough(t *testing.T) {
	suite := []struct {
		name       string
		mediaTypes []string
		want       bool
	}{
		{name: "no content is not pass-through", want: false},
		{name: "JSON content is decoded", mediaTypes: []string{"application/json"}, want: false},
		{name: "a JSON suffix is decoded too", mediaTypes: []string{"application/vnd.api+json"}, want: false},
		{name: "non-JSON content is pass-through", mediaTypes: []string{"text/plain"}, want: true},
		{name: "a media type that merely ends in json is pass-through", mediaTypes: []string{"application/notjson"}, want: true},
		{name: "several media types are pass-through, JSON or not", mediaTypes: []string{"application/json", "application/vnd.api+json"}, want: true},
	}
	for _, test := range suite {
		t.Run(test.name, func(t *testing.T) {
			pd := ParameterDefinition{Spec: &openapi3.Parameter{}}
			for _, mediaType := range test.mediaTypes {
				if pd.Spec.Content == nil {
					pd.Spec.Content = openapi3.Content{}
				}
				pd.Spec.Content[mediaType] = nil
			}
			assert.Equal(t, test.want, pd.IsPassThrough())
			// Exactly one of the three ways of reading a parameter with
			// content applies, which the templates rely on.
			if len(test.mediaTypes) > 0 {
				assert.NotEqual(t, pd.IsJson(), pd.IsPassThrough())
			}
		})
	}
}

// A pass-through parameter is assigned the raw string by the server templates
// and read as one by the client's, so a reference to one in components cannot
// be typed by the component's name the way other referenced parameters are
// (issue #2731). Parameters which are decoded keep the component's name.
func TestReferencedPassThroughParameter(t *testing.T) {
	const spec = `openapi: 3.0.0
info: {title: repro, version: "1.0.0"}
paths:
  /things/{filter}:
    get:
      operationId: getThings
      parameters:
        - $ref: '#/components/parameters/Filter'
        - $ref: '#/components/parameters/Note'
        - $ref: '#/components/parameters/NoteRequired'
        - $ref: '#/components/parameters/Multi'
        - $ref: '#/components/parameters/Trace'
        - $ref: '#/components/parameters/Session'
        - $ref: '#/components/parameters/Decoded'
        - $ref: '#/components/parameters/Styled'
      responses:
        '200': {description: ok}
components:
  schemas:
    Thing:
      type: object
      properties:
        name: {type: string}
  parameters:
    Filter:
      name: filter
      in: path
      required: true
      content:
        text/plain:
          schema: {type: string}
    Note:
      name: note
      in: query
      content:
        text/plain:
          schema: {type: string}
    NoteRequired:
      name: noteRequired
      in: query
      required: true
      content:
        text/plain:
          schema: {type: string}
    Multi:
      name: multi
      in: query
      content:
        application/json:
          schema: {$ref: '#/components/schemas/Thing'}
        application/xml:
          schema: {$ref: '#/components/schemas/Thing'}
    Trace:
      name: X-Trace
      in: header
      content:
        text/plain:
          schema: {type: string}
    Session:
      name: session
      in: cookie
      content:
        text/plain:
          schema: {type: string}
    Decoded:
      name: decoded
      in: query
      content:
        application/json:
          schema: {$ref: '#/components/schemas/Thing'}
    Styled:
      name: styled
      in: query
      schema: {type: string}
`
	for _, oldAliasing := range []bool{false, true} {
		t.Run(fmt.Sprintf("old-aliasing=%v", oldAliasing), func(t *testing.T) {
			code := generateSpec(t, spec, func(cfg *Configuration) {
				cfg.Generate.Client = true
				cfg.Generate.StdHTTPServer = true
				cfg.Compatibility.OldAliasing = oldAliasing
			})

			assertField(t, code, "Note", "*string")
			assertField(t, code, "NoteRequired", "string")
			assertField(t, code, "Multi", "*string")
			assertField(t, code, "XTrace", "*string")
			assertField(t, code, "Session", "*string")
			assert.Contains(t, code, "GetThings(w http.ResponseWriter, r *http.Request, filter string, params GetThingsParams)")
			assert.Contains(t, code, "func NewGetThingsRequest(server string, filter string, params *GetThingsParams) (*http.Request, error)")

			// The component's type is still declared. It is an alias, so
			// that a value of that type is a string as well, except under
			// old-aliasing, which declares no aliases.
			if oldAliasing {
				assert.Contains(t, code, "\ntype Note string\n")
				assert.Contains(t, code, "\ntype Multi string\n")
			} else {
				assert.Contains(t, code, "\ntype Note = string\n")
				assert.Contains(t, code, "\ntype Multi = string\n")
			}

			// Decoded parameters are bound through a pointer to the
			// field, whatever its type, so they keep the component's.
			assertField(t, code, "Decoded", "*Decoded")
			assertField(t, code, "Styled", "*Styled")
		})
	}

	// compatibility.old-param-type-mapping keeps what was generated before
	// the fix: each component's type is a defined type, which the fields
	// are typed by. Only the models are generated here, since a client or
	// a server for these parameters does not compile that way.
	for _, oldAliasing := range []bool{false, true} {
		t.Run(fmt.Sprintf("old-param-type-mapping,old-aliasing=%v", oldAliasing), func(t *testing.T) {
			code := generateSpec(t, spec, func(cfg *Configuration) {
				cfg.Compatibility.OldParamTypeMapping = true
				cfg.Compatibility.OldAliasing = oldAliasing
			})

			assertField(t, code, "Note", "*Note")
			assertField(t, code, "NoteRequired", "NoteRequired")
			assertField(t, code, "Multi", "*Multi")
			assertField(t, code, "XTrace", "*Trace")
			assertField(t, code, "Session", "*Session")
			assert.Contains(t, code, "\ntype Filter string\n")
			assert.Contains(t, code, "\ntype Note string\n")
			assert.Contains(t, code, "\ntype Multi string\n")

			assertField(t, code, "Decoded", "*Decoded")
			assertField(t, code, "Styled", "*Styled")
		})
	}
}

// A parameter whose content is a JSON media type other than application/json
// is typed by its schema, as the templates decode it as JSON whichever JSON
// media type it is (issue #2732). compatibility.old-param-type-mapping keeps
// the string it used to be typed as.
func TestVendorJSONParameterType(t *testing.T) {
	const spec = `openapi: 3.0.0
info: {title: repro, version: "1.0.0"}
paths:
  /things:
    get:
      operationId: getThings
      parameters:
        - name: inline
          in: query
          content:
            application/vnd.api+json:
              schema: {$ref: '#/components/schemas/Thing'}
        - name: plain
          in: query
          content:
            application/json:
              schema: {$ref: '#/components/schemas/Thing'}
        - $ref: '#/components/parameters/Vendor'
      responses:
        '200': {description: ok}
components:
  schemas:
    Thing:
      type: object
      properties:
        name: {type: string}
  parameters:
    Vendor:
      name: vendor
      in: query
      content:
        application/vnd.api+json; charset=utf-8:
          schema: {$ref: '#/components/schemas/Thing'}
`
	for _, oldAliasing := range []bool{false, true} {
		t.Run(fmt.Sprintf("old-aliasing=%v", oldAliasing), func(t *testing.T) {
			code := generateSpec(t, spec, func(cfg *Configuration) {
				cfg.Generate.Client = true
				cfg.Generate.StdHTTPServer = true
				cfg.Compatibility.OldAliasing = oldAliasing
			})

			assertField(t, code, "Inline", "*Thing")
			assertField(t, code, "Plain", "*Thing")
			assertField(t, code, "Vendor", "*Vendor")
			if oldAliasing {
				assert.Contains(t, code, "\ntype Vendor Thing\n")
			} else {
				assert.Contains(t, code, "\ntype Vendor = Thing\n")
			}
		})

		t.Run(fmt.Sprintf("old-param-type-mapping,old-aliasing=%v", oldAliasing), func(t *testing.T) {
			code := generateSpec(t, spec, func(cfg *Configuration) {
				cfg.Compatibility.OldParamTypeMapping = true
				cfg.Compatibility.OldAliasing = oldAliasing
			})

			assertField(t, code, "Inline", "*string")
			assertField(t, code, "Plain", "*Thing")
			assertField(t, code, "Vendor", "*Vendor")
			assert.Contains(t, code, "\ntype Vendor string\n")
		})
	}
}

// Echo's binder decodes application/json and no other JSON media type. The
// strict Echo server uses this to explain a request the binder refused
// (issue #2744).
func TestRequestBodyDefinition_DecodedByEchoBinder(t *testing.T) {
	tests := []struct {
		contentType string
		want        bool
	}{
		{"application/json", true},
		{"application/json; charset=utf-8", true},
		{"Application/JSON", true},
		{"application/vnd.api+json", false},
		{"application/merge-patch+json", false},
		{"application/*+json", false},
	}
	for _, tt := range tests {
		t.Run(tt.contentType, func(t *testing.T) {
			body := RequestBodyDefinition{ContentType: tt.contentType}
			require.True(t, body.IsJSON())
			assert.Equal(t, tt.want, body.DecodedByEchoBinder())
		})
	}
}

// Fiber's binders decode application/json and the application media types
// with a +json suffix. A media type which is JSON because the configuration
// declares it so is not among them, and the strict Fiber server uses this to
// explain a request the binder refused (issue #2744).
func TestRequestBodyDefinition_DecodedByFiberBinder(t *testing.T) {
	resetGlobalState(t)
	tags, err := compileContentTypeNameTags(map[string][]string{"Thing+json": {`^application/x-thing$`}})
	require.NoError(t, err)
	globalState.contentTypeNameTags = tags

	tests := []struct {
		contentType string
		want        bool
	}{
		{"application/json", true},
		{"application/json; charset=utf-8", true},
		{"application/vnd.example+json", true},
		{"application/*+json", true},
		{"application/x-thing", false},
	}
	for _, tt := range tests {
		t.Run(tt.contentType, func(t *testing.T) {
			body := RequestBodyDefinition{ContentType: tt.contentType}
			require.True(t, body.IsJSON())
			assert.Equal(t, tt.want, body.DecodedByFiberBinder())
		})
	}
}

// TestMergeEquivalentOperationTypes: a type which a component, or an operation
// before it, declares under the same name from an equivalent schema is dropped
// from the operation. One with another schema stays, for the name check to
// report.
func TestMergeEquivalentOperationTypes(t *testing.T) {
	named := func(name, schemaType string) TypeDefinition {
		return TypeDefinition{
			TypeName: name,
			Schema:   Schema{OAPISchema: &openapi3.Schema{Type: &openapi3.Types{schemaType}}},
		}
	}
	names := func(typeDefs []TypeDefinition) []string {
		out := make([]string, len(typeDefs))
		for i, td := range typeDefs {
			out[i] = td.TypeName + ":" + td.Schema.OAPISchema.Type.Slice()[0]
		}
		return out
	}

	components := []TypeDefinition{named("Shared", "string")}
	first := []TypeDefinition{named("Shared", "string"), named("PerOperation", "integer"), named("First", "string")}
	second := []TypeDefinition{named("PerOperation", "integer"), named("Shared", "integer"), named("Second", "string")}
	ops := []OperationDefinition{
		{OperationId: "First", TypeDefinitions: first},
		{OperationId: "Second", TypeDefinitions: second},
	}

	mergeEquivalentOperationTypes(components, ops)

	assert.Equal(t, []string{"PerOperation:integer", "First:string"}, names(ops[0].TypeDefinitions),
		"the component's type is dropped from the first operation")
	assert.Equal(t, []string{"Shared:integer", "Second:string"}, names(ops[1].TypeDefinitions),
		"the first operation's type is dropped from the second, and a type with another schema stays")

	assert.Len(t, first, 3, "the slices the operations were built with are left alone")
	assert.Equal(t, "Shared", first[0].TypeName)
	assert.Equal(t, "PerOperation", second[0].TypeName)
}

// TestTypeNameWithDifferentSchemas: one x-go-type-name on two schemas which
// differ is still a generation error, whichever two places they are in.
func TestTypeNameWithDifferentSchemas(t *testing.T) {
	t.Run("a component and an operation", func(t *testing.T) {
		const spec = `openapi: 3.0.3
info: {title: repro, version: "1.0.0"}
paths:
  /things:
    get:
      operationId: listThings
      responses:
        '200':
          description: ok
          content:
            application/json:
              schema:
                type: object
                properties:
                  code:
                    type: string
                    enum: [other, values]
                    x-go-type-name: ErrorCode
        '400':
          $ref: '#/components/responses/BadRequest'
components:
  responses:
    BadRequest:
      description: Invalid request
      content:
        application/json:
          schema:
            type: object
            properties:
              code:
                type: string
                enum: [invalid_id, missing_id]
                x-go-type-name: ErrorCode
`
		_, err := generateSpecErr(spec)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "duplicate typename 'ErrorCode'")
		assert.Contains(t, err.Error(), "operation ListThings")
	})

	t.Run("a shared form response and a model", func(t *testing.T) {
		const spec = `openapi: 3.0.3
info: {title: repro, version: "1.0.0"}
paths:
  /things:
    get:
      operationId: listThings
      responses:
        '204': {description: ok}
components:
  schemas:
    ErrorCode:
      type: integer
  responses:
    BadRequest:
      description: Invalid request
      content:
        application/x-www-form-urlencoded:
          schema:
            type: object
            properties:
              code:
                type: string
                enum: [invalid_id, missing_id]
                x-go-type-name: ErrorCode
`
		_, err := generateSpecErr(spec, func(c *Configuration) {
			c.Generate.StdHTTPServer = true
			c.Generate.Strict = true
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "duplicate typename 'ErrorCode'")
		assert.Contains(t, err.Error(), "components/responses")
	})
}

func TestResponseHeaderContent_AllStrictBackendsAndClient(t *testing.T) {
	const spec = `openapi: 3.0.3
info: {title: header-content, version: "1.0.0"}
paths:
  /items:
    get:
      operationId: getItems
      responses:
        '204':
          description: no content
          headers:
            X-Json:
              content:
                application/json:
                  schema:
                    $ref: '#/components/schemas/Meta'
            X-Json-Charset:
              content:
                "application/json; charset=utf-8":
                  schema:
                    $ref: '#/components/schemas/Meta'
            X-Vendor-Json:
              required: true
              content:
                application/vnd.api+json:
                  schema:
                    $ref: '#/components/schemas/Meta'
            X-Required-Nullable-Json:
              required: true
              content:
                application/json:
                  schema:
                    type: object
                    nullable: true
                    properties:
                      id:
                        type: string
            X-Plain:
              content:
                text/plain:
                  schema:
                    type: string
            X-Binary:
              required: true
              content:
                application/octet-stream:
                  schema:
                    type: string
                    format: binary
            X-Multi:
              content:
                application/json:
                  schema:
                    $ref: '#/components/schemas/Meta'
                text/plain:
                  schema:
                    type: string
            X-Styled:
              schema:
                type: integer
components:
  schemas:
    Meta:
      type: object
      properties:
        id:
          type: string
`
	backends := []struct {
		name      string
		configure func(*GenerateOptions)
		setter    string
	}{
		{name: "stdhttp", configure: func(g *GenerateOptions) { g.StdHTTPServer = true }, setter: `w.Header().Set`},
		{name: "chi", configure: func(g *GenerateOptions) { g.ChiServer = true }, setter: `w.Header().Set`},
		{name: "gorilla", configure: func(g *GenerateOptions) { g.GorillaServer = true }, setter: `w.Header().Set`},
		{name: "echo", configure: func(g *GenerateOptions) { g.EchoServer = true }, setter: `w.Header().Set`},
		{name: "echo5", configure: func(g *GenerateOptions) { g.Echo5Server = true }, setter: `w.Header().Set`},
		{name: "gin", configure: func(g *GenerateOptions) { g.GinServer = true }, setter: `w.Header().Set`},
		{name: "fiber", configure: func(g *GenerateOptions) { g.FiberServer = true }, setter: `ctx.Response().Header.Set`},
		{name: "fiberv3", configure: func(g *GenerateOptions) { g.FiberV3Server = true }, setter: `ctx.Response().Header.Set`},
		{name: "iris", configure: func(g *GenerateOptions) { g.IrisServer = true }, setter: `ctx.ResponseWriter().Header().Set`},
	}

	for _, b := range backends {
		t.Run(b.name, func(t *testing.T) {
			code, err := generateSpecErr(spec, func(c *Configuration) {
				c.Generate.Models = true
				c.Generate.Client = true
				c.Generate.Strict = true
				b.configure(&c.Generate)
			})
			require.NoError(t, err)

			// Struct field types: JSON headers use their schema type, non-JSON/multi use string, styled unchanged.
			assertField(t, code, "XJson", "*Meta")
			assertField(t, code, "XJsonCharset", "*Meta")
			assertField(t, code, "XVendorJson", "Meta")
			assertField(t, code, "XPlain", "*string")
			assertField(t, code, "XBinary", "string")
			assertField(t, code, "XMulti", "*string")
			assertField(t, code, "XStyled", "*int")
			assert.NotContains(t, code, "XJson *any")
			assert.NotContains(t, code, "XPlain *any")

			// Client parses via runtime.JSONUnmarshal for JSON headers, raw string for pass-through, styled for schema.
			assert.Contains(t, code, `runtime.JSONUnmarshal([]byte(values[0]), &headers.XJson)`)
			assert.Contains(t, code, `runtime.JSONUnmarshal([]byte(values[0]), &headers.XJsonCharset)`)
			assert.Contains(t, code, `runtime.JSONUnmarshal([]byte(values[0]), &headers.XVendorJson)`)
			assert.Contains(t, code, `runtime.BindStyledParameterWithOptions("simple", "X-Styled"`)

			// Strict server serializes via runtime.JSONMarshal for JSON headers (passing
			// the *T pointer directly for pointer fields—unguarded for required nullable
			// headers so nil encodes as "null"—and &field for non-pointer required fields
			// so pointer-receiver MarshalJSON implementations work) and direct setter for
			// pass-through.
			assert.Contains(t, code, `runtime.JSONMarshal(response.Headers.XJson)`)
			assert.Contains(t, code, `runtime.JSONMarshal(&response.Headers.XVendorJson)`)
			assert.Contains(t, code, `runtime.JSONMarshal(response.Headers.XRequiredNullableJson)`)
			assert.NotContains(t, code, `if response.Headers.XRequiredNullableJson != nil`)
			assert.Contains(t, code, b.setter+`("X-Plain", *response.Headers.XPlain)`)
			assert.Contains(t, code, b.setter+`("X-Binary", response.Headers.XBinary)`)
			assert.Contains(t, code, b.setter+`("X-Multi", *response.Headers.XMulti)`)
			assert.Contains(t, code, `runtime.StyleParamWithOptions("simple", false, "X-Styled"`)

			// Generated JSON must go through the runtime codec, never encoding/json directly.
			assert.NotContains(t, code, "json.Marshal(")
			assert.NotContains(t, code, "json.Unmarshal(")
		})
	}
}

func TestResponseHeaderContent_CustomJSONContentTypes(t *testing.T) {
	const spec = `openapi: 3.0.3
info: {title: custom-json-header, version: "1.0.0"}
paths:
  /items:
    get:
      operationId: getItems
      responses:
        '204':
          description: ok
          headers:
            X-Widget:
              content:
                application/x-widget:
                  schema:
                    $ref: '#/components/schemas/Widget'
components:
  schemas:
    Widget:
      type: object
      properties:
        name:
          type: string
`
	code, err := generateSpecErr(spec, func(c *Configuration) {
		c.Generate.Models = true
		c.Generate.Client = true
		c.Generate.StdHTTPServer = true
		c.Generate.Strict = true
		c.OutputOptions.ContentTypes = map[string][]string{
			"Widget+json": {"^application/x-widget$"},
		}
	})
	require.NoError(t, err)
	assertField(t, code, "XWidget", "*Widget")
	assert.Contains(t, code, `runtime.JSONUnmarshal([]byte(values[0]), &headers.XWidget)`)
	assert.Contains(t, code, `runtime.JSONMarshal(response.Headers.XWidget)`)
}

func TestResponseHeaderContent_OpenAPI31Nullable(t *testing.T) {
	const spec = `openapi: 3.1.0
info: {title: oas31-header, version: "1.0.0"}
paths:
  /items:
    get:
      operationId: getItems
      responses:
        '204':
          description: ok
          headers:
            X-Meta:
              required: true
              content:
                application/json:
                  schema:
                    type: ["object", "null"]
                    properties:
                      id:
                        type: string
`
	t.Run("default pointer", func(t *testing.T) {
		code, err := generateSpecErr(spec, func(c *Configuration) {
			c.Generate.Models = true
			c.Generate.Client = true
			c.Generate.StdHTTPServer = true
			c.Generate.Strict = true
		})
		require.NoError(t, err)
		assert.Contains(t, code, "XMeta *struct {")
		assert.Contains(t, code, `runtime.JSONUnmarshal([]byte(values[0]), &headers.XMeta)`)
		assert.Contains(t, code, `runtime.JSONMarshal(response.Headers.XMeta)`)
		assert.NotContains(t, code, `if response.Headers.XMeta != nil`)
	})

	t.Run("nullable-type", func(t *testing.T) {
		code, err := generateSpecErr(spec, func(c *Configuration) {
			c.Generate.Models = true
			c.Generate.Client = true
			c.Generate.StdHTTPServer = true
			c.Generate.Strict = true
			c.OutputOptions.NullableType = true
		})
		require.NoError(t, err)
		assert.Contains(t, code, "XMeta nullable.Nullable[struct {")
		assert.Contains(t, code, `runtime.JSONUnmarshal([]byte(values[0]), &headers.XMeta)`)
		assert.Contains(t, code, `runtime.JSONMarshal(response.Headers.XMeta)`)
	})
}

func TestResponseHeaderContent_EdgeCases(t *testing.T) {
	t.Run("empty json content schema", func(t *testing.T) {
		const spec = `openapi: 3.0.3
info: {title: empty-json-header, version: "1.0.0"}
paths:
  /items:
    get:
      operationId: getItems
      responses:
        '204':
          description: ok
          headers:
            X-Any:
              content:
                application/json: {}
`
		code, err := generateSpecErr(spec, func(c *Configuration) {
			c.Generate.Models = true
			c.Generate.Client = true
			c.Generate.StdHTTPServer = true
			c.Generate.Strict = true
		})
		require.NoError(t, err)
		assertField(t, code, "XAny", "*any")
		assert.Contains(t, code, `runtime.JSONUnmarshal([]byte(values[0]), &headers.XAny)`)
		assert.Contains(t, code, `runtime.JSONMarshal(response.Headers.XAny)`)
	})

	t.Run("x-go-type-import in content header", func(t *testing.T) {
		const spec = `openapi: 3.0.3
info: {title: header-import, version: "1.0.0"}
paths:
  /items:
    get:
      operationId: getItems
      responses:
        '204':
          description: ok
          headers:
            X-Custom:
              content:
                application/json:
                  schema:
                    type: string
                    x-go-type: custom.ID
                    x-go-type-import:
                      path: example.com/custom
`
		code, err := generateSpecErr(spec, func(c *Configuration) {
			c.Generate.Models = true
			c.Generate.Client = true
			c.Generate.StdHTTPServer = true
			c.Generate.Strict = true
		})
		require.NoError(t, err)
		assert.Contains(t, code, `"example.com/custom"`)
		assertField(t, code, "XCustom", "*custom.ID")
	})

	t.Run("generate-types-for-anonymous-schemas hoists header object", func(t *testing.T) {
		const spec = `openapi: 3.0.3
info: {title: anon-header, version: "1.0.0"}
paths:
  /items:
    get:
      operationId: getItems
      responses:
        '204':
          description: ok
          headers:
            X-Meta:
              content:
                application/json:
                  schema:
                    type: object
                    properties:
                      id:
                        type: string
`
		code, err := generateSpecErr(spec, func(c *Configuration) {
			c.Generate.Models = true
			c.Generate.Client = true
			c.Generate.StdHTTPServer = true
			c.Generate.Strict = true
			c.OutputOptions.GenerateTypesForAnonymousSchemas = true
		})
		require.NoError(t, err)
		assert.Contains(t, code, "type GetItems204ResponseHeadersXMeta struct {")
		assertField(t, code, "XMeta", "*GetItems204ResponseHeadersXMeta")
	})

	t.Run("required nullable with x-go-type-skip-optional-pointer", func(t *testing.T) {
		const spec = `openapi: 3.0.3
info: {title: skip-opt-ptr-header, version: "1.0.0"}
paths:
  /items:
    get:
      operationId: getItems
      responses:
        '204':
          description: ok
          headers:
            X-Skip-Ptr:
              required: true
              content:
                application/json:
                  schema:
                    type: object
                    nullable: true
                    x-go-type-skip-optional-pointer: true
                    properties:
                      id:
                        type: string
`
		code, err := generateSpecErr(spec, func(c *Configuration) {
			c.Generate.Models = true
			c.Generate.Client = true
			c.Generate.StdHTTPServer = true
			c.Generate.Strict = true
		})
		require.NoError(t, err)
		assert.Contains(t, code, "XSkipPtr struct {")
		assert.NotContains(t, code, "if response.Headers.XSkipPtr != nil")
		assert.Contains(t, code, `runtime.JSONMarshal(&response.Headers.XSkipPtr)`)
		assert.Contains(t, code, `runtime.JSONUnmarshal([]byte(values[0]), &headers.XSkipPtr)`)
	})

	t.Run("x-go-type-name in shared response header declared once", func(t *testing.T) {
		const spec = `openapi: 3.0.3
info: {title: shared-header-typename, version: "1.0.0"}
paths:
  /a:
    get:
      operationId: getA
      responses:
        '400':
          $ref: '#/components/responses/BadRequest'
  /b:
    get:
      operationId: getB
      responses:
        '400':
          $ref: '#/components/responses/BadRequest'
components:
  responses:
    BadRequest:
      description: bad
      headers:
        X-Detail:
          content:
            application/json:
              schema:
                type: object
                properties:
                  kind:
                    type: string
                    enum: [bad_input, bad_auth]
                    x-go-type-name: DetailKind
`
		code, err := generateSpecErr(spec, func(c *Configuration) {
			c.Generate.Models = true
			c.Generate.Client = true
			c.Generate.StdHTTPServer = true
			c.Generate.Strict = true
		})
		require.NoError(t, err)
		assert.Equal(t, 1, strings.Count(code, "type DetailKind string"))
	})
}

func TestResponseHeaderStyled_PreservesExistingTypes(t *testing.T) {
	t.Run("styled object header not hoisted under generate-types-for-anonymous-schemas", func(t *testing.T) {
		const spec = `openapi: 3.0.3
info: {title: styled-anon-header, version: "1.0.0"}
paths:
  /items:
    get:
      operationId: getItems
      responses:
        '204':
          description: ok
          headers:
            X-Styled-Obj:
              schema:
                type: object
                properties:
                  id:
                    type: string
`
		code, err := generateSpecErr(spec, func(c *Configuration) {
			c.Generate.Models = true
			c.Generate.Client = true
			c.Generate.StdHTTPServer = true
			c.Generate.Strict = true
			c.OutputOptions.GenerateTypesForAnonymousSchemas = true
		})
		require.NoError(t, err)
		assert.Contains(t, code, "XStyledObj *struct {")
		assert.NotContains(t, code, "type GetItems204ResponseHeadersXStyledObj")
	})

	t.Run("styled object header with inline enum stays primitive string", func(t *testing.T) {
		const spec = `openapi: 3.0.3
info: {title: styled-enum-header, version: "1.0.0"}
paths:
  /items:
    get:
      operationId: getItems
      responses:
        '204':
          description: ok
          headers:
            X-Styled-Obj:
              schema:
                type: object
                properties:
                  status:
                    type: string
                    enum: [ok, fail]
`
		code, err := generateSpecErr(spec, func(c *Configuration) {
			c.Generate.Models = true
			c.Generate.Client = true
			c.Generate.StdHTTPServer = true
			c.Generate.Strict = true
		})
		require.NoError(t, err)
		assert.Contains(t, code, "Status *string")
		assert.NotContains(t, code, "GetItems204ResponseHeadersXStyledObjStatus")
	})
}

func TestResponseHeaderContent_WebhooksAndCallbacksSkipUnusedHoistedTypes(t *testing.T) {
	const spec = `openapi: 3.1.0
info: {title: webhook-callback-headers, version: "1.0.0"}
paths:
  /subscribe:
    post:
      operationId: subscribe
      responses:
        '204':
          description: ok
          headers:
            X-Path-Header:
              content:
                application/json:
                  schema:
                    type: object
                    properties:
                      state:
                        type: string
                        enum: [active, paused]
                    additionalProperties:
                      type: string
      callbacks:
        onEvent:
          '{$request.body#/url}':
            post:
              operationId: onEvent
              responses:
                '204':
                  description: ok
                  headers:
                    X-Callback-Header:
                      content:
                        application/json:
                          schema:
                            type: object
                            properties:
                              status:
                                type: string
                                enum: [active, failed]
                            additionalProperties:
                              type: string
webhooks:
  itemChanged:
    post:
      operationId: itemChanged
      responses:
        '204':
          description: ok
          headers:
            X-Webhook-Header:
              content:
                application/json:
                  schema:
                    type: object
                    properties:
                      mode:
                        type: string
                        enum: [active, idle]
                    additionalProperties:
                      type: string
`
	code, err := generateSpecErr(spec, func(c *Configuration) {
		c.Generate.Models = true
		c.Generate.Client = true
		c.Generate.StdHTTPServer = true
		c.Generate.Strict = true
		c.OutputOptions.GenerateTypesForAnonymousSchemas = true
	})
	require.NoError(t, err)

	// Normal path operations still hoist and declare JSON content response header types.
	assert.Contains(t, code, "type Subscribe204ResponseHeadersXPathHeader struct {")
	assert.Contains(t, code, "type Subscribe204ResponseHeadersXPathHeaderState string")
	// Because webhook/callback enums are not declared, the path enum's "active"
	// constant stays unprefixed (no false conflict with webhook/callback header enums).
	assert.Contains(t, code, `Active Subscribe204ResponseHeadersXPathHeaderState = "active"`)

	// Webhook and callback operations do not generate response structs or response
	// header structs, so they must not declare unused hoisted response-header types.
	assert.NotContains(t, code, "OnEvent204ResponseHeaders")
	assert.NotContains(t, code, "ItemChanged204ResponseHeaders")
}
