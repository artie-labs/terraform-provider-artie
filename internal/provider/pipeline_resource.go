package provider

import (
	"context"
	"fmt"
	"regexp"

	"terraform-provider-artie/internal/artieclient"
	"terraform-provider-artie/internal/lib"
	"terraform-provider-artie/internal/openapi"
	"terraform-provider-artie/internal/provider/tfmodels"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/int32validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
)

// Ensure provider defined types fully satisfy framework interfaces.
var _ resource.Resource = &PipelineResource{}
var _ resource.ResourceWithConfigure = &PipelineResource{}
var _ resource.ResourceWithImportState = &PipelineResource{}
var _ resource.ResourceWithModifyPlan = &PipelineResource{}

// regexPairs are the new-table ignore/include regexes; the API rejects both of a pair being set.
var regexPairs = [][2]string{
	{"auto_replicate_ignore_regex", "auto_replicate_include_regex"},
	{"auto_enable_history_ignore_regex", "auto_enable_history_include_regex"},
}

func NewPipelineResource() resource.Resource {
	return &PipelineResource{}
}

type PipelineResource struct {
	client *openapi.ClientWithResponses
}

func (r *PipelineResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_pipeline"
}

func (r *PipelineResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Artie Pipeline resource. This represents a pipeline that syncs data from a single source (e.g., Postgres) to a single destination (e.g., Snowflake).",
		Attributes: map[string]schema.Attribute{
			"uuid":                        schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"name":                        schema.StringAttribute{Required: true, MarkdownDescription: "The human-readable name of the pipeline. This is used only as a label and can contain any characters."},
			"source_reader_uuid":          schema.StringAttribute{Required: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}, MarkdownDescription: "This must point to an `artie_source_reader` resource."},
			"destination_connector_uuid":  schema.StringAttribute{Required: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}, MarkdownDescription: "This must point to an `artie_connector` resource that represents the destination database."},
			"snowflake_eco_schedule_uuid": schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}, MarkdownDescription: "If the pipeline's destination is Snowflake, this can point to a Snowflake Eco Mode Schedule that will be used to adjust the pipeline's flush rules according to a schedule. Schedules are created in our UI; if this is not set, any schedule already attached to the pipeline is left unchanged."},
			"encryption_key_uuid":         schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}, MarkdownDescription: "UUID of an `artie_encryption_key` to use for column-level encryption. Required if any table has `columns_to_encrypt` set."},
			"column_hashing_salt_uuid":    schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}, MarkdownDescription: "UUID of an `artie_column_hashing_salt` used when hashing column values. Required if any table has `columns_to_hash` set."},
			"tables": schema.MapNestedAttribute{
				Required:            true,
				MarkdownDescription: "A map of tables from the source database that you want to replicate to the destination. The key for each table should be formatted as `schema_name.table_name` if your source database uses schemas, otherwise just `table_name`.",
				NestedObject: schema.NestedAttributeObject{
					// All non-required table attributes must use UseNonNullStateForUnknown() to prevent errors when adding a new table (see https://github.com/hashicorp/terraform-plugin-framework/issues/1197)
					Attributes: map[string]schema.Attribute{
						"uuid":                         schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseNonNullStateForUnknown()}},
						"name":                         schema.StringAttribute{Required: true, MarkdownDescription: "The name of the table in the source database."},
						"schema":                       schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseNonNullStateForUnknown()}, MarkdownDescription: "The name of the schema the table belongs to in the source database. This must be specified if your source database uses schemas (such as PostgreSQL), e.g. `public`. For a MongoDB source reader with `mongodb_deployment_scoped_mode` set to true, this is the collection's database."},
						"enable_history_mode":          schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(false), PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseNonNullStateForUnknown()}, MarkdownDescription: "If set to true, we will create an additional table in the destination (suffixed with `__history`) to store all changes to the source table over time."},
						"disable_replication":          schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(false), PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseNonNullStateForUnknown()}, MarkdownDescription: "If set to true along with `enable_history_mode`, this table will only replicate to the history table and not the main destination table."},
						"alias":                        schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseNonNullStateForUnknown()}, MarkdownDescription: "An optional alias for the table. If set, this will be the name of the destination table."},
						"columns_to_exclude":           schema.ListAttribute{Optional: true, Computed: true, ElementType: types.StringType, PlanModifiers: []planmodifier.List{listplanmodifier.UseNonNullStateForUnknown()}, MarkdownDescription: "An optional list of columns to exclude from syncing to the destination."},
						"columns_to_include":           schema.ListAttribute{Optional: true, Computed: true, ElementType: types.StringType, PlanModifiers: []planmodifier.List{listplanmodifier.UseNonNullStateForUnknown()}, MarkdownDescription: "An optional list of columns to include in replication. If not provided, all columns will be replicated. A pipeline can only have one of `columns_to_include` or `columns_to_exclude` set in any of its tables."},
						"primary_keys_override":        schema.ListAttribute{Optional: true, Computed: true, ElementType: types.StringType, PlanModifiers: []planmodifier.List{listplanmodifier.UseNonNullStateForUnknown()}, MarkdownDescription: "An optional ordered list of source columns to use as the table's primary key. For Postgres, this requires the table to have REPLICA IDENTITY FULL."},
						"columns_to_hash":              schema.ListAttribute{Optional: true, Computed: true, ElementType: types.StringType, PlanModifiers: []planmodifier.List{listplanmodifier.UseNonNullStateForUnknown()}, MarkdownDescription: "An optional list of columns to hash in the destination. Values for these columns will be obscured with a one-way hash."},
						"columns_to_compress":          schema.ListAttribute{Optional: true, Computed: true, ElementType: types.StringType, PlanModifiers: []planmodifier.List{listplanmodifier.UseNonNullStateForUnknown()}, MarkdownDescription: "An optional list of columns to compress using transparent GZIP compression. This can help reduce Kafka payload sizes for columns with large values."},
						"columns_to_encrypt":           schema.ListAttribute{Optional: true, Computed: true, ElementType: types.StringType, PlanModifiers: []planmodifier.List{listplanmodifier.UseNonNullStateForUnknown()}, MarkdownDescription: "An optional list of columns to encrypt during replication. Requires `encryption_key_uuid` to be set on the pipeline."},
						"encrypt_jsonb_columns":        schema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseNonNullStateForUnknown()}, MarkdownDescription: "If set to true, all JSONB (struct) columns will be automatically encrypted before writing to the destination. Requires `encryption_key_uuid` to be set on the pipeline."},
						"skip_deletes":                 schema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseNonNullStateForUnknown()}, MarkdownDescription: "If set to true, we will skip delete events for this table and only process insert and update events."},
						"unify_across_schemas":         schema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseNonNullStateForUnknown()}, MarkdownDescription: "If set to true, we will replicate tables with the same name from all schemas into the same destination table. This is only applicable if the source reader has `enable_unify_across_schemas` set to true. You should still specify a schema name where this table exists; we will use that schema to fetch metadata for the table and validate its configuration."},
						"unify_across_databases":       schema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseNonNullStateForUnknown()}, MarkdownDescription: "If set to true, we will replicate tables with the same name and schema name from all specified databases into the same destination table. This is only applicable if the source reader has `enable_unify_across_databases` set to true and `databases_to_unify` filled."},
						"backfill_history_table":       schema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseNonNullStateForUnknown()}, MarkdownDescription: "If set to true, Artie will backfill the history table with existing data. This is only applicable if `enable_history_mode` is set to true."},
						"cursor_column":                schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseNonNullStateForUnknown()}, MarkdownDescription: "The column a ClickHouse MergeTree table is streamed by — an integer, DateTime, or DateTime64 that grows with every insert. Leave empty for a ReplacingMergeTree with a version column. This is only applicable if the source is ClickHouse."},
						"ctid_backfill":                schema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseNonNullStateForUnknown()}, MarkdownDescription: "If set to true, enables CTID backfill for this table. This is only applicable if the source type is `postgres`."},
						"ctid_chunk_size":              schema.Int64Attribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Int64{int64planmodifier.UseNonNullStateForUnknown()}, Validators: []validator.Int64{int64validator.Between(100000, 1000000)}, MarkdownDescription: "The chunk size to use for CTID backfill. This should be between 100,000 and 1,000,000. This is only applicable if the source type is `postgres` and `ctid_backfill` is set to true."},
						"ctid_max_parallelism":         schema.Int64Attribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Int64{int64planmodifier.UseNonNullStateForUnknown()}, Validators: []validator.Int64{int64validator.Between(5, 20)}, MarkdownDescription: "The maximum parallelism for CTID backfill. This should be between 5 and 20. This is only applicable if the source type is `postgres` and `ctid_backfill` is set to true."},
						"range_backfill":               schema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseNonNullStateForUnknown()}, MarkdownDescription: "If set to true, enables range-based parallel backfill for this table."},
						"range_chunk_size":             schema.Int64Attribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Int64{int64planmodifier.UseNonNullStateForUnknown()}, Validators: []validator.Int64{int64validator.AtLeast(0)}, MarkdownDescription: "The number of source rows or range units Artie should target per range backfill chunk. This is only applicable if `range_backfill` is set to true."},
						"range_max_parallelism":        schema.Int64Attribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Int64{int64planmodifier.UseNonNullStateForUnknown()}, Validators: []validator.Int64{int64validator.AtLeast(0)}, MarkdownDescription: "The maximum number of range backfill chunks Artie should process in parallel for this table. This is only applicable if `range_backfill` is set to true."},
						"range_batch_size":             schema.Int64Attribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Int64{int64planmodifier.UseNonNullStateForUnknown()}, Validators: []validator.Int64{int64validator.AtLeast(0)}, MarkdownDescription: "The batch size Artie should use while processing each range backfill chunk. Set to 0 to use Artie's default. This is only applicable if `range_backfill` is set to true."},
						"range_on_single_column_index": schema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseNonNullStateForUnknown()}, MarkdownDescription: "Postgres sources only, and only used when `range_backfill` is set to true. If set to true, a table without a single-column primary key is split on its partition key when that column has its own single-column index, otherwise on a column with a unique single-column index, instead of on the first column of its key. Changing this while the table is backfilling makes that table's backfill start over."},
						"skip_backfill":                schema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseNonNullStateForUnknown()}, MarkdownDescription: "If set to true, Artie will skip backfilling this table and only process new changes going forward."},
						"skip_no_op_updates":           schema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseNonNullStateForUnknown()}, MarkdownDescription: "If set to true, update events where the before and after rows are identical (after applying column inclusion/exclusion) will be skipped. Only supported for Postgres and requires REPLICA IDENTITY FULL."},
						"msm_flush_count":              schema.Int64Attribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Int64{int64planmodifier.UseNonNullStateForUnknown()}, Validators: []validator.Int64{int64validator.AtLeast(0)}, MarkdownDescription: "Multi-step merge: how many flushes Artie stages before merging into the destination table. `0` turns it off. Removing it from the config keeps the current value, so set it to `0` to turn it off. Force flush and Kafka cluster migrations temporarily set this to `0`, so applying a non-zero value during that window re-enables multi-step merge early."},
						"merge_predicates": schema.ListNestedAttribute{
							Optional:            true,
							Computed:            true,
							PlanModifiers:       []planmodifier.List{listplanmodifier.UseNonNullStateForUnknown()},
							MarkdownDescription: "Optional: if the destination table is partitioned, specify the partition column(s) and type. This helps merge performance and currently only applies to Snowflake and BigQuery. For BigQuery, only one column can be specified and it may be either a time-partitioned or an integer range-partitioned column; set `partition_type` to 'time' or 'integer' accordingly.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"partition_field": schema.StringAttribute{Required: true, MarkdownDescription: "The name of the column the destination table is partitioned by."},
									"partition_type":  schema.StringAttribute{Optional: true, MarkdownDescription: "The type of partition to use. One of 'time' or 'integer'. Required for BigQuery.", Validators: []validator.String{stringvalidator.OneOf("time", "integer")}},
									"partition_by":    schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.String{partitionByPlanModifier{}}, MarkdownDescription: "The time-partition granularity of the destination table. One of 'hourly', 'daily', 'monthly', or 'yearly'. Only applies to BigQuery time-partitioned columns and can't be set when `partition_type` is 'integer'; if omitted, the existing value (e.g. one set in the dashboard) is kept, and new predicates default to 'daily'.", Validators: []validator.String{stringvalidator.OneOf("hourly", "daily", "monthly", "yearly")}},
								},
							}},
						"soft_partitioning": schema.SingleNestedAttribute{
							Optional:            true,
							PlanModifiers:       []planmodifier.Object{objectplanmodifier.UseNonNullStateForUnknown()},
							MarkdownDescription: "Optional: configuration for soft partitioning of the destination table. This can improve query performance for large tables by partitioning data based on a specified column.",
							Attributes: map[string]schema.Attribute{
								"enabled": schema.BoolAttribute{
									Required:            true,
									MarkdownDescription: "Whether soft partitioning is enabled for this table.",
								},
								"partition_column": schema.StringAttribute{
									Required:            true,
									MarkdownDescription: "The column to use for soft partitioning. To prevent duplicate rows, the partition column should be immutable, for example `created_at`.",
								},
								"partition_frequency": schema.StringAttribute{
									Required:            true,
									MarkdownDescription: "The frequency of partitioning ('monthly' and 'daily' are supported).",
								},
								"max_partitions": schema.Int32Attribute{
									Required:            true,
									MarkdownDescription: "The maximum number of partitions to maintain.",
									Validators: []validator.Int32{
										int32validator.Between(1, 30),
									},
								},
							},
						},
					},
				},
			},
			"flush_rules": schema.SingleNestedAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "This contains rules for how often Artie should flush data to the destination. If not specified, Artie will provide default values. A flush will happen when any of the rules are met (e.g. 30 seconds since the last flush OR 150k rows OR 50MB of data).",
				PlanModifiers:       []planmodifier.Object{objectplanmodifier.UseStateForUnknown()},
				Attributes: map[string]schema.Attribute{
					"flush_interval_seconds": schema.Int64Attribute{
						Optional:            true,
						Computed:            true,
						MarkdownDescription: "The flush interval in seconds for how often Artie should flush data to the destination.",
						PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
					},
					"buffer_rows": schema.Int64Attribute{
						Optional:            true,
						Computed:            true,
						MarkdownDescription: "The number of rows to buffer before flushing to the destination.",
						PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
					},
					"flush_size_kb": schema.Int64Attribute{
						Optional:            true,
						Computed:            true,
						MarkdownDescription: "The size in kb of data to buffer before flushing to the destination.",
						PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
					},
				},
			},
			"destination_config": schema.SingleNestedAttribute{
				Required:            true,
				MarkdownDescription: "This contains configuration that pertains to the destination database but is specific to this pipeline. The basic connection settings for the destination, which can be shared by multiple pipelines, are stored in the corresponding `artie_connector` resource.",
				Attributes: map[string]schema.Attribute{
					"database": schema.StringAttribute{
						MarkdownDescription: "The name of the database that data should be synced to in the destination. This should be filled if the destination is MS SQL or Snowflake (unless `use_same_schema_as_source` is set to true), or with the dataset name if the destination is BigQuery.",
						Optional:            true,
						Computed:            true,
						Default:             stringdefault.StaticString(""),
						PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
					},
					"schema": schema.StringAttribute{
						MarkdownDescription: "The name of the schema or namespace that data should be synced to in the destination. This should be filled if the destination is MS SQL, Redshift, Iceberg, or Snowflake (unless `use_same_schema_as_source` is set to true).",
						Optional:            true,
						Computed:            true,
						Default:             stringdefault.StaticString(""),
						PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
					},
					"dataset": schema.StringAttribute{
						MarkdownDescription: "Deprecated: this is not sent to the API and must be left empty. For BigQuery, set the dataset name in `database` instead.",
						DeprecationMessage:  "`dataset` is not sent to the API. For BigQuery, set the dataset name in `database` instead.",
						Optional:            true,
						Computed:            true,
						Default:             stringdefault.StaticString(""),
						PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
					},
					"use_same_schema_as_source": schema.BoolAttribute{
						MarkdownDescription: "If set to true, each table from the source database will be synced to a schema with the same name as its source schema. This can only be used if both the source and destination support multiple schemas (e.g. PostgreSQL, Redshift, Snowflake, Databricks, etc). A MongoDB source supports this when its source reader has `mongodb_deployment_scoped_mode` set to true, and each collection's database is used as its schema.",
						Optional:            true,
						Computed:            true, Default: booldefault.StaticBool(false),
						PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
					},
					"schema_name_prefix": schema.StringAttribute{
						MarkdownDescription: "If `use_same_schema_as_source` is enabled, this prefix will be added to each schema name in the destination. This is useful if you want to namespace all of this pipeline's schemas in the destination.",
						Optional:            true,
						Computed:            true,
						Default:             stringdefault.StaticString(""),
						PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
					},
					"bucket": schema.StringAttribute{
						MarkdownDescription: "The name of the S3 or GCS bucket that data should be synced to. This should be filled if the destination is S3, GCS, or Iceberg with provider `s3tables` (for Iceberg S3 Tables, this bucket is where delta files will be stored). Not used for Iceberg REST catalog.",
						Optional:            true,
						Computed:            true,
						Default:             stringdefault.StaticString(""),
						PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
					},
					"table_name_separator": schema.StringAttribute{
						MarkdownDescription: "If provided, this is the separator between database, schema and table name. This is only applicable if the destination is S3 or GCS.",
						Optional:            true,
						Computed:            true,
						Default:             stringdefault.StaticString(""),
						PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
					},
					"folder": schema.StringAttribute{
						MarkdownDescription: "If provided, all files will be stored under this folder inside the S3 or GCS bucket. This is optional and only applies if the destination is S3 or GCS.",
						Optional:            true,
						Computed:            true,
						Default:             stringdefault.StaticString(""),
						PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
					},
					"create_iceberg_namespaces": schema.BoolAttribute{
						MarkdownDescription: "If set to true, Artie will automatically create namespaces if they don't exist. This is only applicable if the destination is Iceberg.",
						Optional:            true,
						Computed:            true,
						Default:             booldefault.StaticBool(false),
						PlanModifiers:       []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
					},
				},
			},
			"data_plane_name": schema.StringAttribute{
				MarkdownDescription: "The name of the data plane to use for this pipeline. If this is not set, we will use the default data plane for your account. To see the full list of supported data planes on your account, click on 'New pipeline' in our UI. Moving an existing pipeline to a different data plane destroys and recreates it (with a new UUID), so change the data plane of its source reader and destination connector in the same apply. " + dataPlaneReplaceNote,
				Optional:            true,
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown(), dataPlaneRequiresReplace()},
			},
			"drop_deleted_columns":                                 schema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}, MarkdownDescription: "If set to true, when a column is dropped from the source it will also be dropped in the destination."},
			"soft_delete_rows":                                     schema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}, MarkdownDescription: "If set to true, when a row is deleted from the source it will not be deleted from the destination. Instead, a new boolean column called `__artie_delete` will be added to the destination table to indicate which rows have been deleted in the source."},
			"include_artie_updated_at_column":                      schema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}, MarkdownDescription: "If set to true, Artie will add a new column called `__artie_updated_at` to the destination table to indicate when the row was last updated by Artie."},
			"artie_updated_at_column_name":                         schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}, Validators: []validator.String{stringvalidator.RegexMatches(regexp.MustCompile(`^[^A-Z]*$`), "must be lowercase, since Artie saves column names in lowercase")}, MarkdownDescription: "The name of the column that `include_artie_updated_at_column` adds, instead of `__artie_updated_at`. Set it to `\"\"` to go back to `__artie_updated_at`. Must be lowercase. Artie doesn't rename columns in tables it already created, so to change it, pause the pipeline and rename the column in the destination tables before resuming. Not supported when the destination is ClickHouse."},
			"include_database_updated_at_column":                   schema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}, MarkdownDescription: "If set to true, Artie will add a new column called `__artie_db_updated_at` to the destination table to indicate when the row was last updated by the source database."},
			"include_artie_operation_column":                       schema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}, MarkdownDescription: "If set to true, Artie will add a new column called `__artie_operation` to the destination table that indicates the operation type (insert, update, delete) for each row."},
			"include_full_source_table_name_column":                schema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}, MarkdownDescription: "If set to true, Artie will add a new column called `__artie_full_source_table_name` to the destination table containing the fully qualified source table name (e.g., schema.table). Useful when unifying tables across schemas/databases."},
			"include_full_source_table_name_column_as_primary_key": schema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}, MarkdownDescription: "If set to true, includes the full source table name column as part of the primary key in destination tables. Requires `include_full_source_table_name_column` to be true."},
			"include_source_metadata_column":                       schema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}, MarkdownDescription: "If set to true, Artie will add a new column called `__artie_source_metadata` to the destination table which will contain a JSON blob of metadata about the source event."},
			"default_source_schema":                                schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}, MarkdownDescription: "If set, tables from this schema will not be prefixed with this schema name in the destination. Tables from other schemas will be prefixed with their source schema name to avoid table name collisions (unless `use_same_schema_as_source` is set to true)."},
			"split_events_by_type":                                 schema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}, MarkdownDescription: "If set to true, Artie will split events by type and store them in separate tables. This is only applicable if the source is API."},
			"auto_replicate_new_tables":                            schema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}, MarkdownDescription: "If set to true, Artie will automatically start replicating any new tables that are created in the source database."},
			"auto_stop_dropped_tables":                             schema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseNonNullStateForUnknown()}, MarkdownDescription: "If set to true, Artie will automatically stop streaming tables that no longer exist in the source database, when it next checks the source for table changes. The destination table and its data are kept. On sources other than Postgres, a table Artie lost access to also counts as dropped. Pairs with `auto_replicate_new_tables`, and works best when Artie manages the table list (`lifecycle { ignore_changes = [tables] }`)."},
			"auto_replicate_ignore_regex":                          schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}, MarkdownDescription: "An optional regular expression for excluding newly discovered tables from auto-replication."},
			"auto_replicate_include_regex":                         schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}, MarkdownDescription: "An optional regular expression for only auto-replicating newly discovered tables that match it. Cannot be combined with `auto_replicate_ignore_regex`; set either one to `\"\"` to clear it."},
			"auto_enable_history_for_new_tables":                   schema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}, MarkdownDescription: "If set to true, Artie will automatically enable history mode for new tables that are created in the source database."},
			"auto_enable_history_ignore_regex":                     schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}, MarkdownDescription: "An optional regular expression for excluding newly discovered tables from auto-enable history mode."},
			"auto_enable_history_include_regex":                    schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}, MarkdownDescription: "An optional regular expression for only adding newly discovered tables that match it while auto-enable history mode is on. Cannot be combined with `auto_enable_history_ignore_regex`; set either one to `\"\"` to clear it."},
			"append_only":                                          schema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}, MarkdownDescription: "If set to true, data will always be appended instead of merged into the destination table. This should only be used for data that is known to be append-only (e.g. event tracking data). Rows will not be deduplicated."},
			"staging_schema":                                       schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}, MarkdownDescription: "If set, Artie's temporary staging tables will be created in this schema instead of in the same schema as the destination table. This can be used to avoid cluttering the destination schema. Note: this only applies to destinations that support schemas/namespaces."},
			"force_utc_timezone":                                   schema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}, MarkdownDescription: "Treats source timestamps without a time zone as UTC. Artie writes `14:00` as `14:00 UTC` without applying an offset. Set this to `true` only if all such timestamps already represent UTC."},
			"write_raw_binary_values":                              schema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}, MarkdownDescription: "If set to true, binary columns (e.g. BINARY type) are created in the destination table for raw binary data instead of creating string columns that store Base64-encoded values. It only applies when the destination is Databricks."},
			"struct_as_variant":                                    schema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseNonNullStateForUnknown()}, MarkdownDescription: "If set to true, new JSON, nested object, and array columns are created as VARIANT instead of STRING or ARRAY. Primary keys and existing columns keep their type. To turn it off, set it to false (removing it keeps the current value); existing VARIANT columns aren't converted back. Requires Databricks Runtime 15.4 LTS or later. It only applies when the destination is Databricks."},
			"disable_alerts":                                       schema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}, MarkdownDescription: "If set to true, Artie will not send email alerts for this pipeline (connection failures, replication errors, ingestion lag, etc.). Pipeline health is still tracked in the dashboard."},
			"databricks_auto_liquid_clustering":                    schema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}, MarkdownDescription: "If set to true, Artie will create Databricks tables with automatic liquid clustering (`CLUSTER BY AUTO`) and enable it on existing tables after each deploy. Requires Unity Catalog managed tables with predictive optimization enabled. Turning this off does not remove clustering from existing tables. This is only applicable if the destination is Databricks."},
			"databricks_disable_variant_shredding":                 schema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseNonNullStateForUnknown()}, MarkdownDescription: "If set to true, Artie will create Databricks tables with variant shredding turned off (`delta.enableVariantShredding = false`) and turn it off on existing tables after each deploy. This speeds up writes but can slow down reads of `VARIANT` columns. Data that's already shredded stays shredded, and turning this off does not turn shredding back on. This is only applicable if the destination is Databricks."},
			"max_concurrent_snapshots":                             schema.Int64Attribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Int64{int64planmodifier.UseNonNullStateForUnknown()}, Validators: []validator.Int64{int64validator.AtLeast(0)}, MarkdownDescription: "The maximum number of tables Artie should backfill concurrently for this pipeline, at most the company's limit. `0` uses the company limit. Removing it from the config keeps the current value, so set it to `0` to go back to the company limit."},
			"turbo_warehouse":                                      schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}, MarkdownDescription: "The Snowflake warehouse Artie should use for Turbo mode."},
			"turbo_row_threshold":                                  schema.Int64Attribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()}, Validators: []validator.Int64{int64validator.AtLeast(0)}, MarkdownDescription: "The source row threshold for enabling Turbo mode on Snowflake pipelines."},
			"turbo_latency_threshold_minutes":                      schema.Int64Attribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()}, Validators: []validator.Int64{int64validator.AtLeast(0)}, MarkdownDescription: "The replication latency threshold, in minutes, for enabling Turbo mode on Snowflake pipelines."},
			"dynamodb_backfill_config": schema.SingleNestedAttribute{
				Optional:            true,
				Computed:            true,
				PlanModifiers:       []planmodifier.Object{objectplanmodifier.UseStateForUnknown()},
				MarkdownDescription: "DynamoDB sources only: how Artie backfills tables, by reading them from a DynamoDB export to S3. Without an enabled config a DynamoDB pipeline can't backfill, and only streams new changes. If this is left out, Terraform doesn't send it, and the config already on the pipeline (e.g. one set in the dashboard) is kept. Removing it from the config also keeps the current value; to turn backfills off, set `enabled = false`. A pipeline that's replaced (e.g. by changing `data_plane_name`) starts without one. When it's set, Terraform manages every field in it, so a field left out is reset to its default.",
				Attributes: map[string]schema.Attribute{
					"enabled":         schema.BoolAttribute{Required: true, MarkdownDescription: "If set to true, backfills read the table from a DynamoDB export to S3. `export_arn` is required when this is true."},
					"bucket":          schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString(""), MarkdownDescription: "The S3 bucket the dashboard's \"Start an export\" uses. Setting it doesn't start an export: Artie only backfills from `export_arn`, and reads the export's bucket and folder from the export itself."},
					"optional_folder": schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString(""), MarkdownDescription: "The folder in `bucket` that the dashboard's \"Start an export\" writes to."},
					"export_arn":      schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString(""), MarkdownDescription: "The ARN of the DynamoDB export to backfill from. Artie doesn't start exports on its own: start one with AWS (`aws dynamodb export-table-to-point-in-time`), the dashboard's \"Start an export\", or the Artie API, then set its ARN here."},
					"max_parallelism": schema.Int64Attribute{Optional: true, Computed: true, Default: int64default.StaticInt64(0), Validators: []validator.Int64{int64validator.AtLeast(0)}, MarkdownDescription: "How many export files the backfill reads and writes at once. 0 uses Artie's default of 1."},
				},
			},
			"status_override": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Override the pipeline status after update. Must be `paused` or `transfer paused`. If set to `paused`, the pipeline will be paused instead of started after an update. If set to `transfer paused`, delivery to the destination is paused while the source reader keeps reading; changes are kept for the Kafka topic's retention (14 days by default). This cannot be set on creation.",
				Validators:          []validator.String{stringvalidator.OneOf(string(openapi.EnumsPipelineStatusPaused), string(openapi.EnumsPipelineStatusTransferPaused))},
			},
			"static_columns": schema.ListNestedAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Static columns allow you to add hardcoded column/value pairs to all destination rows. This is useful for tagging data with metadata like environment, source identifier, etc.",
				PlanModifiers:       []planmodifier.List{listplanmodifier.UseStateForUnknown()},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"column": schema.StringAttribute{
							Required:            true,
							MarkdownDescription: "The name of the column to add to the destination table.",
						},
						"value": schema.StringAttribute{
							Required:            true,
							MarkdownDescription: "The static value to populate for this column in all rows.",
						},
					},
				},
			},
		},
	}
}

