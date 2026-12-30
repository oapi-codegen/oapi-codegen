// Package echo_required_query checks the 400 body an echo server generated with
// output-options.echo-redact-bind-errors sends for required query parameters.
package echo_required_query

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v4"
	echo5 "github.com/labstack/echo/v5"
	"github.com/stretchr/testify/assert"

	"github.com/oapi-codegen/oapi-codegen/v2/internal/test/parameters/echo_required_query/echov4"
	"github.com/oapi-codegen/oapi-codegen/v2/internal/test/parameters/echo_required_query/echov5"
)

type serverV4 struct{}

func (serverV4) ListItems(ctx echo.Context, _ echov4.ListItemsParams) error {
	return ctx.NoContent(http.StatusOK)
}

func (serverV4) ShadowImports(ctx echo.Context, _, _, _ string, _ echov4.ShadowImportsParams) error {
	return ctx.NoContent(http.StatusOK)
}

type serverV5 struct{}

func (serverV5) ListItems(ctx *echo5.Context, _ echov5.ListItemsParams) error {
	return ctx.NoContent(http.StatusOK)
}

func (serverV5) ShadowImports(ctx *echo5.Context, _, _, _ string, _ echov5.ShadowImportsParams) error {
	return ctx.NoContent(http.StatusOK)
}

func TestRequiredQueryBindErrors(t *testing.T) {
	v4 := echo.New()
	echov4.RegisterHandlers(v4, serverV4{})
	v5 := echo5.New()
	echov5.RegisterHandlers(v5, serverV5{})

	// A missing parameter is not a format problem, and there is no value to quote.
	cases := []struct {
		name, target, want string
	}{
		{"missing scalar", "/items?ids=1", "Query argument limit is required, but not found"},
		{"missing array", "/items?limit=1", "Query argument ids is required, but not found"},
		{"empty value sent", "/items?limit=&ids=1", "Invalid format for parameter limit: ''"},
		{"path named like a package, missing", "/shadow/a/b/c", "Query argument limit is required, but not found"},
		{"path named like a package, invalid", "/shadow/a/b/c?limit=foo", "Invalid format for parameter limit: 'foo'"},
		{"invalid value", "/items?limit=foo&ids=1", "Invalid format for parameter limit: 'foo'"},
	}
	for version, handler := range map[string]http.Handler{"v4": v4, "v5": v5} {
		for _, tc := range cases {
			t.Run(version+" "+tc.name, func(t *testing.T) {
				rec := httptest.NewRecorder()
				handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.target, nil))

				assert.Equal(t, http.StatusBadRequest, rec.Code)
				assert.JSONEq(t, `{"message":"`+tc.want+`"}`, rec.Body.String())
			})
		}
	}
}
