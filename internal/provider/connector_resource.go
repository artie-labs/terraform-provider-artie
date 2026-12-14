package provider

import (
	"context"
	"fmt"
	"math"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int32validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int32default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"terraform-provider-artie/internal/maputil"

	"terraform-provider-artie/internal/artieclient"
	"terraform-provider-artie/internal/openapi"
	"terraform-provider-artie/internal/provider/tfmodels"
)

// Ensure provider defined types fully satisfy framework interfaces.
var _ resource.Resource = &ConnectorResource{}
var _ resource.ResourceWithConfigure = &ConnectorResource{}
var _ resource.ResourceWithImportState = &ConnectorResource{}

// supportedConnectorTypes lists the source and destination connector types this resource can configure.
var supportedConnectorTypes = []string{
	string(openapi.EnumsConnectorSlugApi),
	string(openapi.EnumsConnectorSlugBigquery),
	string(openapi.EnumsConnectorSlugClickhouse),
	string(openapi.EnumsConnectorSlugCockroach),
	string(openapi.EnumsConnectorSlugDatabricks),
	string(openapi.EnumsConnectorSlugDelta),
	string(openapi.EnumsConnectorSlugDocumentdb),
	string(openapi.EnumsConnectorSlugDynamodb),
	string(openapi.EnumsConnectorSlugGcs),
	string(openapi.EnumsConnectorSlugIceberg),
	string(openapi.EnumsConnectorSlugKafka),
	string(openapi.EnumsConnectorSlugKeyspaces),
	string(openapi.EnumsConnectorSlugKinesis),
	string(openapi.EnumsConnectorSlugMongodb),
	string(openapi.EnumsConnectorSlugMotherduck),
	string(openapi.EnumsConnectorSlugMssql),
	string(openapi.EnumsConnectorSlugMysql),
	string(openapi.EnumsConnectorSlugOracle),
	string(openapi.EnumsConnectorSlugPlanetscale),
	string(openapi.EnumsConnectorSlugPostgresql),
	string(openapi.EnumsConnectorSlugRedis),
	string(openapi.EnumsConnectorSlugRedshift),
	string(openapi.EnumsConnectorSlugS3),
	string(openapi.EnumsConnectorSlugSmbShare),
	string(openapi.EnumsConnectorSlugSnowflake),
	string(openapi.EnumsConnectorSlugVelodb),
}

func NewConnectorResource() resource.Resource {
	return &ConnectorResource{}
}

type ConnectorResource struct {
	client *openapi.ClientWithResponses
}

func (r *ConnectorResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_connector"
}

