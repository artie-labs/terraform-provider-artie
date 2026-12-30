package provider

import (
	"context"
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"terraform-provider-artie/internal/artieclient"
	"terraform-provider-artie/internal/openapi"
	"terraform-provider-artie/internal/provider/tfmodels"
)

// Ensure provider defined types fully satisfy framework interfaces.
var _ resource.Resource = &PrivateLinkResource{}
var _ resource.ResourceWithConfigure = &PrivateLinkResource{}
var _ resource.ResourceWithImportState = &PrivateLinkResource{}
var _ resource.ResourceWithModifyPlan = &PrivateLinkResource{}
var _ resource.ResourceWithValidateConfig = &PrivateLinkResource{}

func NewPrivateLinkResource() resource.Resource {
	return &PrivateLinkResource{}
}

type PrivateLinkResource struct {
	client *openapi.ClientWithResponses
}

func (r *PrivateLinkResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_private_link"
}

func (r *PrivateLinkResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Artie PrivateLink connection resource. This resource represents a Private Link connection to Artie: AWS PrivateLink (set `vpc_service_name` and `az_ids`) or Azure Private Link (set `private_link_service_alias`). The data plane decides which cloud is used. Target fields (`vpc_service_name`, `az_ids`, `private_link_service_alias`) and `data_plane_name` are only editable in place while the connection is `under review` or `errored` with no endpoint; changing them afterward plans a replacement, which requires detaching any connectors or source readers using the connection first (and on AWS, `create_before_destroy` cannot reuse the same `vpc_service_name` in the same region while the old connection still exists).",
		Attributes: map[string]schema.Attribute{
			"uuid":                       schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}, MarkdownDescription: "The unique identifier for this PrivateLink connection."},
			"name":                       schema.StringAttribute{Required: true, MarkdownDescription: "The name of the PrivateLink connection."},
			"vpc_service_name":           schema.StringAttribute{Optional: true, PlanModifiers: []planmodifier.String{privateLinkStringRequiresReplace}, Validators: []validator.String{trimmedNonEmptyString}, MarkdownDescription: "AWS only: the VPC endpoint service name for Artie's service (e.g., com.amazonaws.vpce.us-east-1.vpce-svc-xxxxx). Required with `az_ids` for AWS; conflicts with `private_link_service_alias`. Only editable in place while the connection is under review or errored with no endpoint; otherwise changing this forces a new connection."},
			"region":                     schema.StringAttribute{Computed: true, MarkdownDescription: "The cloud region of the Private Link target (e.g., us-east-1 on AWS, eastus on Azure)."},
			"vpc_endpoint_id":            schema.StringAttribute{Computed: true, MarkdownDescription: "The VPC Endpoint ID (e.g., vpce-xxxxxxxxxxxxxxxxx) that connects to Artie's endpoint service."},
			"az_ids":                     schema.ListAttribute{ElementType: types.StringType, Optional: true, PlanModifiers: []planmodifier.List{privateLinkListRequiresReplace}, Validators: []validator.List{listvalidator.NoNullValues(), listvalidator.ValueStringsAre(trimmedNonEmptyString)}, MarkdownDescription: "AWS only: list of Availability Zone IDs where the PrivateLink endpoint is available (e.g., [\"use1-az1\", \"use1-az2\"]). Required with `vpc_service_name` for AWS; conflicts with `private_link_service_alias`. Only editable in place while the connection is under review or errored with no endpoint; otherwise changing this (including reordering) forces a new connection."},
			"private_link_service_alias": schema.StringAttribute{Optional: true, PlanModifiers: []planmodifier.String{privateLinkStringRequiresReplace}, Validators: []validator.String{trimmedNonEmptyString}, MarkdownDescription: "Azure only: the alias of the Private Link Service to connect to. Conflicts with `vpc_service_name` and `az_ids`. Only editable in place while the connection is under review or errored with no endpoint; otherwise changing this forces a new connection."},
			"status":                     schema.StringAttribute{Computed: true, MarkdownDescription: "The status of the PrivateLink connection (e.g., available, pending)."},
			"dns_entry":                  schema.StringAttribute{Computed: true, MarkdownDescription: "The DNS entry for the PrivateLink connection."},
			"cloud_provider":             schema.StringAttribute{Computed: true, MarkdownDescription: "The cloud provider of the Private Link target (`aws`, `azure` or `gcp`), derived by Artie from the target."},
			"data_plane_name":            schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown(), privateLinkStringRequiresReplace}, Validators: []validator.String{trimmedOptionalString}, MarkdownDescription: "The data plane name associated with this PrivateLink connection. If not provided, the company's default data plane is used and this reads back as `\"\"`; setting a name explicitly on a provisioned default-plane connection forces a replacement. Only editable in place while the connection is under review or errored with no endpoint; otherwise changing this forces a new connection. " + dataPlaneReplaceNote},
		},
	}
}