func (r *PipelineResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	// Prevent panic if the provider has not been configured.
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

func (r *PipelineResource) GetUUIDFromState(ctx context.Context, state tfsdk.State, diagnostics *diag.Diagnostics) (string, bool) {
	var stateData tfmodels.Pipeline
	diagnostics.Append(state.Get(ctx, &stateData)...)
	return stateData.UUID.ValueString(), diagnostics.HasError()
}

func (r *PipelineResource) GetPlanData(ctx context.Context, plan tfsdk.Plan, diagnostics *diag.Diagnostics) (tfmodels.Pipeline, bool) {
	var planData tfmodels.Pipeline
	diagnostics.Append(plan.Get(ctx, &planData)...)
	return planData, diagnostics.HasError()
}

func (r *PipelineResource) SetStateData(ctx context.Context, state *tfsdk.State, diagnostics *diag.Diagnostics, apiModel openapi.PayloadsFullPipeline, statusOverride types.String) {
	pipeline, diags := tfmodels.PipelineFromAPIModel(ctx, apiModel)
	diagnostics.Append(diags...)
	if diagnostics.HasError() {
		return
	}

	pipeline.StatusOverride = statusOverride
	diagnostics.Append(state.Set(ctx, pipeline)...)
}

func (r *PipelineResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var configData tfmodels.Pipeline
	resp.Diagnostics.Append(req.Config.Get(ctx, &configData)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if configData.DestinationConfig != nil {
		if err := configData.DestinationConfig.Validate(); err != nil {
			resp.Diagnostics.AddError("Invalid configuration", err.Error())
		}
	}

	if tfmodels.IsKnown(configData.DynamoDBBackfillConfig) {
		var dynamoDBBackfillConfig tfmodels.DynamoDBBackfillConfig
		diags := configData.DynamoDBBackfillConfig.As(ctx, &dynamoDBBackfillConfig, basetypes.ObjectAsOptions{})
		resp.Diagnostics.Append(diags...)
		if err := dynamoDBBackfillConfig.Validate(); !diags.HasError() && err != nil {
			resp.Diagnostics.AddError("Invalid configuration", err.Error())
		}
	}

	// Validate that include_full_source_table_name_column_as_primary_key requires include_full_source_table_name_column
	// Only validate when both values are explicitly set (not null/unknown) to avoid false failures
	// when users rely on dashboard/API defaults for include_full_source_table_name_column
	if tfmodels.IsExplicitlyTrue(configData.IncludeFullSourceTableNameColumnAsPrimaryKey) &&
		tfmodels.IsExplicitlyFalse(configData.IncludeFullSourceTableNameColumn) {
		resp.Diagnostics.AddError(
			"Invalid configuration",
			"include_full_source_table_name_column_as_primary_key is true, but include_full_source_table_name_column is false. The full source table name column must be enabled to use it as a primary key.",
		)
	}

	for _, pair := range regexPairs {
		var ignore, include types.String
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(pair[0]), &ignore)...)
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(pair[1]), &include)...)
		if ignore.ValueString() != "" && include.ValueString() != "" {
			resp.Diagnostics.AddError("Invalid configuration", fmt.Sprintf("Only one of `%s` and `%s` can be set.", pair[0], pair[1]))
		}
	}

	if tfmodels.IsKnown(configData.Tables) {
		tables := map[string]tfmodels.Table{}
		resp.Diagnostics.Append(configData.Tables.ElementsAs(ctx, &tables, false)...)

		var hasColumnsToEncrypt bool
		for tableKey, table := range tables {
			expectedKey := table.Name.ValueString()
			if table.Schema.ValueString() != "" {
				expectedKey = fmt.Sprintf("%s.%s", table.Schema.ValueString(), table.Name.ValueString())
			}
			if tableKey != expectedKey {
				resp.Diagnostics.AddError("Table key mismatch", fmt.Sprintf("Table key %q should be %q instead.", tableKey, expectedKey))
			}
			if !table.UUID.IsNull() {
				resp.Diagnostics.AddError("Table.uuid is Read-Only", fmt.Sprintf("%q table should not have `uuid` specified. Please remove this attribute from your config.", tableKey))
			}
			if tfmodels.IsKnown(table.CTIDBackfill) && table.CTIDBackfill.ValueBool() {
				if table.CTIDChunkSize.IsNull() || table.CTIDChunkSize.IsUnknown() {
					resp.Diagnostics.AddError("CTID chunk size is required", "ctid_chunk_size is required when CTID backfill is enabled.")
				}
				if table.CTIDMaxParallelism.IsNull() || table.CTIDMaxParallelism.IsUnknown() {
					resp.Diagnostics.AddError("CTID max parallelism is required", "ctid_max_parallelism is required when CTID backfill is enabled.")
				}
			}
			if tfmodels.IsKnown(table.RangeBackfill) && table.RangeBackfill.ValueBool() {
				if table.RangeChunkSize.IsNull() || table.RangeChunkSize.IsUnknown() {
					resp.Diagnostics.AddError("Range chunk size is required", "range_chunk_size is required when range_backfill is enabled.")
				}
				if table.RangeMaxParallelism.IsNull() || table.RangeMaxParallelism.IsUnknown() {
					resp.Diagnostics.AddError("Range max parallelism is required", "range_max_parallelism is required when range_backfill is enabled.")
				}
				if table.RangeBatchSize.IsNull() || table.RangeBatchSize.IsUnknown() {
					resp.Diagnostics.AddError("Range batch size is required", "range_batch_size is required when range_backfill is enabled.")
				}
			}
			if tfmodels.IsKnown(table.MergePredicates) {
				var preds []tfmodels.MergePredicate
				resp.Diagnostics.Append(table.MergePredicates.ElementsAs(ctx, &preds, false)...)
				for _, pred := range preds {
					if err := pred.Validate(); err != nil {
						resp.Diagnostics.AddError("Invalid merge predicate", fmt.Sprintf("%q table: %s", tableKey, err))
					}
				}
			}
			if tfmodels.IsKnown(table.ColumnsToEncrypt) && len(table.ColumnsToEncrypt.Elements()) > 0 {
				hasColumnsToEncrypt = true
			}
			if tfmodels.IsExplicitlyTrue(table.EncryptJSONBColumns) {
				hasColumnsToEncrypt = true
			}
		}

		// encryption_key_uuid is absent when null/empty; skip validation if still unknown (e.g. unresolved reference during plan)
		if hasColumnsToEncrypt && !configData.EncryptionKeyUUID.IsUnknown() && configData.EncryptionKeyUUID.ValueString() == "" {
			resp.Diagnostics.AddError(
				"Missing encryption key",
				"One or more tables have `columns_to_encrypt` or `encrypt_jsonb_columns` set, but the pipeline does not have `encryption_key_uuid` configured. An encryption key is required when encrypting columns.",
			)
		}
	}
}

