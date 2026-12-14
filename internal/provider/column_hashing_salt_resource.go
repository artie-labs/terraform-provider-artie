package provider

import (
	"context"
	"fmt"

	"terraform-provider-artie/internal/artieclient"
	"terraform-provider-artie/internal/openapi"
	"terraform-provider-artie/internal/provider/tfmodels"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
)

var _ resource.Resource = &ColumnHashingSaltResource{}
var _ resource.ResourceWithConfigure = &ColumnHashingSaltResource{}
var _ resource.ResourceWithImportState = &ColumnHashingSaltResource{}

func NewColumnHashingSaltResource() resource.Resource {
	return &ColumnHashingSaltResource{}
}

type ColumnHashingSaltResource struct {
	client *openapi.ClientWithResponses
}

func (r *ColumnHashingSaltResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_column_hashing_salt"
}

func (r *ColumnHashingSaltResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Artie Column Hashing Salt resource. This resource manages salts used when hashing column values in pipelines. Reference a salt's `uuid` from an `artie_pipeline`'s `column_hashing_salt_uuid` to apply it to any table that has `columns_to_hash` set.\n\nSalts belong to the whole company, so this resource needs an API key with access to **All environments**: either full access, or the `column_hashing_salts:read`, `column_hashing_salts:write` and `column_hashing_salts:delete` scopes. An environment-bound key gets a 403. If your main key is bound to one environment, manage salts through a second `provider` block with an `alias`. Pipelines can keep using the environment-bound key to reference the salt's `uuid`.",
		Attributes: map[string]schema.Attribute{
			"uuid": schema.StringAttribute{
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "A human-readable name for the column hashing salt.",
			},
			"description": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
				MarkdownDescription: "A description of the salt's purpose.",
			},
			"salt": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				Sensitive:           true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace(), stringplanmodifier.UseStateForUnknown()},
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
				MarkdownDescription: "The salt value used when hashing column values. If omitted, Artie will generate a strong random salt; leave it out rather than setting it to `\"\"`. This value is sensitive and cannot be rotated in place; changing it forces replacement.",
			},
		},
	}
}

func (r *ColumnHashingSaltResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	providerData, ok := req.ProviderData.(ArtieProviderData)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Resource Configure Type", fmt.Sprintf("Expected ArtieProviderData, got: %T. Please report this issue to the provider developers.", req.ProviderData))
		return
	}

	client, err := providerData.NewOpenAPIClient()
	if err != nil {
		resp.Diagnostics.AddError("Unable to build Artie client", err.Error())
		return
	}

	r.client = client
}

func (r *ColumnHashingSaltResource) GetUUIDFromState(ctx context.Context, state tfsdk.State, diagnostics *diag.Diagnostics) (string, bool) {
	var stateData tfmodels.ColumnHashingSalt
	diagnostics.Append(state.Get(ctx, &stateData)...)
	return stateData.UUID.ValueString(), diagnostics.HasError()
}

func (r *ColumnHashingSaltResource) GetPlanData(ctx context.Context, plan tfsdk.Plan, diagnostics *diag.Diagnostics) (tfmodels.ColumnHashingSalt, bool) {
	var planData tfmodels.ColumnHashingSalt
	diagnostics.Append(plan.Get(ctx, &planData)...)
	return planData, diagnostics.HasError()
}

func (r *ColumnHashingSaltResource) SetStateData(ctx context.Context, state *tfsdk.State, diagnostics *diag.Diagnostics, salt tfmodels.ColumnHashingSalt) {
	diagnostics.Append(state.Set(ctx, salt)...)
}

func (r *ColumnHashingSaltResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	planData, hasError := r.GetPlanData(ctx, req.Plan, &resp.Diagnostics)
	if hasError {
		return
	}

	created, err := artieclient.JSON200(r.client.ColumnHashingSaltCreateWithResponse(ctx, planData.ToAPICreateRequest()))
	if err != nil {
		resp.Diagnostics.AddError("Unable to create Column Hashing Salt", err.Error())
		return
	}

	r.SetStateData(ctx, &resp.State, &resp.Diagnostics, tfmodels.ColumnHashingSaltFromAPIModel(created.ColumnHashingSalt, created.Salt))
}

func (r *ColumnHashingSaltResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var stateData tfmodels.ColumnHashingSalt
	resp.Diagnostics.Append(req.State.Get(ctx, &stateData)...)
	if resp.Diagnostics.HasError() {
		return
	}

	detail, err := artieclient.JSON200(r.client.ColumnHashingSaltDetailWithResponse(ctx, stateData.UUID.ValueString()))
	if err != nil {
		resp.Diagnostics.AddError("Unable to read Column Hashing Salt", err.Error())
		return
	}

	salt := tfmodels.ColumnHashingSaltFromAPIDetail(*detail)
	// Keep the salt from state if the API omits it.
	if salt.Salt.ValueString() == "" {
		salt.Salt = stateData.Salt
	}

	r.SetStateData(ctx, &resp.State, &resp.Diagnostics, salt)
}

func (r *ColumnHashingSaltResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	planData, hasError := r.GetPlanData(ctx, req.Plan, &resp.Diagnostics)
	if hasError {
		return
	}

	var stateData tfmodels.ColumnHashingSalt
	resp.Diagnostics.Append(req.State.Get(ctx, &stateData)...)
	if resp.Diagnostics.HasError() {
		return
	}

	updated, err := artieclient.JSON200(r.client.ColumnHashingSaltUpdateWithResponse(ctx, planData.UUID.ValueString(), planData.ToAPIUpdateRequest()))
	if err != nil {
		resp.Diagnostics.AddError("Unable to update Column Hashing Salt", err.Error())
		return
	}

	// The update response has no salt value, so preserve the value from state.
	r.SetStateData(ctx, &resp.State, &resp.Diagnostics, tfmodels.ColumnHashingSaltFromAPIModel(*updated, stateData.Salt.ValueString()))
}

func (r *ColumnHashingSaltResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	saltUUID, hasError := r.GetUUIDFromState(ctx, req.State, &resp.Diagnostics)
	if hasError {
		return
	}

	if err := artieclient.CheckResponse(r.client.ColumnHashingSaltDeleteWithResponse(ctx, saltUUID)); err != nil {
		resp.Diagnostics.AddError("Unable to delete Column Hashing Salt", err.Error())
	}
}

func (r *ColumnHashingSaltResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("uuid"), req, resp)
}
