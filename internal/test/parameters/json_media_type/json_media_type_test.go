package parametersjsonmediatype

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type recordingServer struct {
	search     SearchParams
	header     SearchHeadersParams
	cookie     SearchCookiesParams
	pathFilter struct {
		Name *string `json:"name,omitempty"`
	}
	component       SearchComponentParams
	searchCalled    bool
	headerCalled    bool
	cookieCalled    bool
	pathCalled      bool
	componentCalled bool
}

func (s *recordingServer) Search(w http.ResponseWriter, r *http.Request, params SearchParams) {
	s.searchCalled = true
	s.search = params
	w.WriteHeader(http.StatusNoContent)
}

func (s *recordingServer) SearchHeaders(w http.ResponseWriter, r *http.Request, params SearchHeadersParams) {
	s.headerCalled = true
	s.header = params
	w.WriteHeader(http.StatusNoContent)
}

func (s *recordingServer) SearchCookies(w http.ResponseWriter, r *http.Request, params SearchCookiesParams) {
	s.cookieCalled = true
	s.cookie = params
	w.WriteHeader(http.StatusNoContent)
}

func (s *recordingServer) SearchPath(w http.ResponseWriter, r *http.Request, filter struct {
	Name *string `json:"name,omitempty"`
}) {
	s.pathCalled = true
	s.pathFilter = filter
	w.WriteHeader(http.StatusNoContent)
}

func (s *recordingServer) SearchComponent(w http.ResponseWriter, r *http.Request, params SearchComponentParams) {
	s.componentCalled = true
	s.component = params
	w.WriteHeader(http.StatusNoContent)
}

func TestGeneratedJSONParameterTypes(t *testing.T) {
	var params SearchParams
	_, filterIsString := any(params.Filter).(string)
	assert.False(t, filterIsString, "application/vnd.api+json query parameter must not be typed as string")
	_, jsonFilterIsString := any(params.JsonFilter).(string)
	assert.False(t, jsonFilterIsString)

	name := "typed"
	params.Filter.Name = &name
	params.JsonFilter.Name = &name
	require.NotNil(t, params.Filter.Name)
	assert.Equal(t, "typed", *params.Filter.Name)

	var header SearchHeadersParams
	_, headerIsString := any(header.XFilter).(string)
	assert.False(t, headerIsString)

	var cookie SearchCookiesParams
	_, cookieIsString := any(cookie.Filter).(string)
	assert.False(t, cookieIsString)

	var component SearchComponentParams
	assert.IsType(t, VendorFilter{}, component.Filter)

	var plain *string
	assert.IsType(t, plain, params.Plain)
}

func TestServerDecodesVendorJSONQueryObject(t *testing.T) {
	server := &recordingServer{}
	handler := Handler(server)

	req := httptest.NewRequest(http.MethodGet, "/search?filter="+url.QueryEscape(`{"name":"x"}`)+"&jsonFilter="+url.QueryEscape(`{"name":"y"}`), nil)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	require.Equal(t, http.StatusNoContent, rr.Code, rr.Body.String())
	require.True(t, server.searchCalled)
	require.NotNil(t, server.search.Filter.Name)
	assert.Equal(t, "x", *server.search.Filter.Name)
	require.NotNil(t, server.search.JsonFilter.Name)
	assert.Equal(t, "y", *server.search.JsonFilter.Name)
}

func TestServerDecodesVendorJSONHeaderCookieAndPathObjects(t *testing.T) {
	server := &recordingServer{}
	handler := Handler(server)

	headerReq := httptest.NewRequest(http.MethodGet, "/headers", nil)
	headerReq.Header.Set("X-Filter", `{"name":"header"}`)
	headerRR := httptest.NewRecorder()
	handler.ServeHTTP(headerRR, headerReq)
	require.Equal(t, http.StatusNoContent, headerRR.Code, headerRR.Body.String())
	require.True(t, server.headerCalled)
	require.NotNil(t, server.header.XFilter.Name)
	assert.Equal(t, "header", *server.header.XFilter.Name)

	cookieReq := httptest.NewRequest(http.MethodGet, "/cookies", nil)
	cookieReq.AddCookie(&http.Cookie{Name: "filter", Value: url.QueryEscape(`{"name":"cookie"}`)})
	cookieRR := httptest.NewRecorder()
	handler.ServeHTTP(cookieRR, cookieReq)
	require.Equal(t, http.StatusNoContent, cookieRR.Code, cookieRR.Body.String())
	require.True(t, server.cookieCalled)
	require.NotNil(t, server.cookie.Filter.Name)
	assert.Equal(t, "cookie", *server.cookie.Filter.Name)

	pathReq := httptest.NewRequest(http.MethodGet, "/objects/"+url.PathEscape(`{"name":"path"}`), nil)
	pathRR := httptest.NewRecorder()
	handler.ServeHTTP(pathRR, pathReq)
	require.Equal(t, http.StatusNoContent, pathRR.Code, pathRR.Body.String())
	require.True(t, server.pathCalled)
	require.NotNil(t, server.pathFilter.Name)
	assert.Equal(t, "path", *server.pathFilter.Name)
}

func TestServerDecodesComponentVendorJSONParameter(t *testing.T) {
	server := &recordingServer{}
	handler := Handler(server)

	req := httptest.NewRequest(http.MethodGet, "/components?filter="+url.QueryEscape(`{"name":"component"}`), nil)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	require.Equal(t, http.StatusNoContent, rr.Code, rr.Body.String())
	require.True(t, server.componentCalled)
	require.NotNil(t, server.component.Filter.Name)
	assert.Equal(t, "component", *server.component.Filter.Name)
}

func TestClientSendsVendorJSONQueryObject(t *testing.T) {
	name := "client"
	params := SearchParams{}
	params.Filter.Name = &name
	params.JsonFilter.Name = &name

	req, err := NewSearchRequest("https://localhost", &params)
	require.NoError(t, err)

	gotFilter := req.URL.Query().Get("filter")
	var decoded map[string]string
	require.NoError(t, json.Unmarshal([]byte(gotFilter), &decoded))
	assert.Equal(t, "client", decoded["name"])
}