func (r *PrivateLinkResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	// Prevent panic if the provider has not been configured.
	if req.ProviderData == nil {
		return
	}

	providerData, ok := req.ProviderData.(ArtieProviderData)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Resource Configure Type",
			fmt.Sprintf("Expected ArtieProviderData, got: %T. Please report this issue to the provider developers.", req.ProviderData),
		)

		return
	}

	client, err := providerData.NewOpenAPIClient()
	if err != nil {
		resp.Diagnostics.AddError("Unable to build Artie client", err.Error())
		return
	}

	r.client = client
}

// trimmedNonEmptyString rejects "" and leading or trailing whitespace, which the API trims and would read back changed.
var trimmedNonEmptyString = stringvalidator.RegexMatches(regexp.MustCompile(`^\S(.*\S)?$`), "must not be empty or start or end with whitespace")

// trimmedOptionalString allows "" (default data plane) while rejecting whitespace-only or padded names that fail lookup after replacement.
var trimmedOptionalString = stringvalidator.RegexMatches(regexp.MustCompile(`^(\S(.*\S)?)?$`), "must not start or end with whitespace")

const privateLinkTargetReplaceDesc = "Only editable in place while the connection is under review or errored with no endpoint; otherwise changing this forces a new PrivateLink connection."

var (
	privateLinkStringRequiresReplace = stringplanmodifier.RequiresReplaceIf(func(ctx context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
		resp.RequiresReplace = privateLinkTargetRequiresReplace(ctx, req.State, &resp.Diagnostics)
	}, privateLinkTargetReplaceDesc, privateLinkTargetReplaceDesc)

	privateLinkListRequiresReplace = listplanmodifier.RequiresReplaceIf(func(ctx context.Context, req planmodifier.ListRequest, resp *listplanmodifier.RequiresReplaceIfFuncResponse) {
		resp.RequiresReplace = privateLinkTargetRequiresReplace(ctx, req.State, &resp.Diagnostics)
	}, privateLinkTargetReplaceDesc, privateLinkTargetReplaceDesc)
)

func privateLinkTargetRequiresReplace(ctx context.Context, state tfsdk.State, diags *diag.Diagnostics) bool {
	var status, vpcEndpointID types.String
	diags.Append(state.GetAttribute(ctx, path.Root("status"), &status)...)
	diags.Append(state.GetAttribute(ctx, path.Root("vpc_endpoint_id"), &vpcEndpointID)...)
	if diags.HasError() {
		return false
	}
	return !privateLinkConfigEditable(status, vpcEndpointID)
}

// privateLinkConfigEditable mirrors the API's rule: target fields and data_plane_name are only read on update
// while the connection is under review or errored with no endpoint.
func privateLinkConfigEditable(status, vpcEndpointID types.String) bool {
	if vpcEndpointID.IsUnknown() || vpcEndpointID.ValueString() != "" {
		return false
	}
	s := openapi.EnumsPrivateLinkConnectionStatus(status.ValueString())
	return s == openapi.EnumsPrivateLinkConnectionStatusUnderReview || s == openapi.EnumsPrivateLinkConnectionStatusErrored
}

// privateLinkTargetChanged reports whether any field that the API ignores after provisioning differs between state and plan.
func privateLinkTargetChanged(state, plan tfmodels.PrivateLink) bool {
	return !state.VpcServiceName.Equal(plan.VpcServiceName) ||
		!state.AzIDs.Equal(plan.AzIDs) ||
		!state.PrivateLinkServiceAlias.Equal(plan.PrivateLinkServiceAlias) ||
		!state.DataPlaneName.Equal(plan.DataPlaneName)
}

// ModifyPlan preserves region and cloud_provider only when target/data_plane_name don't change (an editable in-place
// target edit can recompute them), and preserves vpc_endpoint_id only once provisioned (an empty endpoint ID can be
// populated if provisioning completes before apply).
func (r *PrivateLinkResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() || len(resp.RequiresReplace) > 0 {
		return
	}
	var state, plan tfmodels.PrivateLink
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if state.VpcEndpointID.ValueString() != "" && plan.VpcEndpointID.IsUnknown() {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("vpc_endpoint_id"), state.VpcEndpointID)...)
	}
	if !privateLinkTargetChanged(state, plan) {
		if plan.Region.IsUnknown() {
			resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("region"), state.Region)...)
		}
		if plan.CloudProvider.IsUnknown() {
			resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("cloud_provider"), state.CloudProvider)...)
		}
	}
}

// ValidateConfig requires exactly one Private Link target: the AWS pair or the Azure alias. The API keeps only the
// target that matches the data plane's cloud, so setting both would read back as an inconsistent result.
func (r *PrivateLinkResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config tfmodels.PrivateLink
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(validatePrivateLinkConfig(config)...)
}