// ModifyPlan clears a regex left out of the config while the other of its pair is set, so switching from an ignore
// regex to an include regex (or back) doesn't send the old one from state alongside the new one.
func (r *PipelineResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return // destroying
	}
	for _, pair := range regexPairs {
		for _, attrs := range [][2]string{pair, {pair[1], pair[0]}} {
			var value, other types.String
			resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(attrs[0]), &value)...)
			resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(attrs[1]), &other)...)
			if planned, ok := clearedRegexPlan(value, other); ok {
				resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root(attrs[0]), planned)...)
			}
		}
	}
}

// partitionByPlanModifier keeps a merge predicate's `partition_by` from state when it's left out of the config, so a
// granularity set in the dashboard isn't reset to daily, except on an integer predicate, which can't have one.
type partitionByPlanModifier struct{}

func (partitionByPlanModifier) Description(context.Context) string {
	return "Keeps the prior partition_by unless the predicate is an integer predicate."
}

func (m partitionByPlanModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (partitionByPlanModifier) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.PlanValue.IsUnknown() {
		return
	}
	var partitionType types.String
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, req.Path.ParentPath().AtName("partition_type"), &partitionType)...)
	resp.PlanValue = plannedPartitionBy(partitionType, req.StateValue)
}

// plannedPartitionBy returns the plan for a `partition_by` left out of the config: null on an integer predicate,
// otherwise the prior state, or unknown (the API's default) when there is none.
func plannedPartitionBy(partitionType, state types.String) types.String {
	switch {
	case partitionType.ValueString() == "integer":
		return types.StringNull()
	case state.IsNull():
		return types.StringUnknown()
	default:
		return state
	}
}

