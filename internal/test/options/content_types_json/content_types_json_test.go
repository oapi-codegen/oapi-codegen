package optionscontenttypesjson

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Compile-time checks: everything declared for application/x-thing is typed
// by its schema, and named with JSON, the short name of its key.
var (
	_ PostThingJSONRequestBody  = Thing{}
	_ PostThing200JSONResponse  = PostThing200JSONResponse(Things{})
	_ Thing                     = PostThingParams{}.Filter
	_ *Trace                    = PostThingParams{}.XTrace
	_ Trace                     = Thing{}
	_ *PostThingJSONRequestBody = PostThingRequestObject{}.Body
	_ *Things                   = PostThingResponse{}.JSON200
)

type server struct{}

func (s *server) PostThing(_ context.Context, request PostThingRequestObject) (PostThingResponseObject, error) {
	return PostThing200JSONResponse{
		Body:   *request.Body,
		Filter: request.Params.Filter,
		Trace:  request.Params.XTrace,
	}, nil
}

func (s *server) PutWidget(_ context.Context, request PutWidgetRequestObject) (PutWidgetResponseObject, error) {
	if request.WidgetBody != nil {
		return PutWidget200WidgetResponse(*request.WidgetBody), nil
	}
	return PutWidget200JSONResponse(*request.JSONBody), nil
}

// A request made by the generated client reaches the handler of the
// generated strict server, and its response the caller, with the body, both
// parameters and the response decoded from JSON.
func TestRoundTrip(t *testing.T) {
	var requestContentType string
	handler := Handler(NewStrictHandler(&server{}, nil))
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestContentType = r.Header.Get("Content-Type")
		handler.ServeHTTP(w, r)
	}))
	defer ts.Close()

	client, err := NewClientWithResponses(ts.URL)
	require.NoError(t, err)

	trace := Trace{Name: "trace"}
	rsp, err := client.PostThingWithJSONBodyWithResponse(context.Background(),
		&PostThingParams{Filter: Thing{Name: "filter"}, XTrace: &trace},
		PostThingJSONRequestBody{Name: "body"})
	require.NoError(t, err)

	require.Equal(t, http.StatusOK, rsp.StatusCode(), string(rsp.Body))
	assert.Equal(t, "application/x-thing", requestContentType)
	assert.Equal(t, "application/x-thing", rsp.HTTPResponse.Header.Get("Content-Type"))
	assert.JSONEq(t, `{"body":{"name":"body"},"filter":{"name":"filter"},"trace":{"name":"trace"}}`, string(rsp.Body))
	require.NotNil(t, rsp.JSON200)
	assert.Equal(t, Things{
		Body:   Thing{Name: "body"},
		Filter: Thing{Name: "filter"},
		Trace:  &trace,
	}, *rsp.JSON200)
}

// The server decodes what it is sent as JSON, so it refuses what is not.
func TestServerRefusesWhatIsNotJSON(t *testing.T) {
	handler := Handler(NewStrictHandler(&server{}, nil))

	for name, req := range map[string]*http.Request{
		"body":      httptest.NewRequest(http.MethodPost, `/things?filter={"name":"f"}`, strings.NewReader("not json")),
		"parameter": httptest.NewRequest(http.MethodPost, "/things?filter=notjson", strings.NewReader(`{"name":"b"}`)),
	} {
		t.Run(name, func(t *testing.T) {
			req.Header.Set("Content-Type", "application/x-thing")
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			assert.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
		})
	}
}