func (r *ConnectorResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	connectorTypes := maputil.NewSortedStringsMap[bool]()
	for _, connectorType := range supportedConnectorTypes {
		connectorTypes.Add(fmt.Sprintf("`%s`", connectorType), true)
	}

	resp.Schema = schema.Schema{
		MarkdownDescription: "Artie Connector resource. This represents a database or data warehouse that you want to sync data from or to. Connectors are used by Pipelines and Source Readers.",
		Attributes: map[string]schema.Attribute{
			"uuid":            schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"ssh_tunnel_uuid": schema.StringAttribute{Computed: true, Optional: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown(), privateLinkDetachesSSHTunnelPlanModifier{}}, MarkdownDescription: "This can point to an `artie_ssh_tunnel` resource if you need us to use an SSH tunnel to connect. This can't be combined with a PrivateLink; leaving it out while one is set removes the SSH tunnel."},
			"private_link_uuid": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown(), sshTunnelDetachesPrivateLinkPlanModifier{}, smbSharePrivateLinkPlanModifier{}},
				MarkdownDescription: "This can point to an `artie_private_link` resource if we should reach the connector through AWS PrivateLink. With a link set, we connect through the link's DNS entry and `host` is kept as configured. This can't be combined with `ssh_tunnel_uuid`; leaving it out while `ssh_tunnel_uuid` is set removes the PrivateLink. Supported for `cockroach`, `databricks`, `keyspaces`, `mssql`, `mysql` (not with IAM authentication), `oracle`, `postgresql`, `redshift`, and `smb_share`. `mongodb` is rejected at plan time, and other types fail when applied. For `smb_share`, this and `smb_share_config.private_link_uuid` set the same PrivateLink: set either one, or both to the same value; when only `smb_share_config.private_link_uuid` is set, this follows it, and when neither is set, a PrivateLink set in the Artie UI is removed. For other types, leaving this out keeps the current PrivateLink, whether it was set in the Artie UI or by Terraform, so set it to `\"\"` to detach the connector before destroying its `artie_private_link`.",
			},
			"snapshot_private_link_uuid": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown(), sshTunnelDetachesPrivateLinkPlanModifier{}},
				MarkdownDescription: "This can point to an `artie_private_link` resource if we should reach the read replica used for snapshots through AWS PrivateLink. With a link set, we connect to the replica through the link's DNS entry and `snapshot_host` is kept as configured. This can't be combined with `ssh_tunnel_uuid`; leaving it out while `ssh_tunnel_uuid` is set removes the PrivateLink. Supported for `cockroach`, `mssql`, `mysql` (not with IAM authentication), `oracle`, and `postgresql`. `mongodb` is rejected at plan time, and other types fail when applied. Leaving this out keeps the current PrivateLink, whether it was set in the Artie UI or by Terraform, so set it to `\"\"` to detach the connector before destroying its `artie_private_link`.",
			},
			"default_database": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
				MarkdownDescription: "The database we connect to when testing the connection and listing a source's databases. `postgresql`, `cockroach`, and `oracle` connectors need one to be usable as a source. If this is left out, it keeps the value already saved on the connector; set it to `\"\"` to clear it.",
			},
			"type": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: fmt.Sprintf("The type of connector. This must be one of the following: %s.", strings.Join(connectorTypes.Keys(), ", ")),
				Validators:          []validator.String{stringvalidator.OneOf(supportedConnectorTypes...)},
			},
			"name": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
				MarkdownDescription: "An optional human-readable label for this connector. If left out, it keeps the value already saved on the connector; set it to `\"\"` to clear it.",
			},
			"data_plane_name": schema.StringAttribute{
				MarkdownDescription: "The name of the data plane this connector is in (if applicable; this does not apply to cloud-based connectors like BigQuery and Snowflake). If this is not set, we will use the default data plane for your account. To see the full list of supported data planes on your account, click on 'New pipeline' in our UI. Moving an existing connector to a different data plane destroys and recreates it, so change the data plane of the source readers and pipelines that use it in the same apply. " + dataPlaneReplaceNote,
				Optional:            true,
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown(), dataPlaneRequiresReplace()},
			},
			"bigquery_config": schema.SingleNestedAttribute{
				MarkdownDescription: "This should be filled out if the connector type is `bigquery`.",
				Optional:            true,
				Attributes: withWriteOnlySecrets([]string{"credentials_data"}, map[string]schema.Attribute{
					"project_id":       schema.StringAttribute{Required: true, MarkdownDescription: "The ID of the Google Cloud project."},
					"location":         schema.StringAttribute{Required: true, MarkdownDescription: "The location of the BigQuery dataset. This must be either `US` or `EU`."},
					"credentials_data": schema.StringAttribute{Required: true, Sensitive: true, MarkdownDescription: "The credentials data for the Google Cloud service account that we should use to connect to BigQuery. We recommend storing this in a secret manager and referencing it via a *sensitive* Terraform variable, instead of putting it in plaintext in your Terraform config file."},
				}),
			},
			"cockroach_config": schema.SingleNestedAttribute{
				Optional:            true,
				MarkdownDescription: "This should be filled out if the connector type is `cockroach`.",
				Attributes: withWriteOnlySecrets([]string{"password"}, map[string]schema.Attribute{
					"host":          schema.StringAttribute{Required: true, MarkdownDescription: "The hostname of the CockroachDB database."},
					"snapshot_host": schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}, MarkdownDescription: "The hostname of the CockroachDB database that we should use to snapshot the database. This can be a read replica and will only be used if this connector is being used as a source. If not provided, we will use the `host` value."},
					"snapshot_port": schema.Int32Attribute{Optional: true, Computed: true, MarkdownDescription: "The port of the CockroachDB database that we should use to snapshot the database. If not provided, we will use the `port` value."},
					"port": schema.Int32Attribute{
						Required:            true,
						MarkdownDescription: "The default port for CockroachDB is 26257.",
						Validators: []validator.Int32{
							int32validator.Between(1024, math.MaxUint16),
						},
					},
					"username": schema.StringAttribute{Required: true, MarkdownDescription: "The username of the service account we will use to connect to the CockroachDB database."},
					"password": schema.StringAttribute{Required: true, Sensitive: true, MarkdownDescription: "The password of the service account. We recommend storing this in a secret manager and referencing it via a *sensitive* Terraform variable, instead of putting it in plaintext in your Terraform config file."},
				}),
			},
			"dynamodb_config": schema.SingleNestedAttribute{
				Optional:            true,
				MarkdownDescription: "This should be filled out if the connector type is `dynamodb`. You must provide either `role_arn` (for IAM role assumption) or both `access_key_id` and `secret_access_key` (for static credentials).",
				Attributes: withWriteOnlySecrets([]string{"secret_access_key"}, map[string]schema.Attribute{
					"stream_arn":        schema.StringAttribute{Required: true, MarkdownDescription: "The ARN (Amazon Resource Name) of the DynamoDB Stream."},
					"access_key_id":     schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString(""), MarkdownDescription: "The AWS Access Key ID for the service account we should use to connect to DynamoDB. Required if `role_arn` is not set."},
					"secret_access_key": schema.StringAttribute{Optional: true, Computed: true, Sensitive: true, Default: stringdefault.StaticString(""), MarkdownDescription: "The AWS Secret Access Key for the service account we should use to connect to DynamoDB. Required if `role_arn` is not set. We recommend storing this in a secret manager and referencing it via a *sensitive* Terraform variable, instead of putting it in plaintext in your Terraform config file."},
					"role_arn":          schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString(""), MarkdownDescription: "The ARN of the IAM role to assume for connecting to DynamoDB. If set, `access_key_id` and `secret_access_key` are not required."},
					"external_id":       schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString(""), MarkdownDescription: "The external ID to use when assuming the IAM role. Only applicable when `role_arn` is set."},
				}),
			},
			"gcs_config": schema.SingleNestedAttribute{
				MarkdownDescription: "This should be filled out if the connector type is `gcs`.",
				Optional:            true,
				Attributes: withWriteOnlySecrets([]string{"credentials_data"}, map[string]schema.Attribute{
					"project_id":       schema.StringAttribute{Required: true, MarkdownDescription: "The ID of the Google Cloud project."},
					"credentials_data": schema.StringAttribute{Required: true, Sensitive: true, MarkdownDescription: "The credentials data for the Google Cloud service account that we should use to connect to GCS. We recommend storing this in a secret manager and referencing it via a *sensitive* Terraform variable, instead of putting it in plaintext in your Terraform config file."},
				}),
			},
			"keyspaces_config": schema.SingleNestedAttribute{
				Optional:            true,
				MarkdownDescription: "This should be filled out if the connector type is `keyspaces`. You must provide either `role_arn` (for IAM role assumption) or both `access_key_id` and `secret_access_key` (for static credentials).",
				Attributes: withWriteOnlySecrets([]string{"secret_access_key"}, map[string]schema.Attribute{
					"host": schema.StringAttribute{Required: true, MarkdownDescription: "The hostname of the Amazon Keyspaces endpoint."},
					"port": schema.Int32Attribute{
						Required:            true,
						MarkdownDescription: "The default port for Amazon Keyspaces is 9142.",
						Validators: []validator.Int32{
							int32validator.Between(1024, math.MaxUint16),
						},
					},
					"region":            schema.StringAttribute{Required: true, MarkdownDescription: "The AWS region of the Amazon Keyspaces instance."},
					"access_key_id":     schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString(""), MarkdownDescription: "The AWS Access Key ID for connecting to Amazon Keyspaces. Required if `role_arn` is not set."},
					"secret_access_key": schema.StringAttribute{Optional: true, Computed: true, Sensitive: true, Default: stringdefault.StaticString(""), MarkdownDescription: "The AWS Secret Access Key for connecting to Amazon Keyspaces. Required if `role_arn` is not set. We recommend storing this in a secret manager and referencing it via a *sensitive* Terraform variable, instead of putting it in plaintext in your Terraform config file."},
					"role_arn":          schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString(""), MarkdownDescription: "The ARN of the IAM role to assume for connecting to Amazon Keyspaces. If set, `access_key_id` and `secret_access_key` are not required."},
					"external_id":       schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString(""), MarkdownDescription: "The external ID to use when assuming the IAM role. Only applicable when `role_arn` is set."},
				}),
			},
			"iceberg_config": schema.SingleNestedAttribute{
				MarkdownDescription: "This should be filled out if the connector type is `iceberg`. The `provider` field determines which additional fields are required: for `s3tables`, provide AWS credentials and bucket ARN; for `rest`, provide the catalog URI, warehouse, and authentication credentials.",
				Optional:            true,
				Attributes: withWriteOnlySecrets([]string{"secret_access_key", "token", "credential"}, map[string]schema.Attribute{
					"provider": schema.StringAttribute{Required: true, MarkdownDescription: "The Iceberg provider type. Must be `s3tables` or `rest`.", Validators: []validator.String{stringvalidator.OneOf("s3tables", "rest")}},

					// S3 Tables fields:
					"access_key_id":     schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString(""), MarkdownDescription: "The AWS Access Key ID for connecting to S3 Tables. Required if `provider` is `s3tables`."},
					"secret_access_key": schema.StringAttribute{Optional: true, Computed: true, Sensitive: true, Default: stringdefault.StaticString(""), MarkdownDescription: "The AWS Secret Access Key for connecting to S3 Tables. Required if `provider` is `s3tables`. We recommend storing this in a secret manager and referencing it via a *sensitive* Terraform variable."},
					"bucket_arn":        schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString(""), MarkdownDescription: "The ARN of the S3 Tables table bucket (e.g. `arn:aws:s3tables:us-east-1:123456789012:bucket/my-bucket`). Required if `provider` is `s3tables`."},
					"region":            schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString(""), MarkdownDescription: "The AWS region for S3 Tables. Optional; can be parsed from the `bucket_arn`."},

					// REST Catalog fields:
					"uri":        schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString(""), MarkdownDescription: "The REST catalog endpoint URL. Required if `provider` is `rest`."},
					"token":      schema.StringAttribute{Optional: true, Computed: true, Sensitive: true, Default: stringdefault.StaticString(""), MarkdownDescription: "A bearer token for authenticating with the REST catalog. Either `token` or `credential` must be provided if `provider` is `rest`."},
					"credential": schema.StringAttribute{Optional: true, Computed: true, Sensitive: true, Default: stringdefault.StaticString(""), MarkdownDescription: "OAuth2 client credentials in the format `client_id:client_secret` for authenticating with the REST catalog. Either `token` or `credential` must be provided if `provider` is `rest`."},
					"auth_uri":   schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString(""), MarkdownDescription: "The OAuth2 token endpoint URL. Required when using `credential` authentication (without `token`)."},
					"scope":      schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString(""), MarkdownDescription: "The OAuth2 scope. Optional; defaults to `catalog` on the server side."},
					"warehouse":  schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString(""), MarkdownDescription: "The warehouse identifier for the REST catalog. Required if `provider` is `rest`."},
					"prefix":     schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString(""), MarkdownDescription: "An optional catalog prefix for namespacing in the REST catalog."},
				}),
			},
			"mongodb_config": schema.SingleNestedAttribute{
				Optional:            true,
				MarkdownDescription: "This should be filled out if the connector type is `mongodb`.",
				Attributes: withWriteOnlySecrets([]string{"password"}, map[string]schema.Attribute{
					"host":     schema.StringAttribute{Required: true, MarkdownDescription: "The connection string for the MongoDB server. This can be either SRV or standard format."},
					"username": schema.StringAttribute{Required: true, MarkdownDescription: "The username of the service account we will use to connect to the MongoDB database."},
					"password": schema.StringAttribute{Required: true, Sensitive: true, MarkdownDescription: "The password of the service account we will use to connect to the MongoDB database. We recommend storing this in a secret manager and referencing it via a *sensitive* Terraform variable, instead of putting it in plaintext in your Terraform config file."},
				}),
			},
			"mysql_config": schema.SingleNestedAttribute{
				Optional:            true,
				MarkdownDescription: "This should be filled out if the connector type is `mysql`.",
				Attributes: withWriteOnlySecrets([]string{"password"}, map[string]schema.Attribute{
					"host":          schema.StringAttribute{Required: true, MarkdownDescription: "The hostname of the MySQL database. This must point to the primary host, not a read replica."},
					"snapshot_host": schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}, MarkdownDescription: "The hostname of the MySQL database that we should use to snapshot the database. This can be a read replica and will only be used if this connector is being used as a source. If not provided, we will use the `host` value."},
					"snapshot_port": schema.Int32Attribute{Optional: true, Computed: true, MarkdownDescription: "The port of the MySQL database that we should use to snapshot the database. If not provided, we will use the `port` value."},
					"port": schema.Int32Attribute{
						Required:            true,
						MarkdownDescription: "The default port for MySQL is 3306.",
						Validators: []validator.Int32{
							int32validator.Between(1024, math.MaxUint16),
						},
					},
					"username": schema.StringAttribute{Required: true, MarkdownDescription: "The username of the service account we will use to connect to the MySQL database. This service account needs enough permissions to read from the server binlogs."},
					"password": schema.StringAttribute{Required: true, Sensitive: true, MarkdownDescription: "The password of the service account. We recommend storing this in a secret manager and referencing it via a *sensitive* Terraform variable, instead of putting it in plaintext in your Terraform config file."},
					"tls_mode": schema.StringAttribute{
						Optional:            true,
						Computed:            true,
						Default:             stringdefault.StaticString(""),
						MarkdownDescription: "The TLS mode for the MySQL connection. Use `\"\"` (empty string) to disable TLS, or `\"preferred\"` to enable TLS preferred mode.",
						Validators: []validator.String{
							stringvalidator.OneOf("", "preferred"),
						},
					},
				}),
			},
			"mssql_config": schema.SingleNestedAttribute{
				Optional:            true,
				MarkdownDescription: "This should be filled out if the connector type is `mssql`.",
				Attributes: withWriteOnlySecrets([]string{"password"}, map[string]schema.Attribute{
					"host":          schema.StringAttribute{Required: true, MarkdownDescription: "The hostname of the Microsoft SQL Server. This must point to the primary host, not a read replica."},
					"snapshot_host": schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}, MarkdownDescription: "The hostname of the Microsoft SQL Server that we should use to snapshot the database. This can be a read replica and will only be used if this connector is being used as a source. If not provided, we will use the `host` value."},
					"port": schema.Int32Attribute{
						Required:            true,
						MarkdownDescription: "The default port for Microsoft SQL Server is 1433.",
						Validators: []validator.Int32{
							int32validator.Between(1024, math.MaxUint16),
						},
					},
					"username": schema.StringAttribute{Required: true, MarkdownDescription: "The username of the service account we will use to connect to the database."},
					"password": schema.StringAttribute{Required: true, Sensitive: true, MarkdownDescription: "The password of the service account. We recommend storing this in a secret manager and referencing it via a *sensitive* Terraform variable, instead of putting it in plaintext in your Terraform config file."},
				}),
			},
			"oracle_config": schema.SingleNestedAttribute{
				Optional:            true,
				MarkdownDescription: "This should be filled out if the connector type is `oracle`.",
				Attributes: withWriteOnlySecrets([]string{"password"}, map[string]schema.Attribute{
					"host":          schema.StringAttribute{Required: true, MarkdownDescription: "The hostname of the Oracle database. This can point to an Active Data Guard physical standby that is open read-only (contact Artie to enable streaming from a standby); otherwise it must point to the primary host, not a read replica. This database must also have `ARCHIVELOG` mode and supplemental logging enabled."},
					"snapshot_host": schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}, MarkdownDescription: "The hostname of the Oracle database that we should use to snapshot the database. This can be a read replica and will only be used if this connector is being used as a source. If not provided, we will use the `host` value."},
					"port": schema.Int32Attribute{
						Required:            true,
						MarkdownDescription: "The default port for Oracle is 1521.",
						Validators: []validator.Int32{
							int32validator.Between(1024, math.MaxUint16),
						},
					},
					"username": schema.StringAttribute{Required: true, MarkdownDescription: "The username of the service account we will use to connect to the Oracle database."},
					"password": schema.StringAttribute{Required: true, Sensitive: true, MarkdownDescription: "The password of the service account. We recommend storing this in a secret manager and referencing it via a *sensitive* Terraform variable, instead of putting it in plaintext in your Terraform config file."},
				}),
			},
			"postgresql_config": schema.SingleNestedAttribute{
				Optional:            true,
				MarkdownDescription: "This should be filled out if the connector type is `postgresql`.",
				Attributes: withWriteOnlySecrets([]string{"password"}, map[string]schema.Attribute{
					"host":          schema.StringAttribute{Required: true, MarkdownDescription: "The hostname of the PostgreSQL database. This can point to a read replica if you are using PostgreSQL 16 or higher, not on Amazon Aurora, and `hot_standby_feedback` is enabled; otherwise it must point to the primary host. This database must also have its `WAL_LEVEL` set to `logical`."},
					"snapshot_host": schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}, MarkdownDescription: "The hostname of the PostgreSQL database that we should use to snapshot the database. This can be a read replica and will only be used if this connector is being used as a source. If not provided, we will use the `host` value."},
					"port": schema.Int32Attribute{
						Required:            true,
						MarkdownDescription: "The default port for PostgreSQL is 5432.",
						Validators: []validator.Int32{
							int32validator.Between(1024, math.MaxUint16),
						},
					},
					"username": schema.StringAttribute{Required: true, MarkdownDescription: "The username of the service account we will use to connect to the PostgreSQL database. This service account needs enough permissions to create and read from the replication slot."},
					"password": schema.StringAttribute{Required: true, Sensitive: true, MarkdownDescription: "The password of the service account. We recommend storing this in a secret manager and referencing it via a *sensitive* Terraform variable, instead of putting it in plaintext in your Terraform config file."},
				}),
			},
			"redshift_config": schema.SingleNestedAttribute{
				MarkdownDescription: "This should be filled out if the connector type is `redshift`.",
				Optional:            true,
				Attributes: withWriteOnlySecrets([]string{"password"}, map[string]schema.Attribute{
					"endpoint": schema.StringAttribute{Required: true, MarkdownDescription: "The endpoint URL of your Redshift cluster. This should include both the host and port."},
					"username": schema.StringAttribute{Required: true, MarkdownDescription: "The username of the service account we should use to connect to Redshift."},
					"password": schema.StringAttribute{Required: true, Sensitive: true, MarkdownDescription: "The password for the service account we should use to connect to Redshift. We recommend storing this in a secret manager and referencing it via a *sensitive* Terraform variable, instead of putting it in plaintext in your Terraform config file."},
				}),
			},
			"s3_config": schema.SingleNestedAttribute{
				MarkdownDescription: "This should be filled out if the connector type is `s3`. You must provide either `role_arn` (for IAM role assumption) or both `access_key_id` and `secret_access_key` (for static credentials).",
				Optional:            true,
				Attributes: withWriteOnlySecrets([]string{"secret_access_key"}, map[string]schema.Attribute{
					"access_key_id":     schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString(""), MarkdownDescription: "The AWS Access Key ID for the service account we should use to connect to S3. Required if `role_arn` is not set."},
					"secret_access_key": schema.StringAttribute{Optional: true, Computed: true, Sensitive: true, Default: stringdefault.StaticString(""), MarkdownDescription: "The AWS Secret Access Key for the service account we should use to connect to S3. Required if `role_arn` is not set. We recommend storing this in a secret manager and referencing it via a *sensitive* Terraform variable, instead of putting it in plaintext in your Terraform config file."},
					"region":            schema.StringAttribute{Required: true, MarkdownDescription: "The AWS region where we should store your data in S3."},
					"role_arn":          schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString(""), MarkdownDescription: "The ARN of the IAM role to assume for connecting to S3. If set, `access_key_id` and `secret_access_key` are not required."},
					"external_id":       schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString(""), MarkdownDescription: "The external ID to use when assuming the IAM role. Only applicable when `role_arn` is set."},
				}),
			},
			"smb_share_config": schema.SingleNestedAttribute{
				MarkdownDescription: "This should be filled out if the connector type is `smb_share`. An SMB share connector is a folder of an SMB share (such as one on Amazon FSx for Windows File Server) that a Microsoft SQL Server source reader using `trn_log_backup` reads its transaction log backup files from. Link it to the source reader with `archive_connector_uuid`.",
				Optional:            true,
				Attributes: withWriteOnlySecrets([]string{"password"}, map[string]schema.Attribute{
					"path":              schema.StringAttribute{Required: true, MarkdownDescription: "The UNC path of the folder that holds the log backup files, for example `\\\\fs-0123.corp.example.com\\share\\backups`."},
					"username":          schema.StringAttribute{Required: true, MarkdownDescription: "The login for the share, as `DOMAIN\\user` or `user@domain`."},
					"password":          schema.StringAttribute{Required: true, Sensitive: true, MarkdownDescription: "The password for the share login. We recommend storing this in a secret manager and referencing it via a *sensitive* Terraform variable, instead of putting it in plaintext in your Terraform config file."},
					"private_link_uuid": schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString(""), MarkdownDescription: "This can point to an `artie_private_link` resource if we should reach the share through AWS PrivateLink. Its DNS entry is dialed in place of the path's host."},
				}),
			},
			"snowflake_config": schema.SingleNestedAttribute{
				MarkdownDescription: "This should be filled out if the connector type is `snowflake`.",
				Optional:            true,
				Attributes: withWriteOnlySecrets([]string{"password", "private_key"}, map[string]schema.Attribute{
					"account_identifier": schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}, MarkdownDescription: "The [account identifier](https://docs.snowflake.com/user-guide/admin-account-identifier) of your Snowflake account. We recommend using this instead of `account_url`."},
					"account_url":        schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}, MarkdownDescription: "(Legacy) The [URL](https://docs.snowflake.com/user-guide/admin-account-identifier) of your Snowflake account. We recommend using `account_identifier` instead."},
					"virtual_dwh":        schema.StringAttribute{Required: true, MarkdownDescription: "The name of your Snowflake virtual data warehouse."},
					"username":           schema.StringAttribute{Required: true, MarkdownDescription: "The username of the service account we should use to connect to Snowflake."},
					"password":           schema.StringAttribute{Optional: true, Computed: true, Sensitive: true, Default: stringdefault.StaticString(""), MarkdownDescription: "(Legacy) The password for the service account we should use to connect to Snowflake. We recommend using `private_key` instead."},
					"private_key":        schema.StringAttribute{Optional: true, Computed: true, Sensitive: true, Default: stringdefault.StaticString(""), MarkdownDescription: "The private key for the service account we should use to connect to Snowflake. We recommend using this instead of `password`."},
				}),
			},
			"databricks_config": schema.SingleNestedAttribute{
				MarkdownDescription: "This should be filled out if the connector type is `databricks`. Exactly one authentication method must be configured: either `personal_access_token` alone, or both `client_id` and `client_secret` together (OAuth M2M).",
				Optional:            true,
				Attributes: withWriteOnlySecrets([]string{"personal_access_token", "client_secret"}, map[string]schema.Attribute{
					"host":                  schema.StringAttribute{Required: true, MarkdownDescription: "The hostname of the Databricks cluster."},
					"http_path":             schema.StringAttribute{Required: true, MarkdownDescription: "The HTTP path of the Databricks cluster."},
					"personal_access_token": schema.StringAttribute{Optional: true, Computed: true, Sensitive: true, Default: stringdefault.StaticString(""), MarkdownDescription: "The personal access token for the service account we should use to connect to Databricks. Conflicts with `client_id` and `client_secret`."},
					"client_id":             schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString(""), MarkdownDescription: "The OAuth M2M client ID for authenticating with Databricks. Must be provided together with `client_secret`. Conflicts with `personal_access_token`."},
					"client_secret":         schema.StringAttribute{Optional: true, Computed: true, Sensitive: true, Default: stringdefault.StaticString(""), MarkdownDescription: "The OAuth M2M client secret for authenticating with Databricks. Must be provided together with `client_id`. Conflicts with `personal_access_token`."},
					"volume":                schema.StringAttribute{Required: true, MarkdownDescription: "The volume of the Databricks cluster."},
				}),
			},
			"delta_config": schema.SingleNestedAttribute{
				MarkdownDescription: "This should be filled out if the connector type is `delta` (Delta Lake on S3). You must provide either `role_arn` (for IAM role assumption) or both `access_key_id` and `secret_access_key` (for static credentials).",
				Optional:            true,
				Attributes: withWriteOnlySecrets([]string{"secret_access_key"}, map[string]schema.Attribute{
					"access_key_id":     schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString(""), MarkdownDescription: "The AWS Access Key ID for the service account we should use to connect to S3. Required if `role_arn` is not set."},
					"secret_access_key": schema.StringAttribute{Optional: true, Computed: true, Sensitive: true, Default: stringdefault.StaticString(""), MarkdownDescription: "The AWS Secret Access Key for the service account we should use to connect to S3. Required if `role_arn` is not set. We recommend storing this in a secret manager and referencing it via a *sensitive* Terraform variable, instead of putting it in plaintext in your Terraform config file."},
					"region":            schema.StringAttribute{Required: true, MarkdownDescription: "The AWS region where we should store your Delta tables in S3."},
					"role_arn":          schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString(""), MarkdownDescription: "The ARN of the IAM role to assume for connecting to S3. If set, `access_key_id` and `secret_access_key` are not required."},
					"external_id":       schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString(""), MarkdownDescription: "The external ID to use when assuming the IAM role. Only applicable when `role_arn` is set."},
				}),
			},
			"motherduck_config": schema.SingleNestedAttribute{
				MarkdownDescription: "This should be filled out if the connector type is `motherduck`.",
				Optional:            true,
				Attributes: withWriteOnlySecrets([]string{"token"}, map[string]schema.Attribute{
					"token": schema.StringAttribute{Required: true, Sensitive: true, MarkdownDescription: "The MotherDuck access token. We recommend storing this in a secret manager and referencing it via a *sensitive* Terraform variable, instead of putting it in plaintext in your Terraform config file."},
				}),
			},
			"planetscale_config": schema.SingleNestedAttribute{
				MarkdownDescription: "This should be filled out if the connector type is `planetscale`. We always connect to PlanetScale over TLS.",
				Optional:            true,
				Attributes: withWriteOnlySecrets([]string{"password"}, map[string]schema.Attribute{
					"host":     schema.StringAttribute{Required: true, MarkdownDescription: "The hostname of the PlanetScale database."},
					"port":     schema.Int32Attribute{Required: true, Validators: []validator.Int32{int32validator.Between(1, math.MaxUint16)}, MarkdownDescription: "The default port for PlanetScale is 3306."},
					"username": schema.StringAttribute{Required: true, MarkdownDescription: "The username of the service account we will use to connect to PlanetScale."},
					"password": schema.StringAttribute{Required: true, Sensitive: true, MarkdownDescription: "The password of the service account. We recommend storing this in a secret manager and referencing it via a *sensitive* Terraform variable, instead of putting it in plaintext in your Terraform config file."},
				}),
			},
			"kafka_config": schema.SingleNestedAttribute{
				MarkdownDescription: "This should be filled out if the connector type is `kafka` (your own Kafka cluster, which we publish change events to). Kafka destinations must be enabled for your account.",
				Optional:            true,
				Attributes: withWriteOnlySecrets([]string{"password", "client_key"}, map[string]schema.Attribute{
					"bootstrap_servers": schema.StringAttribute{Required: true, MarkdownDescription: "A comma-separated list of `host:port` brokers."},
					"topic_prefix":      schema.StringAttribute{Required: true, MarkdownDescription: "The prefix of every topic name, which is `<prefix>.<schema>.<table>`. This can only contain letters, digits, `.`, `_` and `-`."},
					"sasl_mechanism": schema.StringAttribute{
						Optional:            true,
						Computed:            true,
						Default:             stringdefault.StaticString(""),
						MarkdownDescription: "The SASL mechanism: `PLAIN`, `SCRAM-SHA-256`, `SCRAM-SHA-512`, `AWS-MSK-IAM`, or `\"\"` (empty string) for no SASL.",
						Validators:          []validator.String{stringvalidator.OneOf("", "PLAIN", "SCRAM-SHA-256", "SCRAM-SHA-512", "AWS-MSK-IAM")},
					},
					"username":      schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString(""), MarkdownDescription: "The SASL username. Required for `PLAIN` and `SCRAM-*` mechanisms, and not used otherwise."},
					"password":      schema.StringAttribute{Optional: true, Computed: true, Sensitive: true, Default: stringdefault.StaticString(""), MarkdownDescription: "The SASL password. Required for `PLAIN` and `SCRAM-*` mechanisms, and not used otherwise. We recommend storing this in a secret manager and referencing it via a *sensitive* Terraform variable, instead of putting it in plaintext in your Terraform config file."},
					"role_arn":      schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString(""), MarkdownDescription: "The ARN of the IAM role to assume for `AWS-MSK-IAM`, which requires it."},
					"external_id":   schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString(""), MarkdownDescription: "The external ID to use when assuming `role_arn`."},
					"disable_tls":   schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(false), MarkdownDescription: "Set to `true` to connect without TLS. `AWS-MSK-IAM` requires TLS."},
					"ca_cert":       schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString(""), MarkdownDescription: "A PEM bundle used instead of the system roots to verify the brokers."},
					"client_cert":   schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString(""), MarkdownDescription: "A PEM client certificate presented to the brokers for mutual TLS. Requires `client_key`."},
					"client_key":    schema.StringAttribute{Optional: true, Computed: true, Sensitive: true, Default: stringdefault.StaticString(""), MarkdownDescription: "The PEM private key for `client_cert`. We recommend storing this in a secret manager and referencing it via a *sensitive* Terraform variable, instead of putting it in plaintext in your Terraform config file."},
					"create_topics": schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(false), MarkdownDescription: "Set to `true` to have us create a missing topic, with the cluster's default settings, for clusters that don't create topics automatically. This needs the CREATE permission."},
				}),
			},
			"redis_config": schema.SingleNestedAttribute{
				MarkdownDescription: "This should be filled out if the connector type is `redis`.",
				Optional:            true,
				Attributes: withWriteOnlySecrets([]string{"password"}, map[string]schema.Attribute{
					"host":              schema.StringAttribute{Required: true, MarkdownDescription: "The hostname of the Redis server. With `cluster_mode`, any node of the cluster."},
					"port":              schema.Int32Attribute{Required: true, Validators: []validator.Int32{int32validator.Between(1, math.MaxUint16)}, MarkdownDescription: "The default port for Redis is 6379."},
					"username":          schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString(""), MarkdownDescription: "The username to connect with, if your server uses ACL users."},
					"password":          schema.StringAttribute{Optional: true, Computed: true, Sensitive: true, Default: stringdefault.StaticString(""), MarkdownDescription: "The password to connect with. We recommend storing this in a secret manager and referencing it via a *sensitive* Terraform variable, instead of putting it in plaintext in your Terraform config file."},
					"database":          schema.Int32Attribute{Optional: true, Computed: true, Default: int32default.StaticInt32(0), Validators: []validator.Int32{int32validator.AtLeast(0)}, MarkdownDescription: "The database index. Redis Cluster only supports `0`."},
					"tls":               schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(false), MarkdownDescription: "Set to `true` to connect over TLS."},
					"cluster_mode":      schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(false), MarkdownDescription: "Set to `true` to connect to a Redis Cluster."},
					"max_stream_length": schema.Int64Attribute{Optional: true, Computed: true, Default: int64default.StaticInt64(0), Validators: []validator.Int64{int64validator.AtLeast(0)}, MarkdownDescription: "Trims each stream to approximately this many entries. `0` never trims."},
				}),
			},
			"kinesis_config": schema.SingleNestedAttribute{
				MarkdownDescription: "This should be filled out if the connector type is `kinesis` (your own Kinesis streams, which we publish change events to). Kinesis destinations must be enabled for your account. Set exactly one of `stream_name` or `stream_prefix`.",
				Optional:            true,
				Attributes: map[string]schema.Attribute{
					"region":        schema.StringAttribute{Required: true, MarkdownDescription: "The AWS region of the streams, such as `us-east-1`."},
					"role_arn":      schema.StringAttribute{Required: true, MarkdownDescription: "The ARN of the IAM role we assume to write to the streams."},
					"external_id":   schema.StringAttribute{Required: true, MarkdownDescription: "The external ID in the role's trust policy."},
					"stream_name":   schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString(""), Validators: []validator.String{stringvalidator.LengthAtLeast(1), stringvalidator.ExactlyOneOf(path.MatchRelative().AtParent().AtName("stream_prefix"))}, MarkdownDescription: "The stream we publish every table to. You create it."},
					"stream_prefix": schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString(""), Validators: []validator.String{stringvalidator.LengthAtLeast(1)}, MarkdownDescription: "Gives each table a stream of its own, named like a Kafka topic with this as the prefix, such as `<prefix>.<schema>.<table>` for a PostgreSQL source. You create each stream."},
				},
			},
			"velodb_config": schema.SingleNestedAttribute{
				MarkdownDescription: "This should be filled out if the connector type is `velodb` (VeloDB or Apache Doris). VeloDB destinations must be enabled for your account.",
				Optional:            true,
				Attributes: withWriteOnlySecrets([]string{"password"}, map[string]schema.Attribute{
					"host":             schema.StringAttribute{Required: true, MarkdownDescription: "The hostname of the frontend."},
					"query_port":       schema.Int32Attribute{Required: true, Validators: []validator.Int32{int32validator.Between(1, math.MaxUint16)}, MarkdownDescription: "The frontend's MySQL protocol port. The default for Apache Doris is 9030."},
					"stream_load_port": schema.Int32Attribute{Required: true, Validators: []validator.Int32{int32validator.Between(1, math.MaxUint16)}, MarkdownDescription: "The frontend's HTTP port, which we load data through with Stream Load. The default for Apache Doris is 8030."},
					"username":         schema.StringAttribute{Required: true, MarkdownDescription: "The username of the service account we should use to connect."},
					"password":         schema.StringAttribute{Optional: true, Computed: true, Sensitive: true, Default: stringdefault.StaticString(""), MarkdownDescription: "The password of the service account. We recommend storing this in a secret manager and referencing it via a *sensitive* Terraform variable, instead of putting it in plaintext in your Terraform config file."},
					"disable_tls":      schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(false), MarkdownDescription: "Set to `true` to connect without TLS."},
				}),
			},
			"documentdb_config": schema.SingleNestedAttribute{
				MarkdownDescription: "This should be filled out if the connector type is `documentdb`.",
				Optional:            true,
				Attributes: withWriteOnlySecrets([]string{"password"}, map[string]schema.Attribute{
					"host":        schema.StringAttribute{Required: true, MarkdownDescription: "The hostname of the Amazon DocumentDB cluster."},
					"port":        schema.Int32Attribute{Required: true, Validators: []validator.Int32{int32validator.Between(1, math.MaxUint16)}, MarkdownDescription: "The default port for DocumentDB is 27017."},
					"username":    schema.StringAttribute{Required: true, MarkdownDescription: "The username of the service account we will use to connect to DocumentDB."},
					"password":    schema.StringAttribute{Required: true, Sensitive: true, MarkdownDescription: "The password of the service account. We recommend storing this in a secret manager and referencing it via a *sensitive* Terraform variable, instead of putting it in plaintext in your Terraform config file."},
					"disable_ssl": schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(false), MarkdownDescription: "Set to `true` to connect without SSL. Leave it `false` (the default) to require SSL."},
				}),
			},
			"clickhouse_config": schema.SingleNestedAttribute{
				MarkdownDescription: "This should be filled out if the connector type is `clickhouse`.",
				Optional:            true,
				Attributes: withWriteOnlySecrets([]string{"password"}, map[string]schema.Attribute{
					"addresses":   schema.ListAttribute{Required: true, ElementType: types.StringType, Validators: []validator.List{listvalidator.SizeAtLeast(1)}, MarkdownDescription: "The `host:port` addresses of the ClickHouse server."},
					"username":    schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString(""), MarkdownDescription: "The username of the service account we should use to connect to ClickHouse."},
					"password":    schema.StringAttribute{Optional: true, Computed: true, Sensitive: true, Default: stringdefault.StaticString(""), MarkdownDescription: "The password of the service account. We recommend storing this in a secret manager and referencing it via a *sensitive* Terraform variable, instead of putting it in plaintext in your Terraform config file."},
					"is_insecure": schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(false), MarkdownDescription: "Set to `true` to connect without TLS."},
				}),
			},
		},
	}
}

