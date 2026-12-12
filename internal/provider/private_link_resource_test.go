package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-provider-artie/internal/lib"
	"terraform-provider-artie/internal/openapi"
	"terraform-provider-artie/internal/provider/tfmodels"
)

func TestValidatePrivateLinkConfig(t *testing.T) {
	awsAZIDs := types.ListValueMust(types.StringType, []attr.Value{types.StringValue("use1-az1")})
	{
		// AWS target.
		diags := validatePrivateLinkConfig(tfmodels.PrivateLink{
			VpcServiceName:          types.StringValue("com.amazonaws.vpce.us-east-1.vpce-svc-1234567890abcdef0"),
			AzIDs:                   awsAZIDs,
			PrivateLinkServiceAlias: types.StringNull(),
		})
		assert.False(t, diags.HasError())
	}
	{
		// Azure target.
		diags := validatePrivateLinkConfig(tfmodels.PrivateLink{
			VpcServiceName:          types.StringNull(),
			AzIDs:                   types.ListNull(types.StringType),
			PrivateLinkServiceAlias: types.StringValue("my-pls.abc-123.eastus.azure.privatelinkservice"),
		})
		assert.False(t, diags.HasError())
	}
	{
		// No target.
		diags := validatePrivateLinkConfig(tfmodels.PrivateLink{
			VpcServiceName:          types.StringNull(),
			AzIDs:                   types.ListNull(types.StringType),
			PrivateLinkServiceAlias: types.StringNull(),
		})
		assert.Equal(t, 2, diags.ErrorsCount())
	}
	{
		// Half the AWS target.
		diags := validatePrivateLinkConfig(tfmodels.PrivateLink{
			VpcServiceName:          types.StringValue("com.amazonaws.vpce.us-east-1.vpce-svc-1234567890abcdef0"),
			AzIDs:                   types.ListNull(types.StringType),
			PrivateLinkServiceAlias: types.StringNull(),
		})
		assert.Equal(t, 1, diags.ErrorsCount())
		assert.Contains(t, diags.Errors()[0].Detail(), "`az_ids` is required")
	}
	{
		// Both targets.
		diags := validatePrivateLinkConfig(tfmodels.PrivateLink{
			VpcServiceName:          types.StringValue("com.amazonaws.vpce.us-east-1.vpce-svc-1234567890abcdef0"),
			AzIDs:                   awsAZIDs,
			PrivateLinkServiceAlias: types.StringValue("my-pls.abc-123.eastus.azure.privatelinkservice"),
		})
		assert.Equal(t, 2, diags.ErrorsCount())
	}
	{
		// Alias with only az_ids.
		diags := validatePrivateLinkConfig(tfmodels.PrivateLink{
			VpcServiceName:          types.StringNull(),
			AzIDs:                   awsAZIDs,
			PrivateLinkServiceAlias: types.StringValue("my-pls.abc-123.eastus.azure.privatelinkservice"),
		})
		assert.Equal(t, 1, diags.ErrorsCount())
		assert.Contains(t, diags.Errors()[0].Detail(), "`az_ids` is for AWS")
	}
	{
		// Legacy AWS link written with no AZ IDs.
		diags := validatePrivateLinkConfig(tfmodels.PrivateLink{
			VpcServiceName:          types.StringValue("com.amazonaws.vpce.us-east-1.vpce-svc-1234567890abcdef0"),
			AzIDs:                   types.ListValueMust(types.StringType, []attr.Value{}),
			PrivateLinkServiceAlias: types.StringNull(),
		})
		assert.False(t, diags.HasError())
	}
	{
		// An empty alias counts as unset, so an AWS config doesn't get a conflict error (the attribute validator rejects "").
		diags := validatePrivateLinkConfig(tfmodels.PrivateLink{
			VpcServiceName:          types.StringValue("com.amazonaws.vpce.us-east-1.vpce-svc-1234567890abcdef0"),
			AzIDs:                   awsAZIDs,
			PrivateLinkServiceAlias: types.StringValue(""),
		})
		assert.False(t, diags.HasError())
	}
	{
		// Unknown values (e.g. from another resource) are checked later.
		diags := validatePrivateLinkConfig(tfmodels.PrivateLink{
			VpcServiceName:          types.StringNull(),
			AzIDs:                   types.ListNull(types.StringType),
			PrivateLinkServiceAlias: types.StringUnknown(),
		})
		assert.False(t, diags.HasError())
	}
}