func validatePrivateLinkConfig(config tfmodels.PrivateLink) diag.Diagnostics {
	var diags diag.Diagnostics
	// Wait until the target values are known.
	if config.VpcServiceName.IsUnknown() {
		return diags
	}
	if config.AzIDs.IsUnknown() {
		return diags
	}
	if config.PrivateLinkServiceAlias.IsUnknown() {
		return diags
	}

	// An empty alias is rejected by its attribute validator; treat it as unset here so the error points there.
	if config.PrivateLinkServiceAlias.ValueString() != "" {
		for name, isSet := range map[string]bool{"vpc_service_name": !config.VpcServiceName.IsNull(), "az_ids": !config.AzIDs.IsNull()} {
			if isSet {
				diags.AddAttributeError(path.Root(name), "Conflicting Private Link targets",
					fmt.Sprintf("`%s` is for AWS and can't be set with `private_link_service_alias`, which is for Azure.", name))
			}
		}
		return diags
	}

	for name, isNull := range map[string]bool{"vpc_service_name": config.VpcServiceName.IsNull(), "az_ids": config.AzIDs.IsNull()} {
		if isNull {
			diags.AddAttributeError(path.Root(name), "Missing Private Link target",
				fmt.Sprintf("`%s` is required for an AWS connection. For Azure, set `private_link_service_alias` instead.", name))
		}
	}
	return diags
}

func (r *PrivateLinkResource) GetUUIDFromState(ctx context.Context, state tfsdk.State, diagnostics *diag.Diagnostics) (string, bool) {
	var stateData tfmodels.PrivateLink
	diagnostics.Append(state.Get(ctx, &stateData)...)
	return stateData.UUID.ValueString(), diagnostics.HasError()
}

func (r *PrivateLinkResource) GetPlanData(ctx context.Context, plan tfsdk.Plan, diagnostics *diag.Diagnostics) (tfmodels.PrivateLink, bool) {
	var planData tfmodels.PrivateLink
	diagnostics.Append(plan.Get(ctx, &planData)...)
	return planData, diagnostics.HasError()
}

func (r *PrivateLinkResource) SetStateData(ctx context.Context, state *tfsdk.State, diagnostics *diag.Diagnostics, pl openapi.PayloadsPrivateLinkConnection) {
	tfModel, diags := tfmodels.PrivateLinkFromAPIModel(ctx, pl)
	diagnostics.Append(diags...)
	if diags.HasError() {
		return
	}
	diagnostics.Append(state.Set(ctx, tfModel)...)
}

func (r *PrivateLinkResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	planData, hasError := r.GetPlanData(ctx, req.Plan, &resp.Diagnostics)
	if hasError {
		return
	}

	body, diags := planData.ToAPICreateRequest(ctx)
	resp.Diagnostics.Append(diags...)
	if diags.HasError() {
		return
	}

	conn, err := artieclient.JSON200(r.client.PrivateLinkConnectionCreateWithResponse(ctx, body))
	if err != nil {
		resp.Diagnostics.AddError("Unable to create PrivateLink connection", err.Error())
		return
	}

	r.SetStateData(ctx, &resp.State, &resp.Diagnostics, *conn)
}

func (r *PrivateLinkResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	uuid, hasError := r.GetUUIDFromState(ctx, req.State, &resp.Diagnostics)
	if hasError {
		return
	}

	conn, err := artieclient.JSON200(r.client.PrivateLinkConnectionDetailWithResponse(ctx, uuid))
	if err != nil {
		resp.Diagnostics.AddError("Unable to read PrivateLink connection", err.Error())
		return
	}

	r.SetStateData(ctx, &resp.State, &resp.Diagnostics, *conn)
}

func (r *PrivateLinkResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	planData, hasError := r.GetPlanData(ctx, req.Plan, &resp.Diagnostics)
	if hasError {
		return
	}

	body, diags := planData.ToAPIUpdateRequest(ctx)
	resp.Diagnostics.Append(diags...)
	if diags.HasError() {
		return
	}

	conn, err := artieclient.JSON200(r.client.PrivateLinkConnectionUpdateWithResponse(ctx, planData.UUID.ValueString(), body))
	if err != nil {
		resp.Diagnostics.AddError("Unable to update PrivateLink connection", err.Error())
		return
	}

	saved, diags := tfmodels.PrivateLinkFromAPIModel(ctx, *conn)
	resp.Diagnostics.Append(diags...)
	if diags.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, saved)...)
	if !resp.Diagnostics.HasError() && privateLinkTargetChanged(planData, saved) && !privateLinkConfigEditable(saved.Status, saved.VpcEndpointID) {
		resp.Diagnostics.AddError(
			"PrivateLink connection can no longer be updated in place",
			fmt.Sprintf("This PrivateLink connection is now %q (endpoint %q), so the Artie API ignored changes to target fields and `data_plane_name`. Re-run `terraform plan` to plan a replacement.", saved.Status.ValueString(), saved.VpcEndpointID.ValueString()),
		)
	}
}

func (r *PrivateLinkResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	uuid, hasError := r.GetUUIDFromState(ctx, req.State, &resp.Diagnostics)
	if hasError {
		return
	}

	if err := artieclient.CheckResponse(r.client.PrivateLinkConnectionDeleteWithResponse(ctx, uuid)); err != nil {
		resp.Diagnostics.AddError("Unable to delete PrivateLink connection", err.Error())
		return
	}
}

func (r *PrivateLinkResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("uuid"), req, resp)
}
