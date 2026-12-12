package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-provider-artie/internal/openapi"
)

func buildStateWithUUID(t *testing.T, ctx context.Context, r resource.Resource, resourceUUID string) tfsdk.State {
	t.Helper()
	var schemaResp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError())

	objType, ok := schemaResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	require.True(t, ok)

	vals := make(map[string]tftypes.Value, len(objType.AttributeTypes))
	for name, attrType := range objType.AttributeTypes {
		if name == "uuid" {
			vals[name] = tftypes.NewValue(tftypes.String, resourceUUID)
			continue
		}
		vals[name] = tftypes.NewValue(attrType, nil)
	}

	return tfsdk.State{
		Schema: schemaResp.Schema,
		Raw:    tftypes.NewValue(objType, vals),
	}
}

func TestReadRemovesResourceOnNotFound(t *testing.T) {
	ctx := context.Background()
	testUUID := "11111111-1111-1111-1111-111111111111"

	newServer := func(t *testing.T, statusCode int) *openapi.ClientWithResponses {
		t.Helper()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(statusCode)
			_, _ = w.Write([]byte(`{"error": "not found"}`))
		}))
		t.Cleanup(server.Close)
		client, err := openapi.NewClientWithResponses(server.URL)
		require.NoError(t, err)
		return client
	}

	cases := []struct {
		name        string
		newResource func(*openapi.ClientWithResponses) resource.Resource
	}{
		{"connector", func(c *openapi.ClientWithResponses) resource.Resource { return &ConnectorResource{client: c} }},
		{"source_reader", func(c *openapi.ClientWithResponses) resource.Resource { return &SourceReaderResource{client: c} }},
		{"pipeline", func(c *openapi.ClientWithResponses) resource.Resource { return &PipelineResource{client: c} }},
		{"private_link", func(c *openapi.ClientWithResponses) resource.Resource { return &PrivateLinkResource{client: c} }},
		{"ssh_tunnel", func(c *openapi.ClientWithResponses) resource.Resource { return &SSHTunnelResource{client: c} }},
		{"encryption_key", func(c *openapi.ClientWithResponses) resource.Resource { return &EncryptionKeyResource{client: c} }},
		{"column_hashing_salt", func(c *openapi.ClientWithResponses) resource.Resource { return &ColumnHashingSaltResource{client: c} }},
	}

	for _, tc := range cases {
		t.Run(tc.name+"/404_removes_state", func(t *testing.T) {
			r := tc.newResource(newServer(t, http.StatusNotFound))
			state := buildStateWithUUID(t, ctx, r, testUUID)
			resp := resource.ReadResponse{State: state}

			r.Read(ctx, resource.ReadRequest{State: state}, &resp)

			assert.False(t, resp.Diagnostics.HasError())
			assert.True(t, resp.State.Raw.IsNull(), "expected 404 to remove resource from state")
		})

		t.Run(tc.name+"/500_returns_error", func(t *testing.T) {
			r := tc.newResource(newServer(t, http.StatusInternalServerError))
			state := buildStateWithUUID(t, ctx, r, testUUID)
			resp := resource.ReadResponse{State: state}

			r.Read(ctx, resource.ReadRequest{State: state}, &resp)

			assert.True(t, resp.Diagnostics.HasError())
			assert.False(t, resp.State.Raw.IsNull(), "expected 500 to preserve state")
		})
	}
}
