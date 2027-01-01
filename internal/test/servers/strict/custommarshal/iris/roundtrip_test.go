package custommarshaliris

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kataras/iris/v12"
	openapi_types "github.com/oapi-codegen/runtime/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	client "github.com/oapi-codegen/oapi-codegen/v2/internal/test/servers/strict/custommarshal/client"
	ext "github.com/oapi-codegen/oapi-codegen/v2/internal/test/servers/strict/custommarshal/ext"
	"github.com/oapi-codegen/oapi-codegen/v2/internal/test/servers/strict/custommarshal/types"
)

// respond runs visit and returns the response it wrote.
func respond(t *testing.T, visit func(ctx iris.Context) error) *http.Response {
	t.Helper()
	app := iris.New()
	app.Get("/", func(ctx iris.Context) {
		if err := visit(ctx); err != nil {
			ctx.StopWithError(http.StatusInternalServerError, err)
		}
	})
	require.NoError(t, app.Build())
	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	return w.Result()
}

// read adapts one of the client's Parse functions, and the getter of the body
// it is expected to decode, to return that body.
func read[R, T any](parse func(*http.Response) (*R, error), body func(R) *T) func(*http.Response) (any, error) {
	return func(rsp *http.Response) (any, error) {
		parsed, err := parse(rsp)
		if err != nil {
			return nil, err
		}
		return body(*parsed), nil
	}
}

// TestClientReadsJSONResponse checks the visitors against the generated client
// rather than against literal JSON. The client decodes a body into the
// schema's Go type, so it only reads back the value that was sent if the
// visitor encoded the response the way that type encodes itself.
func TestClientReadsJSONResponse(t *testing.T) {
	ts := time.Date(2026, 4, 1, 12, 0, 0, 0, time.UTC)
	day := openapi_types.Date{Time: time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)}
	id := uuid.MustParse("7d0c2c5e-34b4-4c4b-9a4e-6c7a7f8b9d01")
	raw := json.RawMessage(`{"raw":1}`)

	for _, tt := range []struct {
		name  string
		visit func(ctx iris.Context) error
		read  func(rsp *http.Response) (any, error)
		want  any
	}{
		{
			name:  "date-time",
			visit: GetTime200JSONResponse(ts).VisitGetTimeResponse,
			read:  read(client.ParseGetTimeResponse, client.GetTimeResponse.GetJSON200),
			want:  &ts,
		},
		{
			name:  "date",
			visit: GetDate200JSONResponse(day).VisitGetDateResponse,
			read:  read(client.ParseGetDateResponse, client.GetDateResponse.GetJSON200),
			want:  &day,
		},
		{
			name:  "uuid",
			visit: GetUUID200JSONResponse(id).VisitGetUUIDResponse,
			read:  read(client.ParseGetUUIDResponse, client.GetUUIDResponse.GetJSON200),
			want:  &id,
		},
		{
			name:  "generic x-go-type",
			visit: GetGeneric200JSONResponse{V: "x"}.VisitGetGenericResponse,
			read:  read(client.ParseGetGenericResponse, client.GetGenericResponse.GetJSON200),
			want:  &types.Box[string]{V: "x"},
		},
		{
			name:  "json.RawMessage",
			visit: GetRaw200JSONResponse(raw).VisitGetRawResponse,
			read:  read(client.ParseGetRawResponse, client.GetRawResponse.GetJSON200),
			want:  &raw,
		},
		{
			name:  "$ref to a date schema",
			visit: GetRefDay200JSONResponse(day).VisitGetRefDayResponse,
			read:  read(client.ParseGetRefDayResponse, client.GetRefDayResponse.GetJSON200),
			want:  &day,
		},
		{
			name:  "second JSON media type",
			visit: GetProblem200ApplicationProblemPlusJSONResponse(day).VisitGetProblemResponse,
			read:  read(client.ParseGetProblemResponse, client.GetProblemResponse.GetApplicationproblemJSON200),
			want:  &day,
		},
		{
			name:  "response with headers",
			visit: GetHeadersTime200JSONResponse{Body: ts}.VisitGetHeadersTimeResponse,
			read:  read(client.ParseGetHeadersTimeResponse, client.GetHeadersTimeResponse.GetJSON200),
			want:  &ts,
		},
		{
			name:  "response without a fixed status code",
			visit: GetDefaultTimedefaultJSONResponse{Body: ts, StatusCode: http.StatusOK}.VisitGetDefaultTimeResponse,
			read:  read(client.ParseGetDefaultTimeResponse, client.GetDefaultTimeResponse.GetJSONDefault),
			want:  &ts,
		},
		{
			name:  "components/responses envelope",
			visit: GetLocalWhen200JSONResponse{WhenJSONResponse(ts)}.VisitGetLocalWhenResponse,
			read:  read(client.ParseGetLocalWhenResponse, client.GetLocalWhenResponse.GetJSON200),
			want:  &ts,
		},
		{
			name:  "external components/responses envelope",
			visit: GetExtWhen200JSONResponse{ext.WhenJSONResponse(ts)}.VisitGetExtWhenResponse,
			read:  read(client.ParseGetExtWhenResponse, client.GetExtWhenResponse.GetJSON200),
			want:  &ts,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.read(respond(t, tt.visit))
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}
