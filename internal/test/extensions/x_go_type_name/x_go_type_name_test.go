package xgotypename

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The package compiling is most of the test: every type named with
// x-go-type-name in the spec is used by several operations, and it would not
// compile if any of them were declared more than once.

// strictServer records what each operation was asked, and answers with the
// response it was given.
type strictServer struct {
	list    ListWidgetsResponseObject
	create  CreateWidgetResponseObject
	replace ReplaceWidgetResponseObject

	listed   *ListWidgetsRequestObject
	created  *CreateWidgetRequestObject
	replaced *ReplaceWidgetRequestObject
}

func (s *strictServer) ListWidgets(_ context.Context, request ListWidgetsRequestObject) (ListWidgetsResponseObject, error) {
	s.listed = &request
	return s.list, nil
}

func (s *strictServer) CreateWidget(_ context.Context, request CreateWidgetRequestObject) (CreateWidgetResponseObject, error) {
	s.created = &request
	return s.create, nil
}

func (s *strictServer) ReplaceWidget(_ context.Context, request ReplaceWidgetRequestObject) (ReplaceWidgetResponseObject, error) {
	s.replaced = &request
	return s.replace, nil
}

func (s *strictServer) DeleteWidget(context.Context, DeleteWidgetRequestObject) (DeleteWidgetResponseObject, error) {
	return DeleteWidget409FormdataResponse{FormProblemFormdataResponse{State: Archived}}, nil
}

func newClient(t *testing.T, server *strictServer) *ClientWithResponses {
	t.Helper()
	srv := httptest.NewServer(Handler(NewStrictHandler(server, nil)))
	t.Cleanup(srv.Close)

	client, err := NewClientWithResponses(srv.URL)
	require.NoError(t, err)
	return client
}

// From issue-2751: the nested types of a shared JSON response. The component,
// the envelope and the client's field all use the one ProblemCode and the one
// ProblemDetail, under each key the operations use the response with.
func TestSharedResponseTypesAreDeclaredOnce(t *testing.T) {
	field := "id"
	problem := ProblemJSONResponse{Code: MissingId, Detail: &ProblemDetail{Field: &field}}

	fallback := ListWidgetsdefaultJSONResponse{StatusCode: http.StatusTeapot}
	fallback.Body.Code = InvalidId

	for name, response := range map[string]ListWidgetsResponseObject{
		"400":     ListWidgets400JSONResponse{problem},
		"default": fallback,
	} {
		t.Run(name, func(t *testing.T) {
			resp, err := newClient(t, &strictServer{list: response}).ListWidgetsWithResponse(context.Background(), nil)
			require.NoError(t, err)

			var got *Problem
			switch name {
			case "400":
				assert.Equal(t, http.StatusBadRequest, resp.StatusCode())
				got = resp.JSON400
			default:
				assert.Equal(t, http.StatusTeapot, resp.StatusCode())
				got = resp.JSONDefault
			}
			require.NotNil(t, got)
			assert.True(t, got.Code.Valid())
		})
	}

	resp, err := newClient(t, &strictServer{create: CreateWidget400JSONResponse{problem}}).
		CreateWidgetWithResponse(context.Background(), nil, CreateWidgetJSONRequestBody{Kind: Gear})
	require.NoError(t, err)
	require.NotNil(t, resp.JSON400)
	assert.Equal(t, Problem{Code: MissingId, Detail: &ProblemDetail{Field: &field}}, *resp.JSON400)
}

// The root of a shared response.
func TestSharedResponseRootIsDeclaredOnce(t *testing.T) {
	next := "cursor-2"
	resp, err := newClient(t, &strictServer{list: ListWidgets200JSONResponse{PageJSONResponse{Next: &next}}}).
		ListWidgetsWithResponse(context.Background(), nil)
	require.NoError(t, err)

	require.NotNil(t, resp.JSON200)
	assert.Equal(t, WidgetPage{Next: &next}, *resp.JSON200)
}

// A shared request body and a shared parameter: the client sends the types and
// the server receives the same ones, in each operation that uses them. The
// parameter's own type keeps its property a string, and FilterSize is declared
// beside it, once.
func TestSharedRequestBodyAndParameterTypesAreDeclaredOnce(t *testing.T) {
	size := string(Large)
	server := &strictServer{create: CreateWidget200JSONResponse{}, replace: ReplaceWidget204Response{}}
	client := newClient(t, server)

	_, err := client.CreateWidgetWithResponse(context.Background(),
		&CreateWidgetParams{Filter: &Filter{Size: &size}}, CreateWidgetJSONRequestBody{Kind: Lever})
	require.NoError(t, err)
	_, err = client.ReplaceWidgetWithResponse(context.Background(), ReplaceWidgetJSONRequestBody{Kind: Gear})
	require.NoError(t, err)

	require.NotNil(t, server.created)
	require.NotNil(t, server.created.Body)
	assert.Equal(t, Lever, server.created.Body.Kind)
	require.NotNil(t, server.created.Params.Filter)
	require.NotNil(t, server.created.Params.Filter.Size)
	assert.Equal(t, string(Large), *server.created.Params.Filter.Size)
	assert.True(t, FilterSize(*server.created.Params.Filter.Size).Valid())

	require.NotNil(t, server.replaced)
	require.NotNil(t, server.replaced.Body)
	assert.Equal(t, Gear, server.replaced.Body.Kind)
}

// A shared form response: the strict server's envelope for the component uses
// the type which the operations declare.
func TestSharedFormResponseTypeIsDeclaredOnce(t *testing.T) {
	resp, err := newClient(t, &strictServer{}).DeleteWidget(context.Background())
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)

	assert.Equal(t, http.StatusConflict, resp.StatusCode)
	assert.Equal(t, "state=archived", string(body))

	replaced := ReplaceWidget409FormdataResponse{FormProblemFormdataResponse{State: Locked}}
	assert.True(t, replaced.State.Valid())
}

// A shared XML response: two operations type it, each for itself, and both use
// the one XmlProblemSeverity.
func TestSharedXMLResponseTypeIsDeclaredOnce(t *testing.T) {
	severity := Major
	var created CreateWidgetResponse
	created.XML406 = &struct {
		Severity *XmlProblemSeverity `json:"severity,omitempty"`
	}{Severity: &severity}
	var replaced ReplaceWidgetResponse
	replaced.XML406 = &struct {
		Severity *XmlProblemSeverity `json:"severity,omitempty"`
	}{Severity: &severity}

	assert.True(t, created.XML406.Severity.Valid())
	assert.True(t, replaced.XML406.Severity.Valid())
	assert.False(t, XmlProblemSeverity("other").Valid())
}
