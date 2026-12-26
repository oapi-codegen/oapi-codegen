package nested_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/oapi-codegen/oapi-codegen/v2/internal/test/references/nested"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type server struct {
	invoice nested.Invoice
}

func (s *server) CreateInvoice(w http.ResponseWriter, r *http.Request, params nested.CreateInvoiceParams) {
	var body nested.CreateInvoice
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	body.Address.City += " via " + *body.BillingCity + ", " + *body.ShippingCity + " and " + *params.City
	s.invoice = nested.Invoice{Id: uuid.New(), Status: body.Status, Address: body.Address}
	s.invoice.Lines = append(s.invoice.Lines, body.FirstLine)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(s.invoice)
}

func (s *server) ListLines(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	if id != s.invoice.Id {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(s.invoice.Lines)
}

func TestNestedRefsBetweenClientAndServer(t *testing.T) {
	ts := httptest.NewServer(nested.Handler(&server{}))
	defer ts.Close()
	client, err := nested.NewClientWithResponses(ts.URL)
	require.NoError(t, err)

	bonn, kiel, jena := "Bonn", "Kiel", "Jena"
	request := nested.CreateInvoice{Status: nested.Paid, Address: nested.Address{City: "Ulm"}, BillingCity: &bonn, ShippingCity: &kiel}
	request.FirstLine.Text = "coffee"
	request.FirstLine.Amount = 3
	created, err := client.CreateInvoiceWithResponse(t.Context(), &nested.CreateInvoiceParams{City: &jena}, request)
	require.NoError(t, err)
	require.NotNil(t, created.JSON200)
	assert.Equal(t, nested.Paid, created.JSON200.Status)
	assert.Equal(t, "Ulm via Bonn, Kiel and Jena", created.JSON200.Address.City)

	lines, err := client.ListLinesWithResponse(t.Context(), created.JSON200.Id)
	require.NoError(t, err)
	require.NotNil(t, lines.JSON200)
	assert.Equal(t, created.JSON200.Lines, *lines.JSON200)
}

func TestEmbeddedSpecHasNoNestedRefs(t *testing.T) {
	spec, err := nested.GetSpec()
	require.NoError(t, err)
	address := spec.Components.Schemas["CreateInvoice"].Value.Properties["address"]
	assert.Equal(t, "#/components/schemas/Address", address.Ref)
	assert.Empty(t, spec.Components.Schemas["CreateInvoice"].Value.Properties["billingCity"].Ref)
}
