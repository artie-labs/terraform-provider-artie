package provider

import (
	"context"
	"fmt"
	"slices"

	"terraform-provider-artie/internal/artieclient"
	"terraform-provider-artie/internal/lib"
	"terraform-provider-artie/internal/openapi"
	"terraform-provider-artie/internal/provider/tfmodels"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Ensure provider defined types fully satisfy framework interfaces.
var _ resource.Resource = &SourceReaderResource{}
var _ resource.ResourceWithConfigure = &SourceReaderResource{}
var _ resource.ResourceWithImportState = &SourceReaderResource{}

func NewSourceReaderResource() resource.Resource {
	return &SourceReaderResource{}
}

type SourceReaderResource struct {
	client *openapi.ClientWithResponses
}

func (r *SourceReaderResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_source_reader"
}

func (r *SourceReaderResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Artie Source Reader resource. This represents a process that reads data from a source connector and inserts it info Kafka. A Source Reader can be used by multiple Pipelines, e.g. to read from a single PostgreSQL replication slot and copy the data to multiple destinations.",
		Attributes: map[string]schema.Attribute{
			"uuid":           schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"connector_uuid": schema.StringAttribute{Required: true, MarkdownDescription: "The source connector that we should read data from."},
			"name": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
				MarkdownDescription: "An optional human-readable label for this source reader. If left out, it keeps the value already saved on the source reader; set it to `\"\"` to clear it.",
			},
			"data_plane_name": schema.StringAttribute{
				MarkdownDescription: "The name of the data plane to deploy this source reader in. If this is not set, we will use the default data plane for your account. To see the full list of supported data planes on your account, click on 'New pipeline' in our UI. Moving an existing source reader to a different data plane destroys and recreates it, so change the data plane of its connector and the pipelines that use it in the same apply. " + dataPlaneReplaceNote,
				Optional:            true,
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown(), dataPlaneRequiresReplace()},
			},
			"is_shared":                          schema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}, MarkdownDescription: "If set to true, this source reader can be used by multiple pipelines."},
			"database_name":                      schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString(""), PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}, MarkdownDescription: "The name of the database we should read data from in the source connector. This should be specified if the source connector's type is DocumentDB, MongoDB, MySQL, MS SQL, Oracle (this maps to the service name), or PostgreSQL."},
			"oracle_container_name":              schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString(""), PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}, MarkdownDescription: "The name of the container (pluggable database) if the source type is Oracle and you are using a container database."},
			"oracle_snapshot_service_name":       schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}, MarkdownDescription: "The service name backfills use on the connector's `snapshot_host`, when the replica (for example an Active Data Guard standby) has a different service name from `database_name`. Ignored when the connector has no `snapshot_host`. This is only applicable if the source type is Oracle."},
			"backfill_batch_size":                schema.Int64Attribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()}, MarkdownDescription: "The number of rows to read from the source database in each batch while backfilling. Maximum allowed value is 50,000. Default is 25,000."},
			"enable_heartbeats":                  schema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}, MarkdownDescription: "If the source database is a very low-traffic PostgreSQL database (e.g., a dev database) and is running on Amazon RDS, we recommend setting this to true to prevent WAL growth issues. This is only applicable if the source type is PostgreSQL."},
			"one_topic_per_schema":               schema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}, MarkdownDescription: "If set to true, Artie will write all incoming CDC events into a single Kafka topic per schema. This is currently only supported if your source is Oracle and your account has this feature enabled."},
			"postgres_publication_name_override": schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}, MarkdownDescription: "If set, this will override the name of the PostgreSQL publication. Otherwise, we will use our default value, `dbz_publication`. This is only applicable if the source type is PostgreSQL."},
			"postgres_publication_mode":          schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}, MarkdownDescription: "This should be set to `filtered` if the PostgreSQL publication in the source database is not set to include `ALL TABLES`. If that's the case, you will need to explicitly add tables to the publication. Otherwise, this should be set to `\"\"`."},
			"postgres_replication_slot_override": schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}, MarkdownDescription: "If set, this will override the name of the PostgreSQL replication slot. Otherwise, we will use our default value, `artie`. This is only applicable if the source type is PostgreSQL."},
			"publish_via_partition_root":         schema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}, MarkdownDescription: "If set to true, changes to partitioned tables will be published using the root partitioned table's identity rather than the actual partition that was changed (The API defaults this to true). This is only applicable if the source type is PostgreSQL."},
			"composite_types_as_text":            schema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}, MarkdownDescription: "If set to true, Postgres composite (row) type columns will be replicated as their text representation (e.g. (book,abc123)) instead of being stored as Base64 encoded strings. This is only applicable if the source type is PostgreSQL. Defaults to false."},
			"replicate_truncates":                schema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}, MarkdownDescription: "If set to true, a `TRUNCATE` of a streamed PostgreSQL table empties its destination table. On the Kafka queue, every record of a table then goes to one partition. Tables unified across schemas, single partitions of a partitioned table, and tables in soft delete, history or append-only mode skip truncates. This is only applicable if the source type is PostgreSQL. Defaults to false."},
			"enable_relation_message_caching":    schema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}, MarkdownDescription: "If set to true, Artie will reuse unchanged PostgreSQL relation metadata while processing CDC events, reducing redundant schema lookups. This is a beta feature and only applicable if the source type is PostgreSQL. Defaults to false."},
			"use_failover_replication_slot":      schema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}, MarkdownDescription: "If set to true, Artie creates missing PostgreSQL logical replication slots with failover support so PostgreSQL 17 can synchronize them to physical standbys. Existing slots are reused unchanged. This is only applicable if the source type is PostgreSQL 17 or later. Defaults to false."},
			"use_advance_on_primary_keep_alive":  schema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}, MarkdownDescription: "If set to true, Artie will use the `pg_logical_emit_message` function to advance the replication slot LSN on keepalive messages from the primary. This is only applicable if the source type is PostgreSQL."},
			"enable_unify_across_schemas":        schema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}, MarkdownDescription: "If set to true, you can specify tables that should be generalized to all schemas, meaning we will sync all tables with the same name into the same destination table. This is useful if you have multiple identical schemas and want to fan-in the data. This is only applicable if the source type is PostgreSQL."},
			"unify_across_schemas_regex":         schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}, MarkdownDescription: "If unify across schemas is enabled, this is an additional regex pattern that you can use to filter which schemas should be unified. This is only applicable if the source type is PostgreSQL."},
			"mssql_replication_method":           schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}, MarkdownDescription: "If unset, we will use the default replication method (Capture Instances). Other values: `change_tracking`, `trn_log_backup`. This is only applicable if the source type is Microsoft SQL Server."},
			"archive_connector_uuid":             schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.String{archiveConnectorPlanModifier{}}, MarkdownDescription: "This can point to an `artie_connector` resource of type `smb_share` that holds the transaction log backup files we should read from. This is only applicable if the source type is Microsoft SQL Server and `mssql_replication_method` is set to `trn_log_backup`. Removing it from your config keeps the current share; switching to another `mssql_replication_method` unlinks it."},
			"enable_unify_across_databases":      schema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}, MarkdownDescription: "If set to true, you can specify multiple databases within your Microsoft SQL Server that we should sync data from, and we will unify tables with the same name and schema into a single destination table. This is useful if you have multiple identical databases and want to fan-in the data. This is only applicable if the source type is Microsoft SQL Server and `mssql_replication_method` is set to `change_tracking` or `trn_log_backup`."},
			"databases_to_unify":                 schema.ListAttribute{Optional: true, Computed: true, ElementType: types.StringType, PlanModifiers: []planmodifier.List{listplanmodifier.UseStateForUnknown()}, MarkdownDescription: "If `enable_unify_across_databases` is set to true, this should be a list of databases within your Microsoft SQL Server that we should sync data from. All tables that you opt into being unified should exist in each of these databases. This is only applicable if the source type is Microsoft SQL Server."},
			"status_override": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Only available if the source reader has `is_shared` set to true. This setting overrides the source reader status after update. Currently only `paused` is supported. If set to `paused`, a shared source reader will be paused instead of deployed after an update. This cannot be set on creation.",
				Validators:          []validator.String{stringvalidator.OneOf("paused")},
			},
			"disable_auto_fetch_tables":      schema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}, MarkdownDescription: "If set to true, Artie will not automatically fetch tables from the source database on the UI. This is useful if you have a large number of tables and you want to manually specify the schema before we fetch all the tables."},
			"mongodb_deployment_scoped_mode": schema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}, MarkdownDescription: "If set to true, Artie reads one change stream for the whole MongoDB cluster instead of one per database, so a pipeline can include collections from several databases. Each table's `schema` should be set to the collection's database. Pipelines can then set `use_same_schema_as_source` to write each database to its own destination schema. This is only applicable if the source type is MongoDB. Defaults to false."},
			"message_compression":            schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}, Validators: []validator.String{stringvalidator.OneOf("gzip", "")}, MarkdownDescription: "When set to `gzip`, large Kafka messages produced by this source reader will be gzip-compressed before being sent. Transfer must be deployed with decompression support before enabling this. Valid values: `gzip` or omit/empty to disable."},
			"tables": schema.MapNestedAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "A map of tables from the source database that you want this source reader to include CDC events for. This should be specified if (and only if) the source reader has `is_shared` set to true, and it must include all tables that are specified in the `tables` attribute of any pipeline that uses this source reader. The key for each table should be formatted as `schema_name.table_name` if your source database uses schemas, otherwise just `table_name`.",
				NestedObject: schema.NestedAttributeObject{
					// All non-required table attributes must use UseNonNullStateForUnknown() to prevent errors when adding a new table (see https://github.com/hashicorp/terraform-plugin-framework/issues/1197)
					Attributes: map[string]schema.Attribute{
						"name":                        schema.StringAttribute{Required: true, MarkdownDescription: "The name of the table in the source database."},
						"schema":                      schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString(""), PlanModifiers: []planmodifier.String{stringplanmodifier.UseNonNullStateForUnknown()}, MarkdownDescription: "The name of the schema the table belongs to in the source database. This must be specified if your source database uses schemas (such as PostgreSQL), e.g. `public`. For a MongoDB source reader with `mongodb_deployment_scoped_mode` set to true, this is the collection's database."},
						"is_partitioned":              schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(false), PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseNonNullStateForUnknown()}, Validators: []validator.Bool{deprecatedFalseBoolValidator{}}, DeprecationMessage: "This field is deprecated and ignored by the API. It will be removed in a future version.", MarkdownDescription: "Deprecated: this field is no longer used and is ignored by the API; it must be left unset or false. It will be removed in a future version."},
						"columns_to_exclude":          schema.ListAttribute{Optional: true, ElementType: types.StringType, MarkdownDescription: "An optional list of columns to exclude from CDC events. This cannot be used if `columns_to_include` is also specified."},
						"columns_to_include":          schema.ListAttribute{Optional: true, ElementType: types.StringType, MarkdownDescription: "An optional list of columns to include in CDC events. If not provided, all columns will be included. This cannot be used if `columns_to_exclude` is also specified."},
						"child_partition_schema_name": schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString(""), PlanModifiers: []planmodifier.String{stringplanmodifier.UseNonNullStateForUnknown()}, Validators: []validator.String{deprecatedEmptyStringValidator{}}, DeprecationMessage: "This field is deprecated and ignored by the API. It will be removed in a future version.", MarkdownDescription: "Deprecated: this field is no longer used and is ignored by the API; it must be left unset or empty. It will be removed in a future version."},
						"unify_across_schemas":        schema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseNonNullStateForUnknown()}, MarkdownDescription: "This should be set to true for any tables that you intend to unify across schemas in any pipeline that uses this source reader. This is only applicable if the source reader has `enable_unify_across_schemas` set to true."},
						"unify_across_databases":      schema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseNonNullStateForUnknown()}, MarkdownDescription: "This should be set to true for any tables that you intend to unify across databases in any pipeline that uses this source reader. This is only applicable if the source reader has `enable_unify_across_databases` set to true and `databases_to_unify` filled."},
					},
				},
			},
		},
	}
}