// clearedRegexPlan returns the plan for a regex whose config value is `value` while the other of its pair is
// configured as `other`, and whether it overrides the plan: "" when it's left out and the other is set, unknown when
// the other is only known at apply time (so the plan can't change between plan and apply).
func clearedRegexPlan(value, other types.String) (types.String, bool) {
	switch {
	case !value.IsNull():
		return types.String{}, false
	case other.IsUnknown():
		return types.StringUnknown(), true
	case other.ValueString() != "":
		return types.StringValue(""), true
	default:
		return types.String{}, false
	}
}

func (r *PipelineResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	planData, hasError := r.GetPlanData(ctx, req.Plan, &resp.Diagnostics)
	if hasError {
		return
	}

	if planData.StatusOverride.ValueString() != "" {
		resp.Diagnostics.AddError("Invalid configuration", "You cannot create a pipeline in a paused state. Please remove the status_override from your config, you can update the status of a running pipeline.")
		return
	}

	if dynamoDBBackfillConfigToSend(ctx, req.Config, &planData, &resp.Diagnostics) {
		return
	}

	pipeline, diags := planData.ToAPIModel(ctx)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// A new pipeline has no deployed tables, so none of its tables may be missing.
	if err := r.validate(ctx, pipeline, nil); err != nil {
		resp.Diagnostics.AddError("Unable to create Pipeline", err.Error())
		return
	}

	createdPipeline, err := artieclient.JSON200(r.client.PipelineCreateWithResponse(ctx, openapi.RouterPipelineCreateRequest{Pipeline: pipeline}))
	if err != nil {
		resp.Diagnostics.AddError("Unable to create Pipeline", err.Error())
		return
	}

	r.SetStateData(ctx, &resp.State, &resp.Diagnostics, *createdPipeline, planData.StatusOverride)
	if err := r.start(ctx, createdPipeline.Uuid.String()); err != nil {
		resp.Diagnostics.AddError("Unable to start Pipeline", err.Error())
	}
}

