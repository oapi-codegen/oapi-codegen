package custommarshaliris

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kataras/iris/v12"
	openapi_types "github.com/oapi-codegen/runtime/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ext "github.com/oapi-codegen/oapi-codegen/v2/internal/test/servers/strict/custommarshal/ext"
)

func TestJSONResponseKeepsCustomMarshaler(t *testing.T) {
	ts := time.Date(2026, 4, 1, 12, 0, 0, 0, time.UTC)
	name := "x"
	var un ext.Un
	require.NoError(t, un.FromThing(ext.Thing{Thing: "x"}))

	for _, tt := range []struct {
		name  string
		visit func(ctx iris.Context) error
		want  string
	}{
		{
			name:  "oneOf with x-go-type implementing only MarshalJSON",
			visit: GetEvent200JSONResponse{Value: EventA{Type: "a", Foo: "hello"}}.VisitGetEventResponse,
			want:  `{"type":"a","foo":"hello"}`,
		},
		{
			name:  "x-go-type with a pointer-receiver MarshalJSON",
			visit: GetPtrEvent200JSONResponse{ID: 7}.VisitGetPtrEventResponse,
			want:  `{"ptrEvent":7}`,
		},
		{
			name:  "date-time",
			visit: GetTime200JSONResponse(ts).VisitGetTimeResponse,
			want:  `"2026-04-01T12:00:00Z"`,
		},
		{
			name:  "date",
			visit: GetDate200JSONResponse(openapi_types.Date{Time: ts}).VisitGetDateResponse,
			want:  `"2026-04-01"`,
		},
		{
			name:  "uuid",
			visit: GetUUID200JSONResponse(uuid.MustParse("7d0c2c5e-34b4-4c4b-9a4e-6c7a7f8b9d01")).VisitGetUUIDResponse,
			want:  `"7d0c2c5e-34b4-4c4b-9a4e-6c7a7f8b9d01"`,
		},
		{
			name:  "generated model with a hand-written MarshalJSON",
			visit: GetPet200JSONResponse{Name: "Rex"}.VisitGetPetResponse,
			want:  `{"petName":"Rex"}`,
		},
		{
			name:  "inline object",
			visit: GetObject200JSONResponse{Name: &name}.VisitGetObjectResponse,
			want:  `{"name":"x"}`,
		},
		{
			name:  "response with headers, which holds its body in a field",
			visit: GetHeadersTime200JSONResponse{Body: ts}.VisitGetHeadersTimeResponse,
			want:  `"2026-04-01T12:00:00Z"`,
		},
		{
			name:  "response without a fixed status code, which holds its body in a field",
			visit: GetDefaultTimedefaultJSONResponse{Body: ts, StatusCode: http.StatusOK}.VisitGetDefaultTimeResponse,
			want:  `"2026-04-01T12:00:00Z"`,
		},
		{
			name:  "generic x-go-type",
			visit: GetGeneric200JSONResponse{V: "x"}.VisitGetGenericResponse,
			want:  `{"box":"x"}`,
		},
		{
			name:  "json.RawMessage",
			visit: GetRaw200JSONResponse(`{"raw":1}`).VisitGetRawResponse,
			want:  `{"raw":1}`,
		},
		{
			name:  "$ref to a date schema",
			visit: GetRefDay200JSONResponse(openapi_types.Date{Time: ts}).VisitGetRefDayResponse,
			want:  `"2026-04-01"`,
		},
		{
			name:  "components/responses envelope",
			visit: GetLocalWhen200JSONResponse{WhenJSONResponse(ts)}.VisitGetLocalWhenResponse,
			want:  `"2026-04-01T12:00:00Z"`,
		},
		{
			name:  "external components/responses envelope",
			visit: GetExtWhen200JSONResponse{ext.WhenJSONResponse(ts)}.VisitGetExtWhenResponse,
			want:  `"2026-04-01T12:00:00Z"`,
		},
		{
			name:  "external components/responses envelope over an inline oneOf",
			visit: GetExtUn200JSONResponse{un}.VisitGetExtUnResponse,
			want:  `{"thing":"x"}`,
		},
		{
			name:  "external components/responses envelope over an imported x-go-type",
			visit: GetExtCustom200JSONResponse{ext.CustomJSONResponse{Value: 42}}.VisitGetExtCustomResponse,
			want:  `42`,
		},
		{
			name:  "external components/responses envelope over an x-go-type of its package",
			visit: GetExtLocal200JSONResponse{ext.LocalJSONResponse{Note: "n"}}.VisitGetExtLocalResponse,
			want:  `{"note":"n"}`,
		},
		{
			name:  "value-receiver MarshalJSON declared on the response type over a model",
			visit: GetOverriddenModel200JSONResponse{Name: "x"}.VisitGetOverriddenModelResponse,
			want:  `{"overridden":true}`,
		},
		{
			name:  "MarshalJSON declared on the response type",
			visit: GetOverriddenJSON200JSONResponse(ts).VisitGetOverriddenJSONResponse,
			want:  `{"overridden":true}`,
		},
		{
			name:  "MarshalText declared on the response type",
			visit: GetOverriddenText200JSONResponse(ts).VisitGetOverriddenTextResponse,
			want:  `"overridden"`,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			app := iris.New()
			app.Get("/", func(ctx iris.Context) {
				if err := tt.visit(ctx); err != nil {
					ctx.StopWithError(http.StatusInternalServerError, err)
				}
			})
			require.NoError(t, app.Build())
			w := httptest.NewRecorder()
			app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))

			assert.Equal(t, http.StatusOK, w.Code)
			assert.Contains(t, w.Header().Get("Content-Type"), "application/json")
			assert.JSONEq(t, tt.want, w.Body.String())
		})
	}
}