func (r *SourceReaderResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *SourceReaderResource) GetUUIDFromState(ctx context.Context, state tfsdk.State, diagnostics *diag.Diagnostics) (string, bool) {
	var stateData tfmodels.SourceReader
	diagnostics.Append(state.Get(ctx, &stateData)...)
	return stateData.UUID.ValueString(), diagnostics.HasError()
}

func (r *SourceReaderResource) GetPlanData(ctx context.Context, plan tfsdk.Plan, diagnostics *diag.Diagnostics) (tfmodels.SourceReader, bool) {
	var planData tfmodels.SourceReader
	diagnostics.Append(plan.Get(ctx, &planData)...)
	return planData, diagnostics.HasError()
}

func (r *SourceReaderResource) SetStateData(ctx context.Context, state *tfsdk.State, diagnostics *diag.Diagnostics, apiSourceReader openapi.PayloadsSourceReader, statusOverride types.String) {
	sourceReader, diags := tfmodels.SourceReaderFromAPIModel(ctx, apiSourceReader)
	diagnostics.Append(diags...)
	if diagnostics.HasError() {
		return
	}

	sourceReader.StatusOverride = statusOverride
	diagnostics.Append(state.Set(ctx, sourceReader)...)
}

func validateSourceReaderConfig(ctx context.Context, configData tfmodels.SourceReader) diag.Diagnostics {
	var diags diag.Diagnostics

	if configData.BackfillBatchSize.ValueInt64() > 50000 {
		diags.AddError("Invalid backfill batch size", "The maximum allowed value for `backfill_batch_size` is 50,000.")
	}

	if configData.IsShared.ValueBool() {
		if configData.Tables.IsNull() {
			diags.AddError("Invalid table configuration", "You must specify a `tables` block if `is_shared` is set to true.")
		} else if !configData.Tables.IsUnknown() && len(configData.Tables.Elements()) == 0 {
			diags.AddError("Invalid table configuration", "You must specify at least one table in the `tables` block if `is_shared` is set to true.")
		}
	} else {
		if tfmodels.IsKnown(configData.Tables) {
			diags.AddError("Invalid table configuration", "You should not specify a `tables` block if `is_shared` is set to false.")
		}
		if configData.StatusOverride.ValueString() != "" {
			diags.AddError("Invalid configuration", "`status_override` is only applicable if `is_shared` is set to true.")
		}
	}

	if tfmodels.IsKnown(configData.Tables) {
		tables := map[string]tfmodels.SourceReaderTable{}
		diags.Append(configData.Tables.ElementsAs(ctx, &tables, false)...)
		for tableKey, table := range tables {
			expectedKey := table.Name.ValueString()
			if table.Schema.ValueString() != "" {
				expectedKey = fmt.Sprintf("%s.%s", table.Schema.ValueString(), table.Name.ValueString())
			}
			if tableKey != expectedKey {
				diags.AddError("Table key mismatch", fmt.Sprintf("Table key %q should be %q instead.", tableKey, expectedKey))
			}
		}
	}

	// The API keeps the current share when it isn't given one, so an explicit "" would never match what's read back.
	if archive := configData.ArchiveConnectorUUID; tfmodels.IsKnown(archive) && archive.ValueString() == "" {
		diags.AddError("Invalid configuration", "`archive_connector_uuid` can't be empty. Leave it out instead.")
	}

	if configData.ArchiveConnectorUUID.ValueString() != "" && !configData.MSSQLReplicationMethod.IsUnknown() && configData.MSSQLReplicationMethod.ValueString() != "trn_log_backup" {
		diags.AddError("Invalid configuration", "`archive_connector_uuid` is only applicable if `mssql_replication_method` is set to `trn_log_backup`.")
	}

	if configData.EnableUnifyAcrossDatabases.ValueBool() {
		if !supportsUnifyAcrossDatabases(configData.MSSQLReplicationMethod) {
			diags.AddError("Invalid configuration", "`enable_unify_across_databases` is only applicable if `mssql_replication_method` is set to `change_tracking` or `trn_log_backup`.")
		} else if configData.DatabasesToUnify.IsNull() || len(configData.DatabasesToUnify.Elements()) == 0 {
			diags.AddError("Invalid configuration", "You must specify `databases_to_unify` if `enable_unify_across_databases` is set to true.")
		} else if !configData.DatabaseName.IsUnknown() {
			databasesToUnify := []string{}
			diags.Append(configData.DatabasesToUnify.ElementsAs(ctx, &databasesToUnify, false)...)
			if !slices.Contains(databasesToUnify, configData.DatabaseName.ValueString()) {
				diags.AddError("Invalid configuration", "`databases_to_unify` should include the database you specified for `database_name`.")
			}
		}
	}

	return diags
}

