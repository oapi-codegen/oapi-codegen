package responsesnonjsonnestedtypes

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The generator emitted the constants and the Valid method of an enum nested
// in an XML, YAML or HAL+JSON response without declaring the enum's type, so
// the package did not compile (issue #2750). These tests exist primarily to
// prove that it does: they would not type-check if the client's response
// fields named a type which is not declared.

func TestClientResponseFieldsUseDeclaredEnums(t *testing.T) {
	code := InvalidId
	reason := QueueFull
	kind := User
	field := ListThings422HALJSONResponseBodyFieldName
	severity := High

	var resp ListThingsResponse
	resp.XML400 = &struct {
		Code *ListThings400XMLResponseBodyCode `json:"code,omitempty"`
	}{Code: &code}
	resp.HALJSON422 = &struct {
		Field *ListThings422HALJSONResponseBodyField `json:"field,omitempty"`
	}{Field: &field}
	resp.XML500 = &struct {
		Severity *ListThings500XMLResponseBodySeverity `json:"severity,omitempty"`
	}{Severity: &severity}

	assert.True(t, resp.XML400.Code.Valid())
	assert.True(t, resp.HALJSON422.Field.Valid())
	assert.True(t, resp.XML500.Severity.Valid())
	assert.True(t, reason.Valid())
	assert.True(t, kind.Valid())
	assert.False(t, ListThings400XMLResponseBodyCode("other").Valid())
}

// A callback operation's response types are declared like a path operation's.
func TestCallbackResponseEnumIsDeclared(t *testing.T) {
	assert.True(t, Rejected.Valid())
	assert.False(t, ThingCreated400XMLResponseBodyProblem("other").Valid())
}

// A nested oneOf and a nested object with additionalProperties have methods as
// well as a type; both must be usable.
func TestNestedUnionAndAdditionalPropertiesAreDeclared(t *testing.T) {
	text := "locked by another job"
	var detail ListThings409YAMLResponseBody_Detail
	require.NoError(t, detail.FromListThings409YAMLResponseBodyDetail0(ListThings409YAMLResponseBodyDetail0{Text: &text}))

	got, err := detail.AsListThings409YAMLResponseBodyDetail0()
	require.NoError(t, err)
	require.NotNil(t, got.Text)
	assert.Equal(t, text, *got.Text)

	var extra ListThings409YAMLResponseBody_Extra
	extra.Set("attempts", 3)
	attempts, found := extra.Get("attempts")
	assert.True(t, found)
	assert.Equal(t, 3, attempts)
}

// From issue-2774: the client's response struct pointed an XML, YAML or
// HAL+JSON response whose root is a union, or has additionalProperties, at a
// type which nothing declared. These would not type-check without the types.
func TestClientResponseRootsAreDeclared(t *testing.T) {
	label := "primary"
	var xmlRoot GetRoots200XMLResponseBody
	require.NoError(t, xmlRoot.FromGetRoots200XMLResponseBody0(GetRoots200XMLResponseBody0{Label: &label}))

	var yamlRoot GetRoots201YAMLResponseBody
	yamlRoot.Set("retries", 2)

	resp := GetRootsResponse{XML200: &xmlRoot, YAML201: &yamlRoot}

	labelled, err := resp.XML200.AsGetRoots200XMLResponseBody0()
	require.NoError(t, err)
	require.NotNil(t, labelled.Label)
	assert.Equal(t, label, *labelled.Label)

	retries, found := resp.YAML201.Get("retries")
	assert.True(t, found)
	assert.Equal(t, 2, retries)
}

// strictServer answers each operation with the response it was given.
type strictServer struct {
	roots       GetRootsResponseObject
	submissions ListSubmissionsResponseObject
	submission  CreateSubmissionResponseObject
}

func (s strictServer) GetRoots(context.Context, GetRootsRequestObject) (GetRootsResponseObject, error) {
	return s.roots, nil
}

func (s strictServer) ListSubmissions(context.Context, ListSubmissionsRequestObject) (ListSubmissionsResponseObject, error) {
	return s.submissions, nil
}

func (s strictServer) CreateSubmission(context.Context, CreateSubmissionRequestObject) (CreateSubmissionResponseObject, error) {
	return s.submission, nil
}

func (strictServer) ListThings(context.Context, ListThingsRequestObject) (ListThingsResponseObject, error) {
	return nil, nil
}

func (strictServer) CreateThing(context.Context, CreateThingRequestObject) (CreateThingResponseObject, error) {
	return nil, nil
}

