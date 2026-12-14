package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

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

func TestPrivateLinkConfigEditable(t *testing.T) {
	{
		// Under review or errored with no endpoint: editable in place.
		assert.True(t, privateLinkConfigEditable(types.StringValue(string(openapi.EnumsPrivateLinkConnectionStatusUnderReview)), types.StringValue("")))
		assert.True(t, privateLinkConfigEditable(types.StringValue(string(openapi.EnumsPrivateLinkConnectionStatusUnderReview)), types.StringNull()))
		assert.True(t, privateLinkConfigEditable(types.StringValue(string(openapi.EnumsPrivateLinkConnectionStatusErrored)), types.StringValue("")))
		assert.True(t, privateLinkConfigEditable(types.StringValue(string(openapi.EnumsPrivateLinkConnectionStatusErrored)), types.StringNull()))
	}
	{
		// Under review or errored once an endpoint exists: not editable in place.
		assert.False(t, privateLinkConfigEditable(types.StringValue(string(openapi.EnumsPrivateLinkConnectionStatusUnderReview)), types.StringValue("vpce-123")))
		assert.False(t, privateLinkConfigEditable(types.StringValue(string(openapi.EnumsPrivateLinkConnectionStatusErrored)), types.StringValue("vpce-123")))
	}
	{
		// Past review or declined: never editable in place, even if vpc_endpoint_id is empty.
		assert.False(t, privateLinkConfigEditable(types.StringValue(string(openapi.EnumsPrivateLinkConnectionStatusPendingAcceptance)), types.StringValue("")))
		assert.False(t, privateLinkConfigEditable(types.StringValue(string(openapi.EnumsPrivateLinkConnectionStatusPendingAcceptance)), types.StringValue("vpce-123")))
		assert.False(t, privateLinkConfigEditable(types.StringValue(string(openapi.EnumsPrivateLinkConnectionStatusAvailable)), types.StringValue("")))
		assert.False(t, privateLinkConfigEditable(types.StringValue(string(openapi.EnumsPrivateLinkConnectionStatusAvailable)), types.StringValue("vpce-123")))
		assert.False(t, privateLinkConfigEditable(types.StringValue(string(openapi.EnumsPrivateLinkConnectionStatusDeclined)), types.StringValue("")))
		assert.False(t, privateLinkConfigEditable(types.StringValue(string(openapi.EnumsPrivateLinkConnectionStatusDeclined)), types.StringValue("vpce-123")))
	}
	{
		// Unset or unknown status conservatively forces replacement.
		assert.False(t, privateLinkConfigEditable(types.StringNull(), types.StringValue("")))
		assert.False(t, privateLinkConfigEditable(types.StringUnknown(), types.StringValue("")))
	}
}

func privateLinkStateForPlan(t *testing.T, s schema.Schema, model tfmodels.PrivateLink) tfsdk.State {
	t.Helper()
	state := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(t.Context()), nil)}
	diags := state.Set(t.Context(), model)
	require.False(t, diags.HasError(), "unexpected diagnostics: %v", diags)
	return state
}

func planPrivateLinkStringAttr(t *testing.T, attrName string, config, stateVal types.String, status openapi.EnumsPrivateLinkConnectionStatus, vpcEndpointID string) (types.String, bool) {
	t.Helper()
	ctx := t.Context()
	var schemaResp resource.SchemaResponse
	(&PrivateLinkResource{}).Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	attrSchema, ok := schemaResp.Schema.Attributes[attrName].(schema.StringAttribute)
	require.True(t, ok)

	stateModel := tfmodels.PrivateLink{
		UUID:          types.StringValue("00000000-0000-0000-0000-000000000001"),
		Name:          types.StringValue("my-privatelink"),
		Status:        types.StringValue(string(status)),
		VpcEndpointID: types.StringValue(vpcEndpointID),
		AzIDs:         types.ListNull(types.StringType),
	}
	state := privateLinkStateForPlan(t, schemaResp.Schema, stateModel)

	plan := config
	if attrSchema.IsComputed() && config.IsNull() {
		// Unset optional+computed attributes start out unknown.
		plan = types.StringUnknown()
	}
	var replace bool
	for _, m := range attrSchema.PlanModifiers {
		req := planmodifier.StringRequest{
			Path:        path.Root(attrName),
			ConfigValue: config,
			StateValue:  stateVal,
			PlanValue:   plan,
			State:       state,
			Plan:        tfsdk.Plan{Schema: schemaResp.Schema, Raw: state.Raw},
		}
		resp := &planmodifier.StringResponse{PlanValue: plan}
		m.PlanModifyString(ctx, req, resp)
		require.False(t, resp.Diagnostics.HasError(), "unexpected diagnostics: %v", resp.Diagnostics)
		plan = resp.PlanValue
		replace = replace || resp.RequiresReplace
	}
	return plan, replace
}