func (r *PipelineResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var stateData tfmodels.Pipeline
	resp.Diagnostics.Append(req.State.Get(ctx, &stateData)...)
	if resp.Diagnostics.HasError() {
		return
	}

	pipeline, err := artieclient.JSON200(r.client.PipelineDetailWithResponse(ctx, stateData.UUID.ValueString(), nil))
	if err != nil {
		resp.Diagnostics.AddError("Unable to Read Pipeline", err.Error())
		return
	}

	r.SetStateData(ctx, &resp.State, &resp.Diagnostics, *pipeline, stateData.StatusOverride)
}

func (r *PipelineResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	planData, hasError := r.GetPlanData(ctx, req.Plan, &resp.Diagnostics)
	if hasError {
		return
	}

	if dynamoDBBackfillConfigToSend(ctx, req.Config, &planData, &resp.Diagnostics) {
		return
	}

	pipeline, diags := planData.ToAPIModel(ctx)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	pipelineUUID, err := uuid.Parse(planData.UUID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Unable to update Pipeline", err.Error())
		return
	}

	if err := r.validate(ctx, pipeline, &pipelineUUID); err != nil {
		resp.Diagnostics.AddError("Unable to update Pipeline", err.Error())
		return
	}

	updatedPipeline, err := artieclient.JSON200(r.client.PipelineUpdateWithResponse(ctx, planData.UUID.ValueString(), openapi.RouterPipelineUpdateRequest{Pipeline: pipeline}))
	if err != nil {
		resp.Diagnostics.AddError("Unable to update Pipeline", err.Error())
		return
	}

	r.SetStateData(ctx, &resp.State, &resp.Diagnostics, *updatedPipeline, planData.StatusOverride)

	if status, ok := statusAfterUpdate(planData.StatusOverride); ok {
		if err := artieclient.CheckResponse(r.client.PipelineUpdateStatusWithResponse(ctx, updatedPipeline.Uuid.String(), openapi.RouterPipelineUpdateStatusRequest{
			Status: status,
		})); err != nil {
			resp.Diagnostics.AddError("Unable to set Pipeline status", err.Error())
		}
	} else {
		if err := r.start(ctx, updatedPipeline.Uuid.String()); err != nil {
			resp.Diagnostics.AddError("Unable to start Pipeline", err.Error())
		}
	}
}