func newClient(t *testing.T, server strictServer) *ClientWithResponses {
	t.Helper()
	srv := httptest.NewServer(Handler(NewStrictHandler(server, nil)))
	t.Cleanup(srv.Close)

	client, err := NewClientWithResponses(srv.URL)
	require.NoError(t, err)
	return client
}

// A HAL+JSON root is declared under the server's name for it and under the
// client's. The server writes one and the client reads the other.
func TestClientReadsHALJSONRoot(t *testing.T) {
	href := "/things/1"
	var sent GetRoots202ApplicationHalPlusJSONResponseBody
	require.NoError(t, sent.FromGetRoots202ApplicationHalPlusJSONResponseBody0(GetRoots202ApplicationHalPlusJSONResponseBody0{Href: &href}))

	client := newClient(t, strictServer{roots: GetRoots202ApplicationHalPlusJSONResponse(sent)})
	resp, err := client.GetRootsWithResponse(context.Background())
	require.NoError(t, err)

	assert.Equal(t, http.StatusAccepted, resp.StatusCode())
	require.NotNil(t, resp.HALJSON202)
	link, err := resp.HALJSON202.AsGetRoots202HALJSONResponseBody0()
	require.NoError(t, err)
	require.NotNil(t, link.Href)
	assert.Equal(t, href, *link.Href)
}

// From issue-2749: the envelope of a shared form response named its nested
// types after the component, and nothing declared them. Two operations use the
// response and both write it through the same envelope.
func TestSharedFormResponseUsesDeclaredTypes(t *testing.T) {
	envelope := FormFailureFormdataResponse{Cause: FormFailureFormdataResponseBodyCauseExpired}
	assert.True(t, envelope.Cause.Valid())
	assert.False(t, FormFailureFormdataResponseBodyCause("other").Valid())

	client := newClient(t, strictServer{
		submissions: ListSubmissions400FormdataResponse{envelope},
		submission:  CreateSubmission400FormdataResponse{envelope},
	})

	listed, err := client.ListSubmissions(context.Background())
	require.NoError(t, err)
	defer func() { _ = listed.Body.Close() }()
	created, err := client.CreateSubmission(context.Background())
	require.NoError(t, err)
	defer func() { _ = created.Body.Close() }()

	for _, resp := range []*http.Response{listed, created} {
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
		assert.Equal(t, "application/x-www-form-urlencoded", resp.Header.Get("Content-Type"))
		assert.Equal(t, "cause=expired", string(body))
	}
}

// The union and the object with additionalProperties nested in the shared form
// response have their methods as well as their types.
func TestSharedFormResponseNestedTypesHaveMethods(t *testing.T) {
	var hint FormFailureFormdataResponseBody_Hint
	require.NoError(t, hint.FromFormFailureFormdataResponseBodyHint0("renew the token"))
	text, err := hint.AsFormFailureFormdataResponseBodyHint0()
	require.NoError(t, err)
	assert.Equal(t, "renew the token", text)

	var limits FormFailureFormdataResponseBody_Limits
	limits.Set("perMinute", 60)
	perMinute, found := limits.Get("perMinute")
	assert.True(t, found)
	assert.Equal(t, 60, perMinute)

	envelope := FormFailureFormdataResponse{Hint: &hint, Limits: &limits}
	assert.Same(t, &hint, envelope.Hint)
	assert.Same(t, &limits, envelope.Limits)
}

// The same holds for the text body of a shared response.
func TestSharedTextResponseUsesDeclaredTypes(t *testing.T) {
	level := TextFailureTextResponseBodyLevelFatal
	assert.True(t, level.Valid())

	client := newClient(t, strictServer{
		submissions: ListSubmissions406TextResponse(TextFailureTextResponse{Level: &level}),
	})
	resp, err := client.ListSubmissions(context.Background())
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	assert.Equal(t, http.StatusNotAcceptable, resp.StatusCode)
	assert.Equal(t, "text/plain", resp.Header.Get("Content-Type"))
}

// Each operation still has a copy of the shared response's nested enum under a
// name of its own, with constants of its own.
func TestOperationsKeepTheirCopiesOfSharedResponseEnums(t *testing.T) {
	assert.True(t, ListSubmissions400FormdataResponseBodyCauseExpired.Valid())
	assert.True(t, CreateSubmission400FormdataResponseBodyCauseRevoked.Valid())
	assert.True(t, Warning.Valid())
}