// supportsUnifyAcrossDatabases reports whether Reader can unify tables across databases for an MSSQL replication method.
// An unknown method is checked once it's known.
func supportsUnifyAcrossDatabases(method types.String) bool {
	if method.IsUnknown() {
		return true
	}
	return slices.Contains([]string{"change_tracking", "trn_log_backup"}, method.ValueString())
}

// deprecatedFalseBoolValidator rejects true on deprecated bool attributes the API no longer accepts,
// so configs fail at validate/plan time instead of producing an inconsistent result after apply.
type deprecatedFalseBoolValidator struct{}

func (deprecatedFalseBoolValidator) Description(context.Context) string {
	return "must be false because this field is deprecated and ignored by the API"
}

func (v deprecatedFalseBoolValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (deprecatedFalseBoolValidator) ValidateBool(_ context.Context, req validator.BoolRequest, resp *validator.BoolResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if req.ConfigValue.ValueBool() {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Deprecated attribute is ignored",
			fmt.Sprintf("`%s` is deprecated and ignored by the Artie API. Remove it from your config or set it to false.", req.Path),
		)
	}
}

// deprecatedEmptyStringValidator rejects non-empty values on deprecated string attributes the API no longer accepts,
// so configs fail at validate/plan time instead of producing an inconsistent result after apply.
type deprecatedEmptyStringValidator struct{}