func planPrivateLinkListAttr(t *testing.T, attrName string, config, stateVal types.List, status openapi.EnumsPrivateLinkConnectionStatus, vpcEndpointID string) (types.List, bool) {
	t.Helper()
	ctx := t.Context()
	var schemaResp resource.SchemaResponse
	(&PrivateLinkResource{}).Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	attrSchema, ok := schemaResp.Schema.Attributes[attrName].(schema.ListAttribute)
	require.True(t, ok)

	stateModel := tfmodels.PrivateLink{
		UUID:          types.StringValue("00000000-0000-0000-0000-000000000001"),
		Name:          types.StringValue("my-privatelink"),
		Status:        types.StringValue(string(status)),
		VpcEndpointID: types.StringValue(vpcEndpointID),
		AzIDs:         stateVal,
	}
	state := privateLinkStateForPlan(t, schemaResp.Schema, stateModel)

	plan := config
	var replace bool
	for _, m := range attrSchema.PlanModifiers {
		req := planmodifier.ListRequest{
			Path:        path.Root(attrName),
			ConfigValue: config,
			StateValue:  stateVal,
			PlanValue:   plan,
			State:       state,
			Plan:        tfsdk.Plan{Schema: schemaResp.Schema, Raw: state.Raw},
		}
		resp := &planmodifier.ListResponse{PlanValue: plan}
		m.PlanModifyList(ctx, req, resp)
		require.False(t, resp.Diagnostics.HasError(), "unexpected diagnostics: %v", resp.Diagnostics)
		plan = resp.PlanValue
		replace = replace || resp.RequiresReplace
	}
	return plan, replace
}

