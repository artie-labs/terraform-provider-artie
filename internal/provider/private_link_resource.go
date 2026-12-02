package provider

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"terraform-provider-artie/internal/artieclient"
	"terraform-provider-artie/internal/openapi"
	"terraform-provider-artie/internal/provider/tfmodels"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

const defaultPrivateLinkReadyTimeout = 10 * time.Minute

var (
	privateLinkReadyPollInterval = 5 * time.Second
	privateLinkReadyTimeout      = defaultPrivateLinkReadyTimeout
)

// Ensure provider defined types fully satisfy framework interfaces.
var _ resource.Resource = &PrivateLinkResource{}
var _ resource.ResourceWithConfigure = &PrivateLinkResource{}
var _ resource.ResourceWithImportState = &PrivateLinkResource{}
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
		MarkdownDescription: "Artie PrivateLink connection resource. This resource represents a Private Link connection to Artie: AWS PrivateLink (set `vpc_service_name` and `az_ids`) or Azure Private Link (set `private_link_service_alias`). The data plane decides which cloud is used.",
		Attributes: map[string]schema.Attribute{
			"uuid":                       schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}, MarkdownDescription: "The unique identifier for this PrivateLink connection."},
			"name":                       schema.StringAttribute{Required: true, MarkdownDescription: "The name of the PrivateLink connection."},
			"vpc_service_name":           schema.StringAttribute{Optional: true, MarkdownDescription: "AWS only: the VPC endpoint service name for Artie's service (e.g., com.amazonaws.vpce.us-east-1.vpce-svc-xxxxx). Required with `az_ids` for AWS; conflicts with `private_link_service_alias`.", Validators: []validator.String{trimmedNonEmptyString}},
			"region":                     schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}, MarkdownDescription: "The cloud region of the Private Link target (e.g., us-east-1 on AWS, eastus on Azure)."},
			"vpc_endpoint_id":            schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}, MarkdownDescription: "The VPC Endpoint ID (e.g., vpce-xxxxxxxxxxxxxxxxx) that connects to Artie's endpoint service."},
			"az_ids":                     schema.ListAttribute{ElementType: types.StringType, Optional: true, MarkdownDescription: "AWS only: list of Availability Zone IDs where the PrivateLink endpoint is available (e.g., [\"use1-az1\", \"use1-az2\"]). Required with `vpc_service_name` for AWS; conflicts with `private_link_service_alias`."},
			"private_link_service_alias": schema.StringAttribute{Optional: true, MarkdownDescription: "Azure only: the alias of the Private Link Service to connect to. Conflicts with `vpc_service_name` and `az_ids`.", Validators: []validator.String{trimmedNonEmptyString}},
			"status":                     schema.StringAttribute{Computed: true, MarkdownDescription: "The status of the PrivateLink connection (e.g., available, pending)."},
			"dns_entry":                  schema.StringAttribute{Computed: true, MarkdownDescription: "The DNS entry for the PrivateLink connection."},
			"cloud_provider":             schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}, MarkdownDescription: "The cloud provider of the Private Link target (`aws`, `azure` or `gcp`), derived by Artie from the target."},
			"data_plane_name":            schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}, MarkdownDescription: "The data plane name associated with this PrivateLink connection. If not provided, it will be computed by the server."},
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

	readyConn, err := r.waitForPrivateLinkAvailable(ctx, conn)
	// Record the created resource in state even if waiting fails so Terraform taints and replaces it instead of orphaning it.
	r.SetStateData(ctx, &resp.State, &resp.Diagnostics, *readyConn)
	if err != nil {
		resp.Diagnostics.AddError("PrivateLink connection did not become available", err.Error())
		return
	}
}

// waitForPrivateLinkAvailable polls GET /privatelink-connections/{uuid} until the connection reaches "available"
// (so dns_entry is populated for downstream connectors in the same apply), hits a terminal failure state, or times out.
func (r *PrivateLinkResource) waitForPrivateLinkAvailable(ctx context.Context, conn *openapi.PayloadsPrivateLinkConnection) (*openapi.PayloadsPrivateLinkConnection, error) {
	latest := conn
	deadline := time.Now().Add(privateLinkReadyTimeout)
	uuid := conn.Uuid.String()

	for {
		ready, err := checkPrivateLinkReadyStatus(latest)
		if err != nil {
			return latest, err
		}
		if ready {
			return latest, nil
		}
		if time.Now().After(deadline) {
			return latest, fmt.Errorf("timed out after %s waiting for PrivateLink connection %s to become available (last status: %q)", privateLinkReadyTimeout, uuid, latest.Status)
		}

		tflog.Info(ctx, fmt.Sprintf("PrivateLink connection %s has status %q, polling again in %s", uuid, latest.Status, privateLinkReadyPollInterval))
		timer := time.NewTimer(privateLinkReadyPollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return latest, ctx.Err()
		case <-timer.C:
		}

		polled, err := artieclient.JSON200(r.client.PrivateLinkConnectionDetailWithResponse(ctx, uuid))
		if err != nil {
			return latest, err
		}
		latest = polled
	}
}

func checkPrivateLinkReadyStatus(conn *openapi.PayloadsPrivateLinkConnection) (bool, error) {
	switch strings.ToLower(conn.Status) {
	case "available":
		return true, nil
	case "errored", "failed", "rejected", "deleted", "expired":
		if conn.ProvisioningError != nil {
			if *conn.ProvisioningError != "" {
				return false, fmt.Errorf("PrivateLink connection %s entered %q status: %s", conn.Uuid.String(), conn.Status, *conn.ProvisioningError)
			}
		}
		return false, fmt.Errorf("PrivateLink connection %s entered %q status", conn.Uuid.String(), conn.Status)
	default:
		return false, nil
	}
}

func (r *PrivateLinkResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	uuid, hasError := r.GetUUIDFromState(ctx, req.State, &resp.Diagnostics)
	if hasError {
		return
	}

	conn, err := artieclient.JSON200(r.client.PrivateLinkConnectionDetailWithResponse(ctx, uuid))
	if errors.Is(err, artieclient.ErrNotFound) {
		resp.State.RemoveResource(ctx) // deleted outside Terraform, so the next apply recreates it
		return
	}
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

	r.SetStateData(ctx, &resp.State, &resp.Diagnostics, *conn)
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