// dynamoDBBackfillConfigToSend sets the plan's `dynamodb_backfill_config` to unknown when the config leaves it out, so
// ToAPIModel doesn't send it and the API keeps the config it has. Sending the planned value (the prior state) would
// overwrite a change made in the dashboard after the plan, run the API's source check on a config Terraform doesn't
// manage, and reset any field the provider doesn't model. It also checks a value that was only known at apply time.
// It returns true on an error.
func dynamoDBBackfillConfigToSend(ctx context.Context, config tfsdk.Config, planData *tfmodels.Pipeline, diagnostics *diag.Diagnostics) bool {
	var configured types.Object
	diagnostics.Append(config.GetAttribute(ctx, path.Root("dynamodb_backfill_config"), &configured)...)
	if diagnostics.HasError() {
		return true
	}
	if configured.IsNull() {
		planData.DynamoDBBackfillConfig = types.ObjectUnknown(tfmodels.DynamoDBBackfillConfigAttrTypes)
		return false
	}
	if !tfmodels.IsKnown(planData.DynamoDBBackfillConfig) {
		return false
	}
	var cfg tfmodels.DynamoDBBackfillConfig
	diagnostics.Append(planData.DynamoDBBackfillConfig.As(ctx, &cfg, basetypes.ObjectAsOptions{})...)
	if diagnostics.HasError() {
		return true
	}
	if err := cfg.Validate(); err != nil {
		diagnostics.AddError("Invalid configuration", err.Error())
		return true
	}
	return false
}