func TestPrivateLinkTargetPlanModifiers(t *testing.T) {
	{
		// vpc_service_name: in place while under review or errored with no endpoint, replace once provisioned or declined.
		oldSvc := types.StringValue("com.amazonaws.vpce.us-east-1.vpce-svc-11111111111111111")
		newSvc := types.StringValue("com.amazonaws.vpce.us-east-1.vpce-svc-22222222222222222")

		_, replace := planPrivateLinkStringAttr(t, "vpc_service_name", oldSvc, oldSvc, openapi.EnumsPrivateLinkConnectionStatusAvailable, "vpce-123")
		assert.False(t, replace)

		_, replace = planPrivateLinkStringAttr(t, "vpc_service_name", newSvc, oldSvc, openapi.EnumsPrivateLinkConnectionStatusUnderReview, "")
		assert.False(t, replace)

		_, replace = planPrivateLinkStringAttr(t, "vpc_service_name", newSvc, oldSvc, openapi.EnumsPrivateLinkConnectionStatusErrored, "")
		assert.False(t, replace)

		_, replace = planPrivateLinkStringAttr(t, "vpc_service_name", newSvc, oldSvc, openapi.EnumsPrivateLinkConnectionStatusErrored, "vpce-123")
		assert.True(t, replace)

		_, replace = planPrivateLinkStringAttr(t, "vpc_service_name", newSvc, oldSvc, openapi.EnumsPrivateLinkConnectionStatusPendingAcceptance, "vpce-123")
		assert.True(t, replace)

		_, replace = planPrivateLinkStringAttr(t, "vpc_service_name", newSvc, oldSvc, openapi.EnumsPrivateLinkConnectionStatusAvailable, "vpce-123")
		assert.True(t, replace)

		_, replace = planPrivateLinkStringAttr(t, "vpc_service_name", newSvc, oldSvc, openapi.EnumsPrivateLinkConnectionStatusDeclined, "")
		assert.True(t, replace)

		// Switching from AWS to Azure clears vpc_service_name.
		_, replace = planPrivateLinkStringAttr(t, "vpc_service_name", types.StringNull(), oldSvc, openapi.EnumsPrivateLinkConnectionStatusAvailable, "vpce-123")
		assert.True(t, replace)
	}
	{
		// az_ids: in place while editable, replace once provisioned.
		oldAZs := types.ListValueMust(types.StringType, []attr.Value{types.StringValue("use1-az1")})
		newAZs := types.ListValueMust(types.StringType, []attr.Value{types.StringValue("use1-az1"), types.StringValue("use1-az2")})

		_, replace := planPrivateLinkListAttr(t, "az_ids", oldAZs, oldAZs, openapi.EnumsPrivateLinkConnectionStatusAvailable, "vpce-123")
		assert.False(t, replace)

		_, replace = planPrivateLinkListAttr(t, "az_ids", newAZs, oldAZs, openapi.EnumsPrivateLinkConnectionStatusUnderReview, "")
		assert.False(t, replace)

		_, replace = planPrivateLinkListAttr(t, "az_ids", newAZs, oldAZs, openapi.EnumsPrivateLinkConnectionStatusErrored, "")
		assert.False(t, replace)

		_, replace = planPrivateLinkListAttr(t, "az_ids", newAZs, oldAZs, openapi.EnumsPrivateLinkConnectionStatusErrored, "vpce-123")
		assert.True(t, replace)

		_, replace = planPrivateLinkListAttr(t, "az_ids", newAZs, oldAZs, openapi.EnumsPrivateLinkConnectionStatusAvailable, "vpce-123")
		assert.True(t, replace)
	}
	{
		// private_link_service_alias: in place while editable, replace once provisioned.
		oldAlias := types.StringValue("pls-a.abc-123.eastus.azure.privatelinkservice")
		newAlias := types.StringValue("pls-b.abc-123.eastus.azure.privatelinkservice")

		_, replace := planPrivateLinkStringAttr(t, "private_link_service_alias", oldAlias, oldAlias, openapi.EnumsPrivateLinkConnectionStatusAvailable, "/subscriptions/1/privateEndpoints/pe-1")
		assert.False(t, replace)

		_, replace = planPrivateLinkStringAttr(t, "private_link_service_alias", newAlias, oldAlias, openapi.EnumsPrivateLinkConnectionStatusUnderReview, "")
		assert.False(t, replace)

		_, replace = planPrivateLinkStringAttr(t, "private_link_service_alias", newAlias, oldAlias, openapi.EnumsPrivateLinkConnectionStatusAvailable, "/subscriptions/1/privateEndpoints/pe-1")
		assert.True(t, replace)
	}
	{
		// data_plane_name: omitted keeps the state value via UseStateForUnknown without replacing; any change after provisioning replaces.
		plan, replace := planPrivateLinkStringAttr(t, "data_plane_name", types.StringNull(), types.StringValue("dp-a"), openapi.EnumsPrivateLinkConnectionStatusAvailable, "vpce-123")
		assert.Equal(t, types.StringValue("dp-a"), plan)
		assert.False(t, replace)

		_, replace = planPrivateLinkStringAttr(t, "data_plane_name", types.StringValue("dp-a"), types.StringValue("dp-a"), openapi.EnumsPrivateLinkConnectionStatusAvailable, "vpce-123")
		assert.False(t, replace)

		_, replace = planPrivateLinkStringAttr(t, "data_plane_name", types.StringValue("dp-b"), types.StringValue("dp-a"), openapi.EnumsPrivateLinkConnectionStatusUnderReview, "")
		assert.False(t, replace)

		_, replace = planPrivateLinkStringAttr(t, "data_plane_name", types.StringValue("dp-b"), types.StringValue("dp-a"), openapi.EnumsPrivateLinkConnectionStatusErrored, "")
		assert.False(t, replace)

		_, replace = planPrivateLinkStringAttr(t, "data_plane_name", types.StringValue("dp-b"), types.StringValue("dp-a"), openapi.EnumsPrivateLinkConnectionStatusErrored, "vpce-123")
		assert.True(t, replace)

		_, replace = planPrivateLinkStringAttr(t, "data_plane_name", types.StringValue("dp-b"), types.StringValue("dp-a"), openapi.EnumsPrivateLinkConnectionStatusAvailable, "vpce-123")
		assert.True(t, replace)

		// Unlike connectors/pipelines, PrivateLink ignores dataPlaneName changes from or to "" once provisioned.
		_, replace = planPrivateLinkStringAttr(t, "data_plane_name", types.StringValue("dp-a"), types.StringValue(""), openapi.EnumsPrivateLinkConnectionStatusAvailable, "vpce-123")
		assert.True(t, replace)

		_, replace = planPrivateLinkStringAttr(t, "data_plane_name", types.StringValue(""), types.StringValue("dp-a"), openapi.EnumsPrivateLinkConnectionStatusAvailable, "vpce-123")
		assert.True(t, replace)

		_, replace = planPrivateLinkStringAttr(t, "data_plane_name", types.StringUnknown(), types.StringValue("dp-a"), openapi.EnumsPrivateLinkConnectionStatusAvailable, "vpce-123")
		assert.True(t, replace)
	}
	{
		// name is always editable in place.
		_, replace := planPrivateLinkStringAttr(t, "name", types.StringValue("renamed"), types.StringValue("original"), openapi.EnumsPrivateLinkConnectionStatusAvailable, "vpce-123")
		assert.False(t, replace)
	}
}
