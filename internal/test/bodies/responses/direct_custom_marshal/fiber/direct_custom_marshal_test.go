package fiber

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/adaptor"
	"github.com/google/uuid"
	"github.com/oapi-codegen/runtime/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/oapi-codegen/oapi-codegen/v2/internal/test/bodies/responses/direct_custom_marshal/custom"
)

var stamp = time.Date(2026, 12, 5, 1, 2, 3, 0, time.UTC)

type server struct{}

func (server) GetEvent(context.Context, GetEventRequestObject) (GetEventResponseObject, error) {
	return GetEvent200JSONResponse(custom.Event{Name: "launch"}), nil
}

func (server) GetPtr(context.Context, GetPtrRequestObject) (GetPtrResponseObject, error) {
	return GetPtr200JSONResponse(custom.PtrEvent{Name: "launch"}), nil
}

func (server) GetTime(context.Context, GetTimeRequestObject) (GetTimeResponseObject, error) {
	return GetTime200JSONResponse(stamp), nil
}

func (server) GetDate(context.Context, GetDateRequestObject) (GetDateResponseObject, error) {
	return GetDate200JSONResponse(types.Date{Time: stamp}), nil
}

func (server) GetUUID(context.Context, GetUUIDRequestObject) (GetUUIDResponseObject, error) {
	return GetUUID200JSONResponse(uuid.MustParse("6ba7b810-9dad-11d1-80b4-00c04fd430c8")), nil
}

func (server) GetRef(context.Context, GetRefRequestObject) (GetRefResponseObject, error) {
	return GetRef200JSONResponse{StampJSONResponse(stamp)}, nil
}

func (server) GetObject(context.Context, GetObjectRequestObject) (GetObjectResponseObject, error) {
	name := "x"
	return GetObject200JSONResponse{Name: &name}, nil
}

func get(t *testing.T, path string) string {
	t.Helper()
	app := fiber.New()
	RegisterHandlers(app, NewStrictHandler(server{}, nil))
	h := adaptor.FiberApp(app)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	require.Equal(t, http.StatusOK, rec.Code)
	return rec.Body.String()
}

func TestDirectResponseKeepsWrappedMarshalJSON(t *testing.T) {
	assert.JSONEq(t, `{"kind":"custom","name":"launch"}`, get(t, "/event"))
	assert.JSONEq(t, `{"kind":"ptr","name":"launch"}`, get(t, "/ptr"))
	assert.JSONEq(t, `"2026-12-05T01:02:03Z"`, get(t, "/time"))
	assert.JSONEq(t, `"2026-12-05"`, get(t, "/date"))
	assert.JSONEq(t, `"6ba7b810-9dad-11d1-80b4-00c04fd430c8"`, get(t, "/uuid"))
}

func TestComponentResponseKeepsWrappedMarshalJSON(t *testing.T) {
	assert.JSONEq(t, `"2026-12-05T01:02:03Z"`, get(t, "/ref"))
}

func TestInlineObjectIsUnchanged(t *testing.T) {
	assert.JSONEq(t, `{"name":"x"}`, get(t, "/object"))
}
