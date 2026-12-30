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

func TestTrimmedOptionalString(t *testing.T) {
	validate := func(value string) bool {
		resp := &validator.StringResponse{}
		trimmedOptionalString.ValidateString(t.Context(), validator.StringRequest{Path: path.Root("data_plane_name"), ConfigValue: types.StringValue(value)}, resp)
		return resp.Diagnostics.HasError()
	}
	assert.False(t, validate(""))
	assert.False(t, validate("dp-a"))
	assert.True(t, validate(" "))
	assert.True(t, validate(" dp-a"))
	assert.True(t, validate("dp-a "))
	assert.True(t, validate("dp-a\n"))
}

func TestPrivateLinkConfigEditable(t *testing.T) {
	editable := []openapi.EnumsPrivateLinkConnectionStatus{
		openapi.EnumsPrivateLinkConnectionStatusUnderReview,
		openapi.EnumsPrivateLinkConnectionStatusErrored,
	}
	nonEditable := []openapi.EnumsPrivateLinkConnectionStatus{
		openapi.EnumsPrivateLinkConnectionStatusPendingAcceptance,
		openapi.EnumsPrivateLinkConnectionStatusAvailable,
		openapi.EnumsPrivateLinkConnectionStatusDeclined,
	}
	for _, s := range editable {
		assert.True(t, privateLinkConfigEditable(types.StringValue(string(s)), types.StringValue("")), s)
		assert.True(t, privateLinkConfigEditable(types.StringValue(string(s)), types.StringNull()), s)
		assert.False(t, privateLinkConfigEditable(types.StringValue(string(s)), types.StringValue("vpce-123")), s)
		assert.False(t, privateLinkConfigEditable(types.StringValue(string(s)), types.StringUnknown()), s)
	}
	for _, s := range nonEditable {
		assert.False(t, privateLinkConfigEditable(types.StringValue(string(s)), types.StringValue("")), s)
		assert.False(t, privateLinkConfigEditable(types.StringValue(string(s)), types.StringValue("vpce-123")), s)
	}
	assert.False(t, privateLinkConfigEditable(types.StringNull(), types.StringValue("")))
	assert.False(t, privateLinkConfigEditable(types.StringUnknown(), types.StringValue("")))
}

func TestPrivateLinkAZIDsValidators(t *testing.T) {
	var schemaResp resource.SchemaResponse
	(&PrivateLinkResource{}).Schema(t.Context(), resource.SchemaRequest{}, &schemaResp)
	azAttr, ok := schemaResp.Schema.Attributes["az_ids"].(schema.ListAttribute)
	require.True(t, ok)

	validate := func(vals ...attr.Value) bool {
		req := validator.ListRequest{Path: path.Root("az_ids"), ConfigValue: types.ListValueMust(types.StringType, vals)}
		resp := &validator.ListResponse{}
		for _, v := range azAttr.Validators {
			v.ValidateList(t.Context(), req, resp)
		}
		return resp.Diagnostics.HasError()
	}
	assert.False(t, validate(types.StringValue("use1-az1"), types.StringValue("use1-az2")))
	assert.False(t, validate()) // legacy AWS connections with no AZ IDs
	assert.True(t, validate(types.StringValue("use1-az1"), types.StringNull()))
	assert.True(t, validate(types.StringValue("use1-az1"), types.StringValue("")))
	assert.True(t, validate(types.StringValue("use1-az1"), types.StringValue(" use1-az2 ")))
}

func privateLinkSchemaAndState(t *testing.T, status openapi.EnumsPrivateLinkConnectionStatus, vpcEndpointID string) (schema.Schema, tfsdk.State) {
	t.Helper()
	var schemaResp resource.SchemaResponse
	(&PrivateLinkResource{}).Schema(t.Context(), resource.SchemaRequest{}, &schemaResp)
	state := tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(t.Context()), nil)}
	require.False(t, state.SetAttribute(t.Context(), path.Root("status"), string(status)).HasError())
	require.False(t, state.SetAttribute(t.Context(), path.Root("vpc_endpoint_id"), vpcEndpointID).HasError())
	return schemaResp.Schema, state
}

func planPrivateLinkStringAttr(t *testing.T, attrName string, config, stateVal types.String, status openapi.EnumsPrivateLinkConnectionStatus, vpcEndpointID string) (types.String, bool) {
	t.Helper()
	s, state := privateLinkSchemaAndState(t, status, vpcEndpointID)
	attrSchema, ok := s.Attributes[attrName].(schema.StringAttribute)
	require.True(t, ok)

	plan := config
	if attrSchema.IsComputed() && config.IsNull() {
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
			Plan:        tfsdk.Plan{Schema: s, Raw: state.Raw},
		}
		resp := &planmodifier.StringResponse{PlanValue: plan}
		m.PlanModifyString(t.Context(), req, resp)
		require.False(t, resp.Diagnostics.HasError(), "unexpected diagnostics: %v", resp.Diagnostics)
		plan = resp.PlanValue
		replace = replace || resp.RequiresReplace
	}
	return plan, replace
}