func (deprecatedEmptyStringValidator) Description(context.Context) string {
	return "must be empty because this field is deprecated and ignored by the API"
}

func (v deprecatedEmptyStringValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (deprecatedEmptyStringValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if req.ConfigValue.ValueString() != "" {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Deprecated attribute is ignored",
			fmt.Sprintf("`%s` is deprecated and ignored by the Artie API. Remove it from your config or leave it empty.", req.Path),
		)
	}
}

// archiveConnectorPlanModifier keeps the archive connector from state when it's left out of the config, except that the API
// unlinks it from a source reader that stops using `trn_log_backup`.
type archiveConnectorPlanModifier struct{}

func (archiveConnectorPlanModifier) Description(context.Context) string {
	return "Keeps the archive connector unless mssql_replication_method moves off trn_log_backup."
}

func (m archiveConnectorPlanModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (archiveConnectorPlanModifier) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.ConfigValue.IsNull() || !req.PlanValue.IsUnknown() || req.StateValue.IsNull() {
		return
	}

	// Read the method from config, not the plan: when it's left out of the config it can still be unknown in the plan here,
	// since attribute plan modifiers don't run in a set order. Left out, it keeps its state value (UseStateForUnknown).
	var method types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("mssql_replication_method"), &method)...)
	if method.IsNull() {
		resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("mssql_replication_method"), &method)...)
	}
	if method.IsUnknown() {
		return
	}
	if method.ValueString() == "trn_log_backup" {
		resp.PlanValue = req.StateValue
	} else {
		resp.PlanValue = types.StringValue("")
	}
}