func TestTrimmedNonEmptyString(t *testing.T) {
	validate := func(value string) bool {
		resp := &validator.StringResponse{}
		trimmedNonEmptyString.ValidateString(t.Context(), validator.StringRequest{Path: path.Root("x"), ConfigValue: types.StringValue(value)}, resp)
		return resp.Diagnostics.HasError()
	}
	{
		// Valid values.
		assert.False(t, validate("my-pls.abc-123.eastus.azure.privatelinkservice"))
		assert.False(t, validate("a"))
	}
	{
		// Empty.
		assert.True(t, validate(""))
	}
	{
		// Leading or trailing whitespace, which the API would trim.
		assert.True(t, validate(" my-pls"))
		assert.True(t, validate("my-pls\n"))
		assert.True(t, validate("my-pls "))
	}
}

func buildPrivateLinkPlan(t *testing.T, ctx context.Context, r *PrivateLinkResource) (tfsdk.Plan, tfsdk.State) {
	t.Helper()
	var schemaResp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError())

	objType, ok := schemaResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	require.True(t, ok)

	planVals := make(map[string]tftypes.Value, len(objType.AttributeTypes))
	for name, attrType := range objType.AttributeTypes {
		planVals[name] = tftypes.NewValue(attrType, nil)
	}
	planVals["name"] = tftypes.NewValue(tftypes.String, "test-pl")
	planVals["vpc_service_name"] = tftypes.NewValue(tftypes.String, "com.amazonaws.vpce.us-east-1.vpce-svc-1234567890abcdef0")
	planVals["az_ids"] = tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, []tftypes.Value{
		tftypes.NewValue(tftypes.String, "use1-az1"),
	})

	plan := tfsdk.Plan{
		Schema: schemaResp.Schema,
		Raw:    tftypes.NewValue(objType, planVals),
	}
	state := tfsdk.State{
		Schema: schemaResp.Schema,
		Raw:    tftypes.NewValue(objType, nil),
	}
	return plan, state
}