// withWriteOnlySecrets adds a write-only `<secret>_wo` and its `<secret>_wo_version` next to each named secret, so the
// secret can be kept out of plan and state. A required secret becomes optional, with exactly one of it and its `_wo`
// required; an optional one conflicts with its `_wo`.
func withWriteOnlySecrets(secrets []string, attributes map[string]schema.Attribute) map[string]schema.Attribute {
	for _, name := range secrets {
		writeOnlyName := name + "_wo"
		versionName := writeOnlyName + "_version"
		writeOnlyPath := path.MatchRelative().AtParent().AtName(writeOnlyName)

		secret, ok := attributes[name].(schema.StringAttribute)
		if !ok {
			panic(fmt.Sprintf("withWriteOnlySecrets: %q is not a string attribute", name))
		}
		if secret.Required {
			// Computed with a "" default, so a config that uses the `_wo` reads back "" here rather than null.
			secret.Required = false
			secret.Optional = true
			secret.Computed = true
			secret.Default = stringdefault.StaticString("")
			secret.Validators = append(secret.Validators, stringvalidator.ExactlyOneOf(writeOnlyPath))
			secret.MarkdownDescription += fmt.Sprintf(" Exactly one of `%s` or `%s` is required.", name, writeOnlyName)
		} else {
			secret.Validators = append(secret.Validators, stringvalidator.ConflictsWith(writeOnlyPath))
		}
		secret.MarkdownDescription += fmt.Sprintf(" To keep it out of Terraform state, use `%s` instead.", writeOnlyName)
		attributes[name] = secret

		attributes[writeOnlyName] = schema.StringAttribute{
			Optional:            true,
			Sensitive:           true,
			WriteOnly:           true,
			Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			MarkdownDescription: fmt.Sprintf("A write-only alternative to `%s` that Terraform never stores in plan or state. Requires Terraform 1.11 or later. Terraform can't see changes to it, so change `%s` to send a new value; otherwise a new value is only sent with the next update made for another reason.", name, versionName),
		}
		attributes[versionName] = schema.Int64Attribute{
			Optional: true,
			// Removing the `_wo` but keeping its version is an error, rather than a plan with no diff whose next unrelated
			// update quietly sends an empty secret. A `_wo` set without a version can still be removed without a diff.
			Validators:          []validator.Int64{int64validator.AlsoRequires(writeOnlyPath)},
			MarkdownDescription: fmt.Sprintf("Change this (for example, increment it) to send a new `%s`. Requires `%s`.", writeOnlyName, writeOnlyName),
		}
	}
	return attributes
}

