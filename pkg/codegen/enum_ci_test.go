package codegen

import (
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEnumCaseInsensitiveExtension(t *testing.T) {
	testCases := []struct {
		name         string
		spec         string
		wantContains []string
		wantExcludes []string
		wantErr      string
	}{
		{
			name: "enabled generates EqualFold validation",
			spec: `
openapi: "3.0.3"
info:
  title: test
  version: "1.0.0"
components:
  schemas:
    Status:
      type: string
      x-go-enum-ci: true
      enum:
        - active
        - inactive
`,
			wantContains: []string{
				"case strings.EqualFold(string(e), string(Active)):",
				"case strings.EqualFold(string(e), string(Inactive)):",
				`Active   Status = "active"`,
			},
			wantExcludes: []string{"switch e {"},
		},
		{
			name: "disabled keeps exact switch validation",
			spec: `
openapi: "3.0.3"
info:
  title: test
  version: "1.0.0"
components:
  schemas:
    Status:
      type: string
      x-go-enum-ci: false
      enum:
        - active
        - inactive
`,
			wantContains: []string{"switch e {"},
			wantExcludes: []string{"strings.EqualFold"},
		},
		{
			name: "inline property enum supports x-go-enum-ci",
			spec: `
openapi: "3.0.3"
info:
  title: test
  version: "1.0.0"
components:
  schemas:
    Item:
      type: object
      properties:
        state:
          type: string
          x-go-enum-ci: true
          enum:
            - open
            - closed
`,
			wantContains: []string{
				"case strings.EqualFold(string(e), string(Closed)):",
				"case strings.EqualFold(string(e), string(Open)):",
			},
		},
		{
			name: "non-bool value returns error",
			spec: `
openapi: "3.0.3"
info:
  title: test
  version: "1.0.0"
components:
  schemas:
    Status:
      type: string
      x-go-enum-ci: "yes"
      enum:
        - active
`,
			wantErr: `invalid value for "x-go-enum-ci"`,
		},
		{
			name: "non-string enum returns error",
			spec: `
openapi: "3.0.3"
info:
  title: test
  version: "1.0.0"
components:
  schemas:
    Code:
      type: integer
      x-go-enum-ci: true
      enum:
        - 1
        - 2
`,
			wantErr: `"x-go-enum-ci" is only supported on string enums`,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			swagger, err := openapi3.NewLoader().LoadFromData([]byte(tc.spec))
			require.NoError(t, err)

			code, err := Generate(swagger, Configuration{
				PackageName: "testpkg",
				Generate: GenerateOptions{
					Models: true,
				},
				OutputOptions: OutputOptions{
					SkipPrune: true,
				},
			})
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				return
			}

			require.NoError(t, err)
			for _, sub := range tc.wantContains {
				assert.Contains(t, code, sub)
			}
			for _, sub := range tc.wantExcludes {
				assert.NotContains(t, code, sub)
			}
		})
	}
}