func TestPrivateLinkCreateWaitsForDNS(t *testing.T) {
	ctx := context.Background()
	plUUID := uuid.MustParse("22222222-2222-2222-2222-222222222222")
	makeConn := func(status, dns string, vpcEndpointID, provErr *string) openapi.PayloadsPrivateLinkConnection {
		return openapi.PayloadsPrivateLinkConnection{
			Uuid:                plUUID,
			Name:                "test-pl",
			VpcServiceName:      "com.amazonaws.vpce.us-east-1.vpce-svc-1234567890abcdef0",
			AvailabilityZoneIds: []string{"use1-az1"},
			Region:              "us-east-1",
			Provider:            openapi.EnumsCloudProviderAws,
			Status:              openapi.EnumsPrivateLinkConnectionStatus(status),
			DnsEntry:            dns,
			VpcEndpointId:       vpcEndpointID,
			ProvisioningError:   provErr,
		}
	}

	t.Run("polls_under_review_until_pending_acceptance_with_dns_entry", func(t *testing.T) {
		var gets atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if req.Method == http.MethodPost {
				_ = json.NewEncoder(w).Encode(makeConn("under review", "", nil, nil))
				return
			}
			n := gets.Add(1)
			if n < 3 {
				_ = json.NewEncoder(w).Encode(makeConn("under review", "", nil, nil))
				return
			}
			_ = json.NewEncoder(w).Encode(makeConn("pending acceptance", "vpce-12345.us-east-1.vpce.amazonaws.com", lib.ToPtr("vpce-12345"), nil))
		}))
		t.Cleanup(server.Close)

		client, err := openapi.NewClientWithResponses(server.URL)
		require.NoError(t, err)
		r := &PrivateLinkResource{client: client, pollInterval: time.Millisecond, readyTimeout: 5 * time.Second}
		plan, state := buildPrivateLinkPlan(t, ctx, r)
		resp := resource.CreateResponse{State: state}

		r.Create(ctx, resource.CreateRequest{Plan: plan}, &resp)

		require.False(t, resp.Diagnostics.HasError())
		assert.Equal(t, 0, resp.Diagnostics.WarningsCount())
		assert.Equal(t, int32(3), gets.Load())

		var got tfmodels.PrivateLink
		require.False(t, resp.State.Get(ctx, &got).HasError())
		assert.Equal(t, "pending acceptance", got.Status.ValueString())
		assert.Equal(t, "vpce-12345.us-east-1.vpce.amazonaws.com", got.DnsEntry.ValueString())
		assert.Equal(t, "vpce-12345", got.VpcEndpointID.ValueString())
	})

	t.Run("under_review_timeout_saves_state_with_warning_no_error", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(makeConn("under review", "", nil, nil))
		}))
		t.Cleanup(server.Close)

		client, err := openapi.NewClientWithResponses(server.URL)
		require.NoError(t, err)
		r := &PrivateLinkResource{client: client, pollInterval: time.Millisecond, readyTimeout: 5 * time.Millisecond}
		plan, state := buildPrivateLinkPlan(t, ctx, r)
		resp := resource.CreateResponse{State: state}

		r.Create(ctx, resource.CreateRequest{Plan: plan}, &resp)

		require.False(t, resp.Diagnostics.HasError())
		require.Equal(t, 1, resp.Diagnostics.WarningsCount())
		assert.Contains(t, resp.Diagnostics.Warnings()[0].Detail(), "under review")
		assert.Contains(t, resp.Diagnostics.Warnings()[0].Detail(), "empty dns_entry")
		assert.False(t, resp.State.Raw.IsNull())

		var got tfmodels.PrivateLink
		require.False(t, resp.State.Get(ctx, &got).HasError())
		assert.Equal(t, plUUID.String(), got.UUID.ValueString())
		assert.Equal(t, "under review", got.Status.ValueString())
	})

	t.Run("errored_status_returns_error_with_provisioning_error", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if req.Method == http.MethodPost {
				_ = json.NewEncoder(w).Encode(makeConn("under review", "", nil, nil))
				return
			}
			_ = json.NewEncoder(w).Encode(makeConn("errored", "", nil, lib.ToPtr("service rejected endpoint")))
		}))
		t.Cleanup(server.Close)

		client, err := openapi.NewClientWithResponses(server.URL)
		require.NoError(t, err)
		r := &PrivateLinkResource{client: client, pollInterval: time.Millisecond, readyTimeout: 5 * time.Second}
		plan, state := buildPrivateLinkPlan(t, ctx, r)
		resp := resource.CreateResponse{State: state}

		r.Create(ctx, resource.CreateRequest{Plan: plan}, &resp)

		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "service rejected endpoint")
		assert.False(t, resp.State.Raw.IsNull())
	})

	t.Run("declined_status_returns_error_and_records_state", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if req.Method == http.MethodPost {
				_ = json.NewEncoder(w).Encode(makeConn("under review", "", nil, nil))
				return
			}
			_ = json.NewEncoder(w).Encode(makeConn("declined", "", nil, nil))
		}))
		t.Cleanup(server.Close)

		client, err := openapi.NewClientWithResponses(server.URL)
		require.NoError(t, err)
		r := &PrivateLinkResource{client: client, pollInterval: time.Millisecond, readyTimeout: 5 * time.Second}
		plan, state := buildPrivateLinkPlan(t, ctx, r)
		resp := resource.CreateResponse{State: state}

		r.Create(ctx, resource.CreateRequest{Plan: plan}, &resp)

		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), `"declined"`)
		assert.False(t, resp.State.Raw.IsNull())
	})

	t.Run("context_cancellation_saves_state_with_warning_no_error", func(t *testing.T) {
		cancelCtx, cancel := context.WithCancel(ctx)
		var gets atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if req.Method == http.MethodPost {
				_ = json.NewEncoder(w).Encode(makeConn("under review", "", nil, nil))
				return
			}
			if gets.Add(1) == 1 {
				cancel()
			}
			_ = json.NewEncoder(w).Encode(makeConn("under review", "", nil, nil))
		}))
		t.Cleanup(server.Close)

		client, err := openapi.NewClientWithResponses(server.URL)
		require.NoError(t, err)
		r := &PrivateLinkResource{client: client, pollInterval: time.Millisecond, readyTimeout: 5 * time.Second}
		plan, state := buildPrivateLinkPlan(t, ctx, r)
		resp := resource.CreateResponse{State: state}

		r.Create(cancelCtx, resource.CreateRequest{Plan: plan}, &resp)

		require.False(t, resp.Diagnostics.HasError())
		require.Equal(t, 1, resp.Diagnostics.WarningsCount())
		assert.Contains(t, resp.Diagnostics.Warnings()[0].Detail(), context.Canceled.Error())
		assert.Contains(t, resp.Diagnostics.Warnings()[0].Detail(), "empty dns_entry")
		assert.False(t, resp.State.Raw.IsNull())

		var got tfmodels.PrivateLink
		require.False(t, resp.State.Get(ctx, &got).HasError())
		assert.Equal(t, plUUID.String(), got.UUID.ValueString())
		assert.Equal(t, "under review", got.Status.ValueString())
	})

	t.Run("transient_poll_error_retries_and_succeeds", func(t *testing.T) {
		var gets atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if req.Method == http.MethodPost {
				_ = json.NewEncoder(w).Encode(makeConn("under review", "", nil, nil))
				return
			}
			switch gets.Add(1) {
			case 1, 3:
				http.Error(w, "temporary upstream error", http.StatusInternalServerError)
			case 2:
				_ = json.NewEncoder(w).Encode(makeConn("under review", "", nil, nil))
			default:
				_ = json.NewEncoder(w).Encode(makeConn("pending acceptance", "vpce-99999.us-east-1.vpce.amazonaws.com", lib.ToPtr("vpce-99999"), nil))
			}
		}))
		t.Cleanup(server.Close)

		client, err := openapi.NewClientWithResponses(server.URL)
		require.NoError(t, err)
		r := &PrivateLinkResource{client: client, pollInterval: time.Millisecond, readyTimeout: 5 * time.Second}
		plan, state := buildPrivateLinkPlan(t, ctx, r)
		resp := resource.CreateResponse{State: state}

		r.Create(ctx, resource.CreateRequest{Plan: plan}, &resp)

		require.False(t, resp.Diagnostics.HasError())
		assert.Equal(t, 0, resp.Diagnostics.WarningsCount())
		assert.Equal(t, int32(4), gets.Load())

		var got tfmodels.PrivateLink
		require.False(t, resp.State.Get(ctx, &got).HasError())
		assert.Equal(t, "pending acceptance", got.Status.ValueString())
		assert.Equal(t, "vpce-99999.us-east-1.vpce.amazonaws.com", got.DnsEntry.ValueString())
		assert.Equal(t, "vpce-99999", got.VpcEndpointID.ValueString())
	})

	t.Run("repeated_transient_poll_errors_save_state_with_warning_no_error", func(t *testing.T) {
		var gets atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if req.Method == http.MethodPost {
				_ = json.NewEncoder(w).Encode(makeConn("under review", "", nil, nil))
				return
			}
			gets.Add(1)
			http.Error(w, "upstream unavailable", http.StatusInternalServerError)
		}))
		t.Cleanup(server.Close)

		client, err := openapi.NewClientWithResponses(server.URL)
		require.NoError(t, err)
		r := &PrivateLinkResource{client: client, pollInterval: time.Millisecond, readyTimeout: 5 * time.Second}
		plan, state := buildPrivateLinkPlan(t, ctx, r)
		resp := resource.CreateResponse{State: state}

		r.Create(ctx, resource.CreateRequest{Plan: plan}, &resp)

		require.False(t, resp.Diagnostics.HasError())
		require.Equal(t, 1, resp.Diagnostics.WarningsCount())
		assert.Contains(t, resp.Diagnostics.Warnings()[0].Detail(), "3 consecutive errors")
		assert.Contains(t, resp.Diagnostics.Warnings()[0].Detail(), "empty dns_entry")
		assert.Equal(t, int32(3), gets.Load())
		assert.False(t, resp.State.Raw.IsNull())

		var got tfmodels.PrivateLink
		require.False(t, resp.State.Get(ctx, &got).HasError())
		assert.Equal(t, plUUID.String(), got.UUID.ValueString())
		assert.Equal(t, "under review", got.Status.ValueString())
	})
}