func (r *ConnectorResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *ConnectorResource) GetUUIDFromState(ctx context.Context, state tfsdk.State, diagnostics *diag.Diagnostics) (string, bool) {
	var stateData tfmodels.Connector
	diagnostics.Append(state.Get(ctx, &stateData)...)
	return stateData.UUID.ValueString(), diagnostics.HasError()
}

func (r *ConnectorResource) GetPlanData(ctx context.Context, plan tfsdk.Plan, diagnostics *diag.Diagnostics) (tfmodels.Connector, bool) {
	var planData tfmodels.Connector
	diagnostics.Append(plan.Get(ctx, &planData)...)
	return planData, diagnostics.HasError()
}

// apiModel builds the API request from the plan, with each `_wo` secret filled in from config since Terraform leaves
// those out of the plan. It reads the plan again so the caller's plan data, which feeds state, never holds them.
func (r *ConnectorResource) apiModel(ctx context.Context, plan tfsdk.Plan, config tfsdk.Config) (openapi.PayloadsConnectorPayload, diag.Diagnostics) {
	var apiData, configData tfmodels.Connector
	diags := plan.Get(ctx, &apiData)
	diags.Append(config.Get(ctx, &configData)...)
	if diags.HasError() {
		return openapi.PayloadsConnectorPayload{}, diags
	}

	tfmodels.CopyWriteOnlySecrets(&apiData, configData)
	body, toAPIDiags := apiData.ToAPIModel()
	diags.Append(toAPIDiags...)
	return body, diags
}