func TestPrivateLinkTargetPlanModifiers(t *testing.T) {
	// All three string target attributes follow the same editable/provisioned replace rule.
	for _, tc := range []struct {
		attr, oldVal, newVal string
	}{
		{"vpc_service_name", "com.amazonaws.vpce.us-east-1.vpce-svc-1", "com.amazonaws.vpce.us-east-1.vpce-svc-2"},
		{"private_link_service_alias", "pls-a.abc.eastus.azure.privatelinkservice", "pls-b.abc.eastus.azure.privatelinkservice"},
		{"data_plane_name", "dp-a", "dp-b"},
	} {
		oldV, newV := types.StringValue(tc.oldVal), types.StringValue(tc.newVal)
		_, replace := planPrivateLinkStringAttr(t, tc.attr, oldV, oldV, openapi.EnumsPrivateLinkConnectionStatusAvailable, "vpce-123")
		assert.False(t, replace, tc.attr)
		_, replace = planPrivateLinkStringAttr(t, tc.attr, newV, oldV, openapi.EnumsPrivateLinkConnectionStatusUnderReview, "")
		assert.False(t, replace, tc.attr)
		_, replace = planPrivateLinkStringAttr(t, tc.attr, newV, oldV, openapi.EnumsPrivateLinkConnectionStatusAvailable, "vpce-123")
		assert.True(t, replace, tc.attr)
	}

	// Clearing a cloud target (AWS <-> Azure) replaces once provisioned.
	_, replace := planPrivateLinkStringAttr(t, "vpc_service_name", types.StringNull(), types.StringValue("com.amazonaws.vpce.us-east-1.vpce-svc-1"), openapi.EnumsPrivateLinkConnectionStatusAvailable, "vpce-123")
	assert.True(t, replace)
	_, replace = planPrivateLinkStringAttr(t, "private_link_service_alias", types.StringNull(), types.StringValue("pls-a.abc.eastus.azure.privatelinkservice"), openapi.EnumsPrivateLinkConnectionStatusAvailable, "/subscriptions/1/pe-1")
	assert.True(t, replace)

	// data_plane_name: omitted preserves prior state ("dp-a" or ""); explicit change from/to "" or unknown replaces once provisioned.
	for _, prior := range []string{"dp-a", ""} {
		plan, replace := planPrivateLinkStringAttr(t, "data_plane_name", types.StringNull(), types.StringValue(prior), openapi.EnumsPrivateLinkConnectionStatusAvailable, "vpce-123")
		assert.Equal(t, types.StringValue(prior), plan)
		assert.False(t, replace)
	}
	_, replace = planPrivateLinkStringAttr(t, "data_plane_name", types.StringValue("dp-a"), types.StringValue(""), openapi.EnumsPrivateLinkConnectionStatusAvailable, "vpce-123")
	assert.True(t, replace)
	_, replace = planPrivateLinkStringAttr(t, "data_plane_name", types.StringValue(""), types.StringValue("dp-a"), openapi.EnumsPrivateLinkConnectionStatusAvailable, "vpce-123")
	assert.True(t, replace)
	_, replace = planPrivateLinkStringAttr(t, "data_plane_name", types.StringUnknown(), types.StringValue("dp-a"), openapi.EnumsPrivateLinkConnectionStatusAvailable, "vpce-123")
	assert.True(t, replace)

	// name is always editable in place.
	_, replace = planPrivateLinkStringAttr(t, "name", types.StringValue("renamed"), types.StringValue("original"), openapi.EnumsPrivateLinkConnectionStatusAvailable, "vpce-123")
	assert.False(t, replace)

	// az_ids: in place while editable; additions, reordering, and clearing to null replace once provisioned.
	az12 := types.ListValueMust(types.StringType, []attr.Value{types.StringValue("use1-az1"), types.StringValue("use1-az2")})
	az21 := types.ListValueMust(types.StringType, []attr.Value{types.StringValue("use1-az2"), types.StringValue("use1-az1")})
	planAZs := func(config types.List, status openapi.EnumsPrivateLinkConnectionStatus, vpcEndpointID string) bool {
		s, state := privateLinkSchemaAndState(t, status, vpcEndpointID)
		azAttr, ok := s.Attributes["az_ids"].(schema.ListAttribute)
		require.True(t, ok)
		var reqReplace bool
		for _, m := range azAttr.PlanModifiers {
			lResp := &planmodifier.ListResponse{PlanValue: config}
			m.PlanModifyList(t.Context(), planmodifier.ListRequest{
				Path: path.Root("az_ids"), ConfigValue: config, StateValue: az12, PlanValue: config,
				State: state, Plan: tfsdk.Plan{Schema: s, Raw: state.Raw},
			}, lResp)
			require.False(t, lResp.Diagnostics.HasError())
			reqReplace = reqReplace || lResp.RequiresReplace
		}
		return reqReplace
	}
	assert.False(t, planAZs(az12, openapi.EnumsPrivateLinkConnectionStatusAvailable, "vpce-123"))
	assert.False(t, planAZs(az21, openapi.EnumsPrivateLinkConnectionStatusUnderReview, ""))
	assert.True(t, planAZs(az21, openapi.EnumsPrivateLinkConnectionStatusAvailable, "vpce-123"))
	assert.True(t, planAZs(types.ListNull(types.StringType), openapi.EnumsPrivateLinkConnectionStatusAvailable, "vpce-123"))
}

