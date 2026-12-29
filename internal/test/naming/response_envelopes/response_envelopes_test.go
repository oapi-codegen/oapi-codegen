package namingresponseenvelopes

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type strictServer struct {
	response GetOutcomeResponseObject
}

func (s strictServer) GetOutcome(context.Context, GetOutcomeRequestObject) (GetOutcomeResponseObject, error) {
	return s.response, nil
}

func getOutcome(t *testing.T, response GetOutcomeResponseObject) *GetOutcomeResponse {
	t.Helper()
	srv := httptest.NewServer(Handler(NewStrictHandler(strictServer{response}, nil)))
	t.Cleanup(srv.Close)

	client, err := NewClientWithResponses(srv.URL)
	require.NoError(t, err)
	resp, err := client.GetOutcomeWithResponse(context.Background())
	require.NoError(t, err)
	return resp
}

// A response which shares its name with a schema: the resolver calls its model
// type OutcomeResponse, and the operation embeds its OutcomeJSONResponse
// envelope. The schema keeps the name Outcome.
func TestResponseSharingItsNameWithASchema(t *testing.T) {
	resp := getOutcome(t, GetOutcome200JSONResponse{OutcomeJSONResponse{Result: "done"}})

	assert.Equal(t, http.StatusOK, resp.StatusCode())
	assert.JSONEq(t, `{"result":"done"}`, string(resp.Body))
	require.NotNil(t, resp.JSON200)
	assert.Equal(t, OutcomeResponse{Result: "done"}, *resp.JSON200)

	resp = getOutcome(t, GetOutcome201JSONResponse(Outcome{Id: "o-1"}))

	assert.Equal(t, http.StatusCreated, resp.StatusCode())
	require.NotNil(t, resp.JSON201)
	assert.Equal(t, Outcome{Id: "o-1"}, *resp.JSON201)
}

// The same, where the response's content is the schema of that name.
func TestResponseWhoseContentIsTheSchemaOfItsName(t *testing.T) {
	resp := getOutcome(t, GetOutcome404JSONResponse{ErrorJSONResponse{Message: "no such outcome"}})

	assert.Equal(t, http.StatusNotFound, resp.StatusCode())
	assert.JSONEq(t, `{"message":"no such outcome"}`, string(resp.Body))
	require.NotNil(t, resp.JSON404)
	assert.Equal(t, Error{Message: "no such outcome"}, *resp.JSON404)
}

// From issue-2746: each JSON media type of a response has an envelope of its
// own, named after the component and the media type.
func TestResponseWithSeveralJSONMediaTypes(t *testing.T) {
	resp := getOutcome(t, GetOutcome400JSONResponse{BadRequestJSONResponse{Message: "bad id"}})

	assert.Equal(t, http.StatusBadRequest, resp.StatusCode())
	assert.Equal(t, "application/json", resp.HTTPResponse.Header.Get("Content-Type"))
	require.NotNil(t, resp.JSON400)
	assert.Equal(t, "bad id", resp.JSON400.Message)
	assert.Nil(t, resp.ApplicationproblemJSON400)

	resp = getOutcome(t, GetOutcome400ApplicationProblemPlusJSONResponse{
		BadRequestApplicationProblemPlusJSONResponse{Title: "Bad id"},
	})

	assert.Equal(t, http.StatusBadRequest, resp.StatusCode())
	assert.Equal(t, "application/problem+json", resp.HTTPResponse.Header.Get("Content-Type"))
	require.NotNil(t, resp.ApplicationproblemJSON400)
	assert.Equal(t, "Bad id", resp.ApplicationproblemJSON400.Title)
	assert.Nil(t, resp.JSON400)
}