func (r *ConnectorResource) SetStateData(ctx context.Context, state *tfsdk.State, diagnostics *diag.Diagnostics, apiConnector openapi.PayloadsFullConnector, prior tfmodels.Connector) {
	// Translate API response type into Terraform model and save it into state
	connector, diags := tfmodels.ConnectorFromAPIModel(apiConnector, prior)
	diagnostics.Append(diags...)
	if diagnostics.HasError() {
		return
	}

	diagnostics.Append(state.Set(ctx, connector)...)
}

func (r *ConnectorResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var configData tfmodels.Connector
	resp.Diagnostics.Append(req.Config.Get(ctx, &configData)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// The API rejects an SSH tunnel combined with a PrivateLink.
	if tfmodels.IsKnownAndNonEmpty(configData.SSHTunnelUUID) {
		for _, link := range configuredPrivateLinks(configData) {
			if tfmodels.IsKnownAndNonEmpty(link.value) {
				resp.Diagnostics.AddAttributeError(link.path, "Conflicting connection settings", fmt.Sprintf("`%s` can't be combined with `ssh_tunnel_uuid`.", link.path))
			}
		}
	}

	switch configData.Type.ValueString() {
	case string(openapi.EnumsConnectorSlugBigquery):
		if configData.BigQueryConfig == nil {
			resp.Diagnostics.AddError("bigquery_config is required", "Please provide `bigquery_config` inside `connector`.")
			return
		}
	case string(openapi.EnumsConnectorSlugCockroach):
		if configData.CockroachDBConfig == nil {
			resp.Diagnostics.AddError("cockroach_config is required", "Please provide `cockroach_config` inside `connector`.")
			return
		}
	case string(openapi.EnumsConnectorSlugDynamodb):
		if configData.DynamoDBConfig == nil {
			resp.Diagnostics.AddError("dynamodb_config is required", "Please provide `dynamodb_config` inside `connector`.")
			return
		}

		if tfmodels.IsKnownAndEmpty(configData.DynamoDBConfig.RoleARN) {
			if tfmodels.IsKnownAndEmpty(configData.DynamoDBConfig.AwsAccessKeyID) {
				resp.Diagnostics.AddError("access_key_id is required", "Please provide `access_key_id` inside `dynamodb_config`, or set `role_arn` to use IAM role assumption instead.")
			}
			if tfmodels.SecretMissing(configData.DynamoDBConfig.AwsSecretAccessKey, configData.DynamoDBConfig.AwsSecretAccessKeyWO) {
				resp.Diagnostics.AddError("secret_access_key is required", "Please provide `secret_access_key` inside `dynamodb_config`, or set `role_arn` to use IAM role assumption instead.")
			}
		}
	case string(openapi.EnumsConnectorSlugGcs):
		if configData.GCSConfig == nil {
			resp.Diagnostics.AddError("gcs_config is required", "Please provide `gcs_config` inside `connector`.")
			return
		}
	case string(openapi.EnumsConnectorSlugIceberg):
		if configData.IcebergConfig == nil {
			resp.Diagnostics.AddError("iceberg_config is required", "Please provide `iceberg_config` inside `connector`.")
			return
		}

		switch configData.IcebergConfig.Provider.ValueString() {
		case "s3tables":
			if tfmodels.IsKnownAndEmpty(configData.IcebergConfig.AwsAccessKeyID) {
				resp.Diagnostics.AddError("access_key_id is required for s3tables", "Please provide `access_key_id` inside `iceberg_config` when using `s3tables` provider.")
			}
			if tfmodels.SecretMissing(configData.IcebergConfig.AwsSecretAccessKey, configData.IcebergConfig.AwsSecretAccessKeyWO) {
				resp.Diagnostics.AddError("secret_access_key is required for s3tables", "Please provide `secret_access_key` inside `iceberg_config` when using `s3tables` provider.")
			}
			if tfmodels.IsKnownAndEmpty(configData.IcebergConfig.BucketARN) {
				resp.Diagnostics.AddError("bucket_arn is required for s3tables", "Please provide `bucket_arn` inside `iceberg_config` when using `s3tables` provider.")
			}
		case "rest":
			if tfmodels.IsKnownAndEmpty(configData.IcebergConfig.URI) {
				resp.Diagnostics.AddError("uri is required for rest catalog", "Please provide `uri` inside `iceberg_config` when using `rest` provider.")
			}
			if tfmodels.IsKnownAndEmpty(configData.IcebergConfig.Warehouse) {
				resp.Diagnostics.AddError("warehouse is required for rest catalog", "Please provide `warehouse` inside `iceberg_config` when using `rest` provider.")
			}
			if tfmodels.SecretMissing(configData.IcebergConfig.Token, configData.IcebergConfig.TokenWO) {
				if tfmodels.SecretMissing(configData.IcebergConfig.Credential, configData.IcebergConfig.CredentialWO) {
					resp.Diagnostics.AddError("token or credential is required for rest catalog", "Please provide either `token` or `credential` inside `iceberg_config` when using `rest` provider.")
				}
				if tfmodels.SecretSet(configData.IcebergConfig.Credential, configData.IcebergConfig.CredentialWO) {
					if tfmodels.IsKnownAndEmpty(configData.IcebergConfig.AuthURI) {
						resp.Diagnostics.AddError("auth_uri is required when using credential", "Please provide `auth_uri` inside `iceberg_config` when using `credential` authentication without `token`.")
					}
				}
			}
		}
	case string(openapi.EnumsConnectorSlugKeyspaces):
		if configData.KeyspacesConfig == nil {
			resp.Diagnostics.AddError("keyspaces_config is required", "Please provide `keyspaces_config` inside `connector`.")
			return
		}

		if tfmodels.IsKnownAndEmpty(configData.KeyspacesConfig.RoleARN) {
			if tfmodels.IsKnownAndEmpty(configData.KeyspacesConfig.AwsAccessKeyID) {
				resp.Diagnostics.AddError("access_key_id is required", "Please provide `access_key_id` inside `keyspaces_config`, or set `role_arn` to use IAM role assumption instead.")
			}
			if tfmodels.SecretMissing(configData.KeyspacesConfig.AwsSecretAccessKey, configData.KeyspacesConfig.AwsSecretAccessKeyWO) {
				resp.Diagnostics.AddError("secret_access_key is required", "Please provide `secret_access_key` inside `keyspaces_config`, or set `role_arn` to use IAM role assumption instead.")
			}
		}
	case string(openapi.EnumsConnectorSlugMongodb):
		if configData.MongoDBConfig == nil {
			resp.Diagnostics.AddError("mongodb_config is required", "Please provide `mongodb_config` inside `connector`.")
			return
		}
		// The API would replace the whole connection string with the link's DNS entry.
		for name, value := range map[string]types.String{"private_link_uuid": configData.PrivateLinkUUID, "snapshot_private_link_uuid": configData.SnapshotPrivateLinkUUID} {
			if tfmodels.IsKnownAndNonEmpty(value) {
				resp.Diagnostics.AddAttributeError(path.Root(name), "PrivateLink not supported", fmt.Sprintf("`%s` isn't supported for `mongodb` connectors.", name))
			}
		}
	case string(openapi.EnumsConnectorSlugMysql):
		if configData.MySQLConfig == nil {
			resp.Diagnostics.AddError("mysql_config is required", "Please provide `mysql_config` inside `connector`.")
			return
		}
	case string(openapi.EnumsConnectorSlugMssql):
		if configData.MSSQLConfig == nil {
			resp.Diagnostics.AddError("mssql_config is required", "Please provide `mssql_config` inside `connector`.")
			return
		}
	case string(openapi.EnumsConnectorSlugOracle):
		if configData.OracleConfig == nil {
			resp.Diagnostics.AddError("oracle_config is required", "Please provide `oracle_config` inside `connector`.")
			return
		}
	case string(openapi.EnumsConnectorSlugPostgresql):
		if configData.PostgresConfig == nil {
			resp.Diagnostics.AddError("postgresql_config is required", "Please provide `postgresql_config` inside `connector`.")
			return
		}
	case string(openapi.EnumsConnectorSlugRedshift):
		if configData.RedshiftConfig == nil {
			resp.Diagnostics.AddError("redshift_config is required", "Please provide `redshift_config` inside `connector`.")
			return
		}
	case string(openapi.EnumsConnectorSlugS3):
		if configData.S3Config == nil {
			resp.Diagnostics.AddError("s3_config is required", "Please provide `s3_config` inside `connector`.")
			return
		}

		if tfmodels.IsKnownAndEmpty(configData.S3Config.RoleARN) {
			if tfmodels.IsKnownAndEmpty(configData.S3Config.AccessKeyID) {
				resp.Diagnostics.AddError("access_key_id is required", "Please provide `access_key_id` inside `s3_config`, or set `role_arn` to use IAM role assumption instead.")
			}
			if tfmodels.SecretMissing(configData.S3Config.SecretAccessKey, configData.S3Config.SecretAccessKeyWO) {
				resp.Diagnostics.AddError("secret_access_key is required", "Please provide `secret_access_key` inside `s3_config`, or set `role_arn` to use IAM role assumption instead.")
			}
		}
	case string(openapi.EnumsConnectorSlugSmbShare):
		if configData.SMBShareConfig == nil {
			resp.Diagnostics.AddError("smb_share_config is required", "Please provide `smb_share_config` inside `connector`.")
			return
		}
		if tfmodels.ConflictingSMBSharePrivateLinks(configData.PrivateLinkUUID, configData.SMBShareConfig.PrivateLinkUUID) {
			resp.Diagnostics.AddAttributeError(path.Root("private_link_uuid"), "Conflicting PrivateLinks", "`private_link_uuid` and `smb_share_config.private_link_uuid` set the same PrivateLink, so they must match (`\"\"` included). Set only one of them.")
		}
	case string(openapi.EnumsConnectorSlugSnowflake):
		if configData.SnowflakeConfig == nil {
			resp.Diagnostics.AddError("snowflake_config is required", "Please provide `snowflake_config` inside `connector`.")
			return
		}

		// For snowflake, either account_identifier or account_url must be provided
		if configData.SnowflakeConfig.AccountIdentifier.IsNull() && configData.SnowflakeConfig.AccountURL.IsNull() {
			resp.Diagnostics.AddError("Either account_identifier or account_url must be provided", "Please provide either `account_identifier` or `account_url` inside `snowflake_config`. We recommend using `account_identifier`.")
		}

		// Either password or private_key must be provided
		snowflake := configData.SnowflakeConfig
		if tfmodels.AllNull([]types.String{snowflake.Password, snowflake.PasswordWO, snowflake.PrivateKey, snowflake.PrivateKeyWO}) {
			resp.Diagnostics.AddError("Either password or private_key must be provided", "Please provide either `password` or `private_key` inside `snowflake_config`. We recommend using `private_key`.")
		}
	case string(openapi.EnumsConnectorSlugDatabricks):
		if configData.DatabricksConfig == nil {
			resp.Diagnostics.AddError("databricks_config is required", "Please provide `databricks_config` inside `connector`.")
			return
		}

		databricks := configData.DatabricksConfig
		patSet := !tfmodels.AllNull([]types.String{databricks.PersonalAccessToken, databricks.PersonalAccessTokenWO})
		clientIDSet := !databricks.ClientID.IsNull()
		clientSecretSet := !tfmodels.AllNull([]types.String{databricks.ClientSecret, databricks.ClientSecretWO})

		if patSet && (clientIDSet || clientSecretSet) {
			resp.Diagnostics.AddError("Conflicting authentication methods", "`personal_access_token` conflicts with `client_id` and `client_secret`. Please provide either `personal_access_token` or both `client_id` and `client_secret`, not both.")
		}
		if !patSet && !clientIDSet && !clientSecretSet {
			resp.Diagnostics.AddError("Authentication is required", "Please provide either `personal_access_token` or both `client_id` and `client_secret` inside `databricks_config`.")
		}
		if clientIDSet != clientSecretSet {
			resp.Diagnostics.AddError("Incomplete OAuth M2M configuration", "Both `client_id` and `client_secret` must be provided together inside `databricks_config`.")
		}
	case string(openapi.EnumsConnectorSlugDelta):
		if configData.DeltaConfig == nil {
			resp.Diagnostics.AddError("delta_config is required", "Please provide `delta_config` inside `connector`.")
			return
		}

		if tfmodels.IsKnownAndEmpty(configData.DeltaConfig.RoleARN) {
			if tfmodels.IsKnownAndEmpty(configData.DeltaConfig.AccessKeyID) {
				resp.Diagnostics.AddError("access_key_id is required", "Please provide `access_key_id` inside `delta_config`, or set `role_arn` to use IAM role assumption instead.")
			}
			if tfmodels.SecretMissing(configData.DeltaConfig.SecretAccessKey, configData.DeltaConfig.SecretAccessKeyWO) {
				resp.Diagnostics.AddError("secret_access_key is required", "Please provide `secret_access_key` inside `delta_config`, or set `role_arn` to use IAM role assumption instead.")
			}
		}
	case string(openapi.EnumsConnectorSlugMotherduck):
		if configData.MotherDuckConfig == nil {
			resp.Diagnostics.AddError("motherduck_config is required", "Please provide `motherduck_config` inside `connector`.")
		}
	case string(openapi.EnumsConnectorSlugPlanetscale):
		if configData.PlanetScaleConfig == nil {
			resp.Diagnostics.AddError("planetscale_config is required", "Please provide `planetscale_config` inside `connector`.")
		}
	case string(openapi.EnumsConnectorSlugKafka):
		if configData.KafkaConfig == nil {
			resp.Diagnostics.AddError("kafka_config is required", "Please provide `kafka_config` inside `connector`.")
			return
		}

		resp.Diagnostics.Append(validateKafkaConfig(*configData.KafkaConfig)...)
	case string(openapi.EnumsConnectorSlugRedis):
		if configData.RedisConfig == nil {
			resp.Diagnostics.AddError("redis_config is required", "Please provide `redis_config` inside `connector`.")
		}
	case string(openapi.EnumsConnectorSlugKinesis):
		if configData.KinesisConfig == nil {
			resp.Diagnostics.AddError("kinesis_config is required", "Please provide `kinesis_config` inside `connector`.")
		}
	case string(openapi.EnumsConnectorSlugVelodb):
		if configData.VeloDBConfig == nil {
			resp.Diagnostics.AddError("velodb_config is required", "Please provide `velodb_config` inside `connector`.")
		}
	case string(openapi.EnumsConnectorSlugDocumentdb):
		if configData.DocumentDBConfig == nil {
			resp.Diagnostics.AddError("documentdb_config is required", "Please provide `documentdb_config` inside `connector`.")
		}
	case string(openapi.EnumsConnectorSlugClickhouse):
		if configData.ClickHouseConfig == nil {
			resp.Diagnostics.AddError("clickhouse_config is required", "Please provide `clickhouse_config` inside `connector`.")
		}
	}
}

// validateKafkaConfig rejects credentials the API would drop on save, since reading them back empty would make the
// apply fail with an inconsistent result.
func validateKafkaConfig(config tfmodels.KafkaSharedConfig) diag.Diagnostics {
	var diags diag.Diagnostics
	if config.SASLMechanism.IsUnknown() {
		return diags
	}

	switch config.SASLMechanism.ValueString() {
	case "PLAIN", "SCRAM-SHA-256", "SCRAM-SHA-512":
	case "":
		if tfmodels.IsKnownAndNonEmpty(config.Username) {
			diags.AddError("sasl_mechanism is required with a username", "Please set `sasl_mechanism` inside `kafka_config` to `PLAIN`, `SCRAM-SHA-256` or `SCRAM-SHA-512`, or remove `username`.")
		}
		if tfmodels.SecretSet(config.Password, config.PasswordWO) {
			diags.AddError("sasl_mechanism is required with a password", "Please set `sasl_mechanism` inside `kafka_config` to `PLAIN`, `SCRAM-SHA-256` or `SCRAM-SHA-512`, or remove `password`.")
		}
	default:
		if tfmodels.IsKnownAndNonEmpty(config.Username) {
			diags.AddError("username is not used with this sasl_mechanism", "`username` inside `kafka_config` is only used with `PLAIN`, `SCRAM-SHA-256` and `SCRAM-SHA-512`.")
		}
		if tfmodels.SecretSet(config.Password, config.PasswordWO) {
			diags.AddError("password is not used with this sasl_mechanism", "`password` inside `kafka_config` is only used with `PLAIN`, `SCRAM-SHA-256` and `SCRAM-SHA-512`.")
		}
	}

	if tfmodels.SecretSet(config.ClientKey, config.ClientKeyWO) {
		if tfmodels.IsKnownAndEmpty(config.ClientCert) {
			diags.AddError("client_cert is required with a client_key", "Please provide `client_cert` inside `kafka_config`, or remove `client_key`.")
		}
	}
	return diags
}

func (r *ConnectorResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	planData, hasError := r.GetPlanData(ctx, req.Plan, &resp.Diagnostics)
	if hasError {
		return
	}

	body, diags := r.apiModel(ctx, req.Plan, req.Config)
	resp.Diagnostics.Append(diags...)
	if diags.HasError() {
		return
	}

	connector, err := artieclient.JSON200(r.client.ConnectorCreateWithResponse(ctx, body))
	if err != nil {
		resp.Diagnostics.AddError("Unable to Create Connector", err.Error())
		return
	}

	r.SetStateData(ctx, &resp.State, &resp.Diagnostics, *connector, planData)
}

func (r *ConnectorResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var stateData tfmodels.Connector
	resp.Diagnostics.Append(req.State.Get(ctx, &stateData)...)
	if resp.Diagnostics.HasError() {
		return
	}

	connector, err := artieclient.JSON200(r.client.ConnectorDetailWithResponse(ctx, stateData.UUID.ValueString()))
	if err != nil {
		resp.Diagnostics.AddError("Unable to Read Connector", err.Error())
		return
	}

	r.SetStateData(ctx, &resp.State, &resp.Diagnostics, *connector, stateData)
}

func (r *ConnectorResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	planData, hasError := r.GetPlanData(ctx, req.Plan, &resp.Diagnostics)
	if hasError {
		return
	}

	body, diags := r.apiModel(ctx, req.Plan, req.Config)
	resp.Diagnostics.Append(diags...)
	if diags.HasError() {
		return
	}

	updatedConnector, err := artieclient.JSON200(r.client.ConnectorUpdateWithResponse(ctx, planData.UUID.ValueString(), body))
	if err != nil {
		resp.Diagnostics.AddError("Unable to Update Connector", err.Error())
		return
	}

	r.SetStateData(ctx, &resp.State, &resp.Diagnostics, *updatedConnector, planData)
}

func (r *ConnectorResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	connectorUUID, hasError := r.GetUUIDFromState(ctx, req.State, &resp.Diagnostics)
	if hasError {
		return
	}

	if err := artieclient.CheckResponse(r.client.ConnectorDeleteWithResponse(ctx, connectorUUID)); err != nil {
		resp.Diagnostics.AddError("Unable to Delete Connector", err.Error())
		return
	}
}

func (r *ConnectorResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("uuid"), req, resp)
}