func (r *PipelineResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	pipelineUUID, hasError := r.GetUUIDFromState(ctx, req.State, &resp.Diagnostics)
	if hasError {
		return
	}

	if err := artieclient.CheckResponse(r.client.PipelineDeleteWithResponse(ctx, pipelineUUID)); err != nil {
		resp.Diagnostics.AddError("Unable to Delete Pipeline", err.Error())
	}
}

// validate runs the API's source and destination checks against an unsaved pipeline. existingUUID is nil for a new one.
func (r *PipelineResource) validate(ctx context.Context, pipeline openapi.PayloadsPipelinePayload, existingUUID *uuid.UUID) error {
	tables, err := tfmodels.ValidationTables(pipeline.Tables)
	if err != nil {
		return err
	}

	// With auto_stop_dropped_tables on, this pipeline's deployed tables pass if they were dropped from the source, until
	// Artie's next table changes check stops them. The API can't read the setting here because it isn't saved yet.
	var allowDroppedTablesPipelineUUID *uuid.UUID
	if pipeline.AdvancedSettings != nil && lib.RemovePtr(pipeline.AdvancedSettings.AutoStopDroppedTables) {
		allowDroppedTablesPipelineUUID = existingUUID
	}

	var dynamoDBBackfillConfig *openapi.PayloadsDynamoDBSnapshotConfig
	if pipeline.AdvancedSettings != nil {
		dynamoDBBackfillConfig = pipeline.AdvancedSettings.DynamoDBBackfillConfig
	}

	if err := artieclient.ValidationError(r.client.PipelineValidateUnsavedSourceWithResponse(ctx, openapi.RouterPipelineValidateUnsavedSourceRequest{
		SourceReaderUUID:               pipeline.SourceReaderUUID,
		DynamoDBBackfillConfig:         dynamoDBBackfillConfig,
		ValidateTables:                 true,
		Tables:                         tables,
		DataPlaneName:                  pipeline.DataPlaneName,
		AllowDroppedTablesPipelineUUID: allowDroppedTablesPipelineUUID,
	})); err != nil {
		return fmt.Errorf("source validation failed: %w", err)
	}

	if err := artieclient.ValidationError(r.client.PipelineValidateUnsavedDestinationWithResponse(ctx, openapi.RouterPipelineValidateUnsavedDestinationRequest{
		DestinationUUID:  pipeline.DestinationUUID,
		SourceReaderUUID: pipeline.SourceReaderUUID,
		SpecificCfg:      lib.RemovePtr(pipeline.SpecificDestCfg),
		Tables:           &tables,
		AdvancedSettings: pipeline.AdvancedSettings,
	})); err != nil {
		return fmt.Errorf("destination validation failed: %w", err)
	}

	return nil
}

// statusAfterUpdate returns the status to set after an update instead of starting the pipeline, if status_override asks for one.
func statusAfterUpdate(statusOverride types.String) (openapi.EnumsPipelineStatus, bool) {
	switch status := openapi.EnumsPipelineStatus(statusOverride.ValueString()); status {
	case openapi.EnumsPipelineStatusPaused, openapi.EnumsPipelineStatusTransferPaused:
		return status, true
	default:
		return "", false
	}
}

func (r *PipelineResource) start(ctx context.Context, pipelineUUID string) error {
	return artieclient.CheckResponse(r.client.PipelineStartWithResponse(ctx, pipelineUUID, openapi.RouterPipelineStartRequest{}))
}

func (r *PipelineResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("uuid"), req, resp)
}