// The client looks for the response by its media type. Parameters and case do
// not matter, and another media type is not it for containing its name.
func TestClientFindsTheResponseByItsMediaType(t *testing.T) {
	for contentType, decoded := range map[string]bool{
		"application/x-thing":                true,
		"application/x-thing; charset=utf-8": true,
		"application/x-thing;charset=utf-8":  true,
		"Application/X-Thing":                true,
		"application/x-thing-v2":             false,
		"application/x-thingamajig":          false,
		"text/plain":                         false,
	} {
		t.Run(contentType, func(t *testing.T) {
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", contentType)
				_, _ = w.Write([]byte(`{"body":{"name":"body"},"filter":{"name":"filter"}}`))
			}))
			defer ts.Close()

			client, err := NewClientWithResponses(ts.URL)
			require.NoError(t, err)

			rsp, err := client.PostThingWithJSONBodyWithResponse(context.Background(),
				&PostThingParams{Filter: Thing{Name: "filter"}},
				PostThingJSONRequestBody{Name: "body"})
			require.NoError(t, err)
			require.Equal(t, http.StatusOK, rsp.StatusCode())

			if !decoded {
				assert.Nil(t, rsp.JSON200)
				return
			}
			require.NotNil(t, rsp.JSON200)
			assert.Equal(t, Things{Body: Thing{Name: "body"}, Filter: Thing{Name: "filter"}}, *rsp.JSON200)
		})
	}
}

// application/x-widget is JSON by the +json marker on its key, under a short
// name of its own. So one request body and one response can have it and
// application/json both: each has its type, its client method and its field.
func TestOwnShortNameNextToApplicationJSON(t *testing.T) {
	var requestContentType string
	handler := Handler(NewStrictHandler(&server{}, nil))
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestContentType = r.Header.Get("Content-Type")
		handler.ServeHTTP(w, r)
	}))
	defer ts.Close()

	client, err := NewClientWithResponses(ts.URL)
	require.NoError(t, err)

	t.Run("application/x-widget", func(t *testing.T) {
		rsp, err := client.PutWidgetWithWidgetBodyWithResponse(context.Background(), PutWidgetWidgetRequestBody{Name: "widget"})
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, rsp.StatusCode(), string(rsp.Body))
		assert.Equal(t, "application/x-widget", requestContentType)
		assert.Equal(t, "application/x-widget", rsp.HTTPResponse.Header.Get("Content-Type"))
		require.NotNil(t, rsp.Widget200)
		assert.Equal(t, Widget{Name: "widget"}, *rsp.Widget200)
		assert.Nil(t, rsp.JSON200)
	})

	t.Run("application/json", func(t *testing.T) {
		rsp, err := client.PutWidgetWithResponse(context.Background(), PutWidgetJSONRequestBody{Name: "widget"})
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, rsp.StatusCode(), string(rsp.Body))
		assert.Equal(t, "application/json", requestContentType)
		assert.Equal(t, "application/json", rsp.HTTPResponse.Header.Get("Content-Type"))
		require.NotNil(t, rsp.JSON200)
		assert.Equal(t, Widget{Name: "widget"}, *rsp.JSON200)
		assert.Nil(t, rsp.Widget200)
	})

	// Declaring application/x-widget as JSON does not change how the
	// application/json response is found: by "json" in the Content-Type,
	// as when it is the only JSON media type.
	t.Run("application/json; charset=utf-8", func(t *testing.T) {
		other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			_, _ = w.Write([]byte(`{"name":"widget"}`))
		}))
		defer other.Close()

		client, err := NewClientWithResponses(other.URL)
		require.NoError(t, err)
		rsp, err := client.PutWidgetWithResponse(context.Background(), PutWidgetJSONRequestBody{Name: "widget"})
		require.NoError(t, err)
		require.NotNil(t, rsp.JSON200)
		assert.Equal(t, Widget{Name: "widget"}, *rsp.JSON200)
		assert.Nil(t, rsp.Widget200)
	})

	// Among several JSON media types too, the response is looked for by its
	// media type, whatever its parameters and its case.
	for _, contentType := range []string{"application/x-widget; charset=utf-8", "Application/X-Widget"} {
		t.Run(contentType, func(t *testing.T) {
			other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", contentType)
				_, _ = w.Write([]byte(`{"name":"widget"}`))
			}))
			defer other.Close()

			client, err := NewClientWithResponses(other.URL)
			require.NoError(t, err)
			rsp, err := client.PutWidgetWithWidgetBodyWithResponse(context.Background(), PutWidgetWidgetRequestBody{Name: "widget"})
			require.NoError(t, err)
			require.NotNil(t, rsp.Widget200)
			assert.Nil(t, rsp.JSON200)
		})
	}
}