// smbSharePrivateLinkPlanModifier makes an SMB share's top-level private_link_uuid follow smb_share_config's; see
// [tfmodels.SMBSharePrivateLinkPlan].
type smbSharePrivateLinkPlanModifier struct{}

func (smbSharePrivateLinkPlanModifier) Description(context.Context) string {
	return "Follows smb_share_config.private_link_uuid on an SMB share that leaves this out."
}

func (m smbSharePrivateLinkPlanModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (smbSharePrivateLinkPlanModifier) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	var connectorType, smbPrivateLinkUUID types.String
	var smbShareConfig types.Object
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("type"), &connectorType)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("smb_share_config"), &smbShareConfig)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("smb_share_config").AtName("private_link_uuid"), &smbPrivateLinkUUID)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// GetAttribute reads a field of an unknown block as null, not unknown.
	if smbShareConfig.IsUnknown() {
		smbPrivateLinkUUID = types.StringUnknown()
	}
	resp.PlanValue = tfmodels.SMBSharePrivateLinkPlan(connectorType, req.ConfigValue, smbPrivateLinkUUID, resp.PlanValue)
}

// sshTunnelDetachesPrivateLinkPlanModifier plans a PrivateLink left out of the config as removed ("") when the config
// sets an SSH tunnel, since the API rejects a connector with both, so switching from a PrivateLink to an SSH tunnel
// doesn't need the link set to "" by hand.
type sshTunnelDetachesPrivateLinkPlanModifier struct{}