func TestPrivateLinkModifyPlan(t *testing.T) {
	ctx := t.Context()
	r := &PrivateLinkResource{}
	var schemaResp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	s := schemaResp.Schema

	newModel := func(status, endpointID string) tfmodels.PrivateLink {
		return tfmodels.PrivateLink{
			UUID:                    types.StringValue("00000000-0000-0000-0000-000000000001"),
			Name:                    types.StringValue("pl"),
			VpcServiceName:          types.StringValue("com.amazonaws.vpce.us-east-1.vpce-svc-1"),
			AzIDs:                   types.ListValueMust(types.StringType, []attr.Value{types.StringValue("use1-az1")}),
			PrivateLinkServiceAlias: types.StringNull(),
			DataPlaneName:           types.StringValue("dp-a"),
			Status:                  types.StringValue(status),
			VpcEndpointID:           types.StringValue(endpointID),
			Region:                  types.StringValue("us-east-1"),
			CloudProvider:           types.StringValue("aws"),
			DnsEntry:                types.StringValue(""),
		}
	}
	runModifyPlan := func(stateModel, planModel tfmodels.PrivateLink, requiresReplace path.Paths) tfmodels.PrivateLink {
		state := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}
		require.False(t, state.Set(ctx, stateModel).HasError())
		plan := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}
		require.False(t, plan.Set(ctx, planModel).HasError())
		resp := &resource.ModifyPlanResponse{Plan: plan, RequiresReplace: requiresReplace}
		r.ModifyPlan(ctx, resource.ModifyPlanRequest{State: state, Plan: plan}, resp)
		require.False(t, resp.Diagnostics.HasError(), "unexpected diagnostics: %v", resp.Diagnostics)
		var out tfmodels.PrivateLink
		require.False(t, resp.Plan.Get(ctx, &out).HasError())
		return out
	}

	{
		// Provisioned name-only rename preserves region, cloud_provider, and vpc_endpoint_id.
		st := newModel("available", "vpce-123")
		pl := st
		pl.Name = types.StringValue("renamed")
		pl.Region, pl.CloudProvider, pl.VpcEndpointID = types.StringUnknown(), types.StringUnknown(), types.StringUnknown()
		out := runModifyPlan(st, pl, nil)
		assert.Equal(t, types.StringValue("us-east-1"), out.Region)
		assert.Equal(t, types.StringValue("aws"), out.CloudProvider)
		assert.Equal(t, types.StringValue("vpce-123"), out.VpcEndpointID)
	}
	{
		// Unprovisioned name-only rename preserves region and cloud_provider, but leaves empty vpc_endpoint_id unknown.
		st := newModel("under review", "")
		pl := st
		pl.Name = types.StringValue("renamed")
		pl.Region, pl.CloudProvider, pl.VpcEndpointID = types.StringUnknown(), types.StringUnknown(), types.StringUnknown()
		out := runModifyPlan(st, pl, nil)
		assert.Equal(t, types.StringValue("us-east-1"), out.Region)
		assert.Equal(t, types.StringValue("aws"), out.CloudProvider)
		assert.True(t, out.VpcEndpointID.IsUnknown())
	}
	{
		// Editable in-place target change leaves region and cloud_provider unknown so the new target's region/cloud can apply cleanly.
		st := newModel("under review", "")
		pl := st
		pl.VpcServiceName = types.StringValue("com.amazonaws.vpce.us-west-2.vpce-svc-2")
		pl.Region, pl.CloudProvider, pl.VpcEndpointID = types.StringUnknown(), types.StringUnknown(), types.StringUnknown()
		out := runModifyPlan(st, pl, nil)
		assert.True(t, out.Region.IsUnknown())
		assert.True(t, out.CloudProvider.IsUnknown())
		assert.True(t, out.VpcEndpointID.IsUnknown())
	}
	{
		// Replacement never pins prior vpc_endpoint_id, region, or cloud_provider onto the new resource.
		st := newModel("available", "vpce-123")
		pl := st
		pl.VpcServiceName = types.StringValue("com.amazonaws.vpce.us-west-2.vpce-svc-2")
		pl.Region, pl.CloudProvider, pl.VpcEndpointID = types.StringUnknown(), types.StringUnknown(), types.StringUnknown()
		out := runModifyPlan(st, pl, path.Paths{path.Root("vpc_service_name")})
		assert.True(t, out.Region.IsUnknown())
		assert.True(t, out.CloudProvider.IsUnknown())
		assert.True(t, out.VpcEndpointID.IsUnknown())
	}
}