func (r *SourceReaderResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var configData tfmodels.SourceReader
	resp.Diagnostics.Append(req.Config.Get(ctx, &configData)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(validateSourceReaderConfig(ctx, configData)...)
}

func (r *SourceReaderResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	planData, hasError := r.GetPlanData(ctx, req.Plan, &resp.Diagnostics)
	if hasError {
		return
	}

	if planData.StatusOverride.ValueString() != "" {
		resp.Diagnostics.AddError("Invalid configuration", "You cannot create a source reader in a paused state. Please remove the status_override from your config, you can update the status of a running source reader.")
		return
	}

	apiModel, diags := planData.ToAPIPayload(ctx)
	resp.Diagnostics.Append(diags...)
	if diags.HasError() {
		return
	}

	if err := r.validate(ctx, apiModel); err != nil {
		resp.Diagnostics.AddError("Unable to create Source Reader", err.Error())
		return
	}

	createReq := tfmodels.SourceReaderCreateRequestFromAPIModel(apiModel)
	sourceReader, err := artieclient.JSON200(r.client.SourceReaderCreateWithResponse(ctx, createReq))
	if err != nil {
		resp.Diagnostics.AddError("Unable to create Source Reader", err.Error())
		return
	}

	r.SetStateData(ctx, &resp.State, &resp.Diagnostics, *sourceReader, planData.StatusOverride)

	if lib.RemovePtr(sourceReader.IsShared) {
		if err := artieclient.CheckResponse(r.client.SourceReaderDeployWithResponse(ctx, sourceReader.Uuid.String())); err != nil {
			resp.Diagnostics.AddError("Unable to deploy Source Reader", err.Error())
		}
	}
}

func (r *SourceReaderResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var stateData tfmodels.SourceReader
	resp.Diagnostics.Append(req.State.Get(ctx, &stateData)...)
	if resp.Diagnostics.HasError() {
		return
	}

	sourceReader, err := artieclient.JSON200(r.client.SourceReaderDetailWithResponse(ctx, stateData.UUID.ValueString()))
	if err != nil {
		resp.Diagnostics.AddError("Unable to read Source Reader", err.Error())
		return
	}

	r.SetStateData(ctx, &resp.State, &resp.Diagnostics, *sourceReader, stateData.StatusOverride)
}

func (r *SourceReaderResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	planData, hasError := r.GetPlanData(ctx, req.Plan, &resp.Diagnostics)
	if hasError {
		return
	}

	apiModel, diags := planData.ToAPIModel(ctx)
	resp.Diagnostics.Append(diags...)
	if diags.HasError() {
		return
	}

	if err := r.validate(ctx, apiModel); err != nil {
		resp.Diagnostics.AddError("Unable to update Source Reader", err.Error())
		return
	}

	updatedSourceReader, err := artieclient.JSON200(r.client.SourceReaderUpdateWithResponse(ctx, apiModel.Uuid.String(), apiModel))
	if err != nil {
		resp.Diagnostics.AddError("Unable to update Source Reader", err.Error())
		return
	}

	r.SetStateData(ctx, &resp.State, &resp.Diagnostics, *updatedSourceReader, planData.StatusOverride)

	if lib.RemovePtr(updatedSourceReader.IsShared) {
		if planData.StatusOverride.ValueString() == "paused" {
			if err := artieclient.CheckResponse(r.client.SourceReaderUpdateStatusWithResponse(ctx, updatedSourceReader.Uuid.String(), openapi.RouterSourceReaderUpdateStatusRequest{
				Status: openapi.EnumsSourceReaderStatusPaused,
			})); err != nil {
				resp.Diagnostics.AddError("Unable to pause Source Reader", err.Error())
			}
		} else {
			if err := artieclient.CheckResponse(r.client.SourceReaderDeployWithResponse(ctx, updatedSourceReader.Uuid.String())); err != nil {
				resp.Diagnostics.AddError("Unable to deploy Source Reader", err.Error())
			}
		}
	}
}

func (r *SourceReaderResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	sourceReaderUUID, hasError := r.GetUUIDFromState(ctx, req.State, &resp.Diagnostics)
	if hasError {
		return
	}

	if err := artieclient.CheckResponse(r.client.SourceReaderDeleteWithResponse(ctx, sourceReaderUUID)); err != nil {
		resp.Diagnostics.AddError("Unable to delete Source Reader", err.Error())
		return
	}
}

// validate runs the API's checks against an unsaved source reader.
func (r *SourceReaderResource) validate(ctx context.Context, sourceReader openapi.PayloadsSourceReader) error {
	resp, err := r.client.SourceReaderValidateUnsavedWithResponse(ctx, openapi.RouterSourceReaderValidateUnsavedRequest{SourceReader: sourceReader})
	if err := artieclient.CheckResponse(resp, err); err != nil {
		return err
	}
	if resp.JSON200 != nil && resp.JSON200.Error != "" {
		return fmt.Errorf("source reader validation failed: %s", resp.JSON200.Error)
	}
	return nil
}

func (r *SourceReaderResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("uuid"), req, resp)
}