func (sshTunnelDetachesPrivateLinkPlanModifier) Description(context.Context) string {
	return "Removes a PrivateLink left out of the config when ssh_tunnel_uuid is set."
}

func (m sshTunnelDetachesPrivateLinkPlanModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (sshTunnelDetachesPrivateLinkPlanModifier) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.ConfigValue.IsNull() {
		return
	}
	var sshTunnelUUID types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("ssh_tunnel_uuid"), &sshTunnelUUID)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.PlanValue = sshTunnelPrivateLinkPlan(sshTunnelUUID, resp.PlanValue)
}

// sshTunnelPrivateLinkPlan returns the plan for a PrivateLink left out of the config: "" when an SSH tunnel is set,
// unknown when the tunnel is only known at apply, and plan unchanged otherwise.
func sshTunnelPrivateLinkPlan(sshTunnelUUID, plan types.String) types.String {
	if sshTunnelUUID.IsUnknown() {
		return types.StringUnknown()
	}
	if sshTunnelUUID.ValueString() == "" {
		return plan
	}
	return types.StringValue("")
}

type privateLinkAttribute struct {
	path  path.Path
	value types.String
}

// configuredPrivateLinks returns the connector's configured PrivateLinks, the SMB share block's included.
func configuredPrivateLinks(config tfmodels.Connector) []privateLinkAttribute {
	links := []privateLinkAttribute{
		{path.Root("private_link_uuid"), config.PrivateLinkUUID},
		{path.Root("snapshot_private_link_uuid"), config.SnapshotPrivateLinkUUID},
	}
	if config.SMBShareConfig != nil {
		links = append(links, privateLinkAttribute{path.Root("smb_share_config").AtName("private_link_uuid"), config.SMBShareConfig.PrivateLinkUUID})
	}
	return links
}

// privateLinkDetachesSSHTunnelPlanModifier plans an SSH tunnel left out of the config as removed ("") when the config
// sets a PrivateLink, the reverse of sshTunnelDetachesPrivateLinkPlanModifier, so switching from an SSH tunnel to a
// PrivateLink doesn't need the tunnel set to "" by hand.
type privateLinkDetachesSSHTunnelPlanModifier struct{}

func (privateLinkDetachesSSHTunnelPlanModifier) Description(context.Context) string {
	return "Removes an SSH tunnel left out of the config when a PrivateLink is set."
}

func (m privateLinkDetachesSSHTunnelPlanModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (privateLinkDetachesSSHTunnelPlanModifier) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.ConfigValue.IsNull() {
		return
	}
	var config tfmodels.Connector
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.PlanValue = privateLinkSSHTunnelPlan(configuredPrivateLinks(config), resp.PlanValue)
}

// privateLinkSSHTunnelPlan returns the plan for an SSH tunnel left out of the config: "" when a PrivateLink is set,
// unknown when one is only known at apply, and plan unchanged otherwise.
func privateLinkSSHTunnelPlan(links []privateLinkAttribute, plan types.String) types.String {
	unknown := false
	for _, link := range links {
		if tfmodels.IsKnownAndNonEmpty(link.value) {
			return types.StringValue("")
		}
		if link.value.IsUnknown() {
			unknown = true
		}
	}
	if unknown {
		return types.StringUnknown()
	}
	return plan
}
