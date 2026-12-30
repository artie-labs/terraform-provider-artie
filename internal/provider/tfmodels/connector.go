package tfmodels

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"terraform-provider-artie/internal/lib"
	"terraform-provider-artie/internal/openapi"
)

type Connector struct {
	UUID              types.String             `tfsdk:"uuid"`
	SSHTunnelUUID     types.String             `tfsdk:"ssh_tunnel_uuid"`
	Type              types.String             `tfsdk:"type"`
	Name              types.String             `tfsdk:"name"`
	DataPlaneName     types.String             `tfsdk:"data_plane_name"`
	BigQueryConfig    *BigQuerySharedConfig    `tfsdk:"bigquery_config"`
	CockroachDBConfig *CockroachDBSharedConfig `tfsdk:"cockroach_config"`
	DynamoDBConfig    *DynamoDBConfig          `tfsdk:"dynamodb_config"`
	GCSConfig         *GCSSharedConfig         `tfsdk:"gcs_config"`
	IcebergConfig     *IcebergSharedConfig     `tfsdk:"iceberg_config"`
	MongoDBConfig     *MongoDBSharedConfig     `tfsdk:"mongodb_config"`
	MySQLConfig       *MySQLSharedConfig       `tfsdk:"mysql_config"`
	MSSQLConfig       *MSSQLSharedConfig       `tfsdk:"mssql_config"`
	OracleConfig      *OracleSharedConfig      `tfsdk:"oracle_config"`
	PostgresConfig    *PostgresSharedConfig    `tfsdk:"postgresql_config"`
	RedshiftConfig    *RedshiftSharedConfig    `tfsdk:"redshift_config"`
	S3Config          *S3SharedConfig          `tfsdk:"s3_config"`
	SMBShareConfig    *SMBShareConfig          `tfsdk:"smb_share_config"`
	SnowflakeConfig   *SnowflakeSharedConfig   `tfsdk:"snowflake_config"`
	DatabricksConfig  *DatabricksSharedConfig  `tfsdk:"databricks_config"`
	KeyspacesConfig   *KeyspacesSharedConfig   `tfsdk:"keyspaces_config"`
	DeltaConfig       *S3SharedConfig          `tfsdk:"delta_config"`
	MotherDuckConfig  *MotherDuckSharedConfig  `tfsdk:"motherduck_config"`
	PlanetScaleConfig *PlanetScaleSharedConfig `tfsdk:"planetscale_config"`
	KafkaConfig       *KafkaSharedConfig       `tfsdk:"kafka_config"`
	RedisConfig       *RedisSharedConfig       `tfsdk:"redis_config"`
	KinesisConfig     *KinesisSharedConfig     `tfsdk:"kinesis_config"`
	VeloDBConfig      *VeloDBSharedConfig      `tfsdk:"velodb_config"`
	DocumentDBConfig  *DocumentDBSharedConfig  `tfsdk:"documentdb_config"`
	ClickHouseConfig  *ClickHouseSharedConfig  `tfsdk:"clickhouse_config"`

	PrivateLinkUUID         types.String `tfsdk:"private_link_uuid"`
	SnapshotPrivateLinkUUID types.String `tfsdk:"snapshot_private_link_uuid"`
	DefaultDatabase         types.String `tfsdk:"default_database"`
}

func (c Connector) sharedConfig() (ConnectorConfig, error) {
	var sharedConfig ConnectorConfig
	switch openapi.EnumsConnectorSlug(c.Type.ValueString()) {
	case openapi.EnumsConnectorSlugApi:
		// No config needed
	case openapi.EnumsConnectorSlugBigquery:
		sharedConfig = c.BigQueryConfig.ToAPIModel()
	case openapi.EnumsConnectorSlugCockroach:
		sharedConfig = c.CockroachDBConfig.ToAPIModel()
	case openapi.EnumsConnectorSlugDynamodb:
		sharedConfig = c.DynamoDBConfig.ToAPIModel()
	case openapi.EnumsConnectorSlugGcs:
		sharedConfig = c.GCSConfig.ToAPIModel()
	case openapi.EnumsConnectorSlugIceberg:
		sharedConfig = c.IcebergConfig.ToAPIModel()
	case openapi.EnumsConnectorSlugMongodb:
		sharedConfig = c.MongoDBConfig.ToAPIModel()
	case openapi.EnumsConnectorSlugMysql:
		sharedConfig = c.MySQLConfig.ToAPIModel()
	case openapi.EnumsConnectorSlugMssql:
		sharedConfig = c.MSSQLConfig.ToAPIModel()
	case openapi.EnumsConnectorSlugOracle:
		sharedConfig = c.OracleConfig.ToAPIModel()
	case openapi.EnumsConnectorSlugPostgresql:
		sharedConfig = c.PostgresConfig.ToAPIModel()
	case openapi.EnumsConnectorSlugRedshift:
		sharedConfig = c.RedshiftConfig.ToAPIModel()
	case openapi.EnumsConnectorSlugS3:
		sharedConfig = c.S3Config.ToAPIModel()
	case openapi.EnumsConnectorSlugSmbShare:
		sharedConfig = c.SMBShareConfig.ToAPIModel()
	case openapi.EnumsConnectorSlugSnowflake:
		sharedConfig = c.SnowflakeConfig.ToAPIModel()
	case openapi.EnumsConnectorSlugDatabricks:
		sharedConfig = c.DatabricksConfig.ToAPIModel()
	case openapi.EnumsConnectorSlugKeyspaces:
		sharedConfig = c.KeyspacesConfig.ToAPIModel()
	case openapi.EnumsConnectorSlugDelta:
		sharedConfig = c.DeltaConfig.ToAPIModel()
	case openapi.EnumsConnectorSlugMotherduck:
		sharedConfig = c.MotherDuckConfig.ToAPIModel()
	case openapi.EnumsConnectorSlugPlanetscale:
		sharedConfig = c.PlanetScaleConfig.ToAPIModel()
	case openapi.EnumsConnectorSlugKafka:
		sharedConfig = c.KafkaConfig.ToAPIModel()
	case openapi.EnumsConnectorSlugRedis:
		sharedConfig = c.RedisConfig.ToAPIModel()
	case openapi.EnumsConnectorSlugKinesis:
		sharedConfig = c.KinesisConfig.ToAPIModel()
	case openapi.EnumsConnectorSlugVelodb:
		sharedConfig = c.VeloDBConfig.ToAPIModel()
	case openapi.EnumsConnectorSlugDocumentdb:
		sharedConfig = c.DocumentDBConfig.ToAPIModel()
	case openapi.EnumsConnectorSlugClickhouse:
		sharedConfig = c.ClickHouseConfig.ToAPIModel()
	default:
		return ConnectorConfig{}, fmt.Errorf("unhandled connector type: %s", c.Type.ValueString())
	}
	return sharedConfig, nil
}

func (c Connector) ToAPIModel() (openapi.PayloadsConnectorPayload, diag.Diagnostics) {
	sharedConfig, err := c.sharedConfig()
	if err != nil {
		return openapi.PayloadsConnectorPayload{}, []diag.Diagnostic{diag.NewErrorDiagnostic("Unable to convert Connector to API model", err.Error())}
	}

	apiSharedConfig, err := sharedConfig.toAPIModel()
	if err != nil {
		return openapi.PayloadsConnectorPayload{}, []diag.Diagnostic{diag.NewErrorDiagnostic("Unable to convert Connector to API model", err.Error())}
	}

	sshTunnelUUID, diags := parseOptionalUUID(c.SSHTunnelUUID)
	if diags.HasError() {
		return openapi.PayloadsConnectorPayload{}, diags
	}

	privateLinkUUID, diags := parseOptionalUUID(c.smbOrTopLevelPrivateLinkUUID())
	if diags.HasError() {
		return openapi.PayloadsConnectorPayload{}, diags
	}

	snapshotPrivateLinkUUID, diags := parseOptionalUUID(c.SnapshotPrivateLinkUUID)
	if diags.HasError() {
		return openapi.PayloadsConnectorPayload{}, diags
	}

	return openapi.PayloadsConnectorPayload{
		// UUID is unknown on create; on update the API uses it to resolve masked sensitive values.
		Uuid:            nonEmptyStringPointer(c.UUID),
		Type:            stringPointer(c.Type),
		DataPlaneName:   nonEmptyStringPointer(c.DataPlaneName),
		Label:           stringPointer(c.Name),
		SharedConfig:    apiSharedConfig,
		SshTunnelUUID:   sshTunnelUUID,
		PrivateLinkUUID: privateLinkUUID,
		// The API keeps the saved default database when this is left out.
		DefaultDatabase:         stringPointer(c.DefaultDatabase),
		SnapshotPrivateLinkUUID: snapshotPrivateLinkUUID,
	}, diags
}

// smbOrTopLevelPrivateLinkUUID returns smb_share_config.private_link_uuid when an SMB share sets it, and the top-level
// private_link_uuid otherwise. A stray smb_share_config block on another type is ignored like its sharedConfig.
func (c Connector) smbOrTopLevelPrivateLinkUUID() types.String {
	if openapi.EnumsConnectorSlug(c.Type.ValueString()) != openapi.EnumsConnectorSlugSmbShare {
		return c.PrivateLinkUUID
	}
	if c.SMBShareConfig == nil {
		return c.PrivateLinkUUID
	}
	if c.SMBShareConfig.PrivateLinkUUID.ValueString() == "" {
		return c.PrivateLinkUUID
	}
	return c.SMBShareConfig.PrivateLinkUUID
}

// SMBSharePrivateLinkPlan plans the top-level private_link_uuid of an SMB share whose config leaves it out: it follows
// smb_share_config.private_link_uuid, so changing or removing the link there moves the top-level value with it.
// It returns plan unchanged for other types or when the config sets the top-level value.
func SMBSharePrivateLinkPlan(connectorType, configValue, smbConfigValue, plan types.String) types.String {
	if connectorType.ValueString() != string(openapi.EnumsConnectorSlugSmbShare) {
		return plan
	}
	if !configValue.IsNull() {
		return plan
	}
	if smbConfigValue.IsUnknown() {
		return types.StringUnknown()
	}
	return types.StringValue(smbConfigValue.ValueString())
}

// ConflictingSMBSharePrivateLinks reports whether an SMB share's config sets the top-level private_link_uuid, "" included,
// to something other than a non-empty smb_share_config.private_link_uuid.
func ConflictingSMBSharePrivateLinks(topLevel, smbShare types.String) bool {
	if !IsKnown(topLevel) {
		return false
	}
	if !IsKnownAndNonEmpty(smbShare) {
		return false
	}
	return topLevel.ValueString() != smbShare.ValueString()
}

// smbSharePrivateLinkConfigured reports whether smb_share_config.private_link_uuid should read back the connector's
// PrivateLink: only when the prior plan or state sets it (or after an import, which has no prior block), so a config
// that uses the top-level private_link_uuid keeps "" there.
func smbSharePrivateLinkConfigured(prior Connector) bool {
	if prior.SMBShareConfig == nil {
		return true
	}
	return !IsKnownAndEmpty(prior.SMBShareConfig.PrivateLinkUUID)
}

// snowflakeAccountIDPattern matches dashboard's connconfig.SnowflakeConfig.SnowflakeAccount.
var snowflakeAccountIDPattern = regexp.MustCompile(`^[a-zA-Z]{1}[a-zA-Z0-9-_]*$`)

// snowflakeGeneratedLabel returns the display label the API builds for an unnamed Snowflake connector
// ("Snowflake (<account>)"), matching dashboard's connectorDisplayName, or "" when the account cannot be parsed.
func snowflakeGeneratedLabel(config ConnectorConfig) string {
	account := snowflakeAccount(config)
	if account == "" {
		return ""
	}
	return fmt.Sprintf("Snowflake (%s)", account)
}

func snowflakeAccount(config ConnectorConfig) string {
	if config.SnowflakeAccountIdentifier != "" {
		parts := strings.Split(config.SnowflakeAccountIdentifier, "-")
		if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
			return ""
		}
		return config.SnowflakeAccountIdentifier
	}
	if config.SnowflakeAccountURL == "" {
		return ""
	}
	accountURL, err := url.Parse(config.SnowflakeAccountURL)
	if err != nil || accountURL.Scheme != "https" {
		return ""
	}
	subdomain, ok := strings.CutSuffix(accountURL.Host, ".snowflakecomputing.com")
	if !ok {
		return ""
	}
	account, _, _ := strings.Cut(strings.Replace(subdomain, "_", ".", 1), ".")
	if !snowflakeAccountIDPattern.MatchString(account) {
		return ""
	}
	return account
}

// ConnectorFromAPIModel converts an API connector into the Terraform model. prior is the plan or state the request
// started from; its secrets replace any the API returned masked. An import has no prior, so its secrets are all masked.
func ConnectorFromAPIModel(apiModel openapi.PayloadsFullConnector, prior Connector) (Connector, diag.Diagnostics) {
	config, err := connectorConfigFromAPIModel(apiModel.SharedConfig)
	if err != nil {
		return Connector{}, []diag.Diagnostic{diag.NewErrorDiagnostic("Unable to convert API model to Connector", err.Error())}
	}
	if priorConfig, err := prior.sharedConfig(); err != nil {
		// prior has no type during an import, so there are no secrets to keep yet.
		config.maskSecrets()
	} else {
		config.keepMaskedSecrets(priorConfig)
		// With a PrivateLink the API stores its DNS entry as the host it dials, so keep the host as configured. An
		// import has no prior and keeps the API's value.
		if apiModel.PrivateLinkUUID != nil {
			config.Host = priorConfig.Host
		}
		if apiModel.SnapshotPrivateLinkUUID != nil {
			config.SnapshotHost = priorConfig.SnapshotHost
		}
	}

	name := types.StringValue(apiModel.Label)
	// An unnamed Snowflake connector reads back a generated "Snowflake (<account>)" label; normalize it to "" unless
	// prior already had that exact name, so omitted/empty names and imports stay unnamed while UI renames are preserved.
	if apiModel.Type == openapi.EnumsConnectorSlugSnowflake {
		if generated := snowflakeGeneratedLabel(config); generated != "" && apiModel.Label == generated && prior.Name.ValueString() != generated {
			name = types.StringValue("")
		}
	}

	connector := Connector{
		UUID:          types.StringValue(apiModel.Uuid.String()),
		Type:          types.StringValue(string(apiModel.Type)),
		DataPlaneName: types.StringValue(lib.RemovePtr(apiModel.DataPlaneName)),
		Name:          name,
		SSHTunnelUUID: optionalUUIDToStringValue(apiModel.SshTunnelUUID),
		// Filled for every type, an SMB share included, so it shows the PrivateLink in use however it was set.
		PrivateLinkUUID:         optionalUUIDToStringValue(apiModel.PrivateLinkUUID),
		SnapshotPrivateLinkUUID: optionalUUIDToStringValue(apiModel.SnapshotPrivateLinkUUID),
		DefaultDatabase:         types.StringValue(lib.RemovePtr(apiModel.DefaultDatabase)),
	}

	switch apiModel.Type {
	case openapi.EnumsConnectorSlugApi:
		// No config needed
	case openapi.EnumsConnectorSlugBigquery:
		connector.BigQueryConfig = BigQuerySharedConfigFromAPIModel(config)
	case openapi.EnumsConnectorSlugCockroach:
		connector.CockroachDBConfig = CockroachDBSharedConfigFromAPIModel(config)
	case openapi.EnumsConnectorSlugDynamodb:
		connector.DynamoDBConfig = DynamoDBConfigFromAPIModel(config)
	case openapi.EnumsConnectorSlugGcs:
		connector.GCSConfig = GCSSharedConfigFromAPIModel(config)
	case openapi.EnumsConnectorSlugIceberg:
		connector.IcebergConfig = IcebergSharedConfigFromAPIModel(config)
	case openapi.EnumsConnectorSlugMongodb:
		connector.MongoDBConfig = MongoDBSharedConfigFromAPIModel(config)
	case openapi.EnumsConnectorSlugMysql:
		connector.MySQLConfig = MySQLSharedConfigFromAPIModel(config)
	case openapi.EnumsConnectorSlugMssql:
		connector.MSSQLConfig = MSSQLSharedConfigFromAPIModel(config)
	case openapi.EnumsConnectorSlugOracle:
		connector.OracleConfig = OracleSharedConfigFromAPIModel(config)
	case openapi.EnumsConnectorSlugPostgresql:
		connector.PostgresConfig = PostgresSharedConfigFromAPIModel(config)
	case openapi.EnumsConnectorSlugRedshift:
		connector.RedshiftConfig = RedshiftSharedConfigFromAPIModel(config)
	case openapi.EnumsConnectorSlugS3:
		connector.S3Config = S3SharedConfigFromAPIModel(config)
	case openapi.EnumsConnectorSlugSmbShare:
		var smbPrivateLinkUUID *uuid.UUID
		if smbSharePrivateLinkConfigured(prior) {
			smbPrivateLinkUUID = apiModel.PrivateLinkUUID
		}
		connector.SMBShareConfig = SMBShareConfigFromAPIModel(config, smbPrivateLinkUUID)
	case openapi.EnumsConnectorSlugSnowflake:
		connector.SnowflakeConfig = SnowflakeSharedConfigFromAPIModel(config)
	case openapi.EnumsConnectorSlugDatabricks:
		connector.DatabricksConfig = DatabricksSharedConfigFromAPIModel(config)
	case openapi.EnumsConnectorSlugKeyspaces:
		connector.KeyspacesConfig = KeyspacesSharedConfigFromAPIModel(config)
	case openapi.EnumsConnectorSlugDelta:
		connector.DeltaConfig = S3SharedConfigFromAPIModel(config)
	case openapi.EnumsConnectorSlugMotherduck:
		connector.MotherDuckConfig = MotherDuckSharedConfigFromAPIModel(config)
	case openapi.EnumsConnectorSlugPlanetscale:
		connector.PlanetScaleConfig = PlanetScaleSharedConfigFromAPIModel(config)
	case openapi.EnumsConnectorSlugKafka:
		connector.KafkaConfig = KafkaSharedConfigFromAPIModel(config)
	case openapi.EnumsConnectorSlugRedis:
		connector.RedisConfig = RedisSharedConfigFromAPIModel(config)
	case openapi.EnumsConnectorSlugKinesis:
		connector.KinesisConfig = KinesisSharedConfigFromAPIModel(config)
	case openapi.EnumsConnectorSlugVelodb:
		connector.VeloDBConfig = VeloDBSharedConfigFromAPIModel(config)
	case openapi.EnumsConnectorSlugDocumentdb:
		connector.DocumentDBConfig = DocumentDBSharedConfigFromAPIModel(config)
	case openapi.EnumsConnectorSlugClickhouse:
		connector.ClickHouseConfig = ClickHouseSharedConfigFromAPIModel(config)
	default:
		return Connector{}, []diag.Diagnostic{diag.NewErrorDiagnostic(
			"Unable to convert API model to Connector", fmt.Sprintf("invalid connector type: %s", apiModel.Type),
		)}
	}

	// The API doesn't know about `_wo_version`s, so they come from prior.
	copyConfigFields(&connector, prior, "_wo_version")
	return connector, nil
}

type BigQuerySharedConfig struct {
	ProjectID                types.String `tfsdk:"project_id"`
	Location                 types.String `tfsdk:"location"`
	CredentialsData          types.String `tfsdk:"credentials_data"`
	CredentialsDataWO        types.String `tfsdk:"credentials_data_wo"`
	CredentialsDataWOVersion types.Int64  `tfsdk:"credentials_data_wo_version"`
}

func (b BigQuerySharedConfig) ToAPIModel() ConnectorConfig {
	return ConnectorConfig{
		GCPProjectID:       b.ProjectID.ValueString(),
		GCPLocation:        b.Location.ValueString(),
		GCPCredentialsData: writeOnlyOr(b.CredentialsDataWO, b.CredentialsData),
	}
}

func BigQuerySharedConfigFromAPIModel(apiModel ConnectorConfig) *BigQuerySharedConfig {
	return &BigQuerySharedConfig{
		ProjectID:       types.StringValue(apiModel.GCPProjectID),
		Location:        types.StringValue(apiModel.GCPLocation),
		CredentialsData: types.StringValue(apiModel.GCPCredentialsData),
	}
}

type DynamoDBConfig struct {
	StreamArn                   types.String `tfsdk:"stream_arn"`
	AwsAccessKeyID              types.String `tfsdk:"access_key_id"`
	AwsSecretAccessKey          types.String `tfsdk:"secret_access_key"`
	AwsSecretAccessKeyWO        types.String `tfsdk:"secret_access_key_wo"`
	AwsSecretAccessKeyWOVersion types.Int64  `tfsdk:"secret_access_key_wo_version"`
	RoleARN                     types.String `tfsdk:"role_arn"`
	ExternalID                  types.String `tfsdk:"external_id"`
}

func (d DynamoDBConfig) ToAPIModel() ConnectorConfig {
	return ConnectorConfig{
		DynamoStreamArn:    d.StreamArn.ValueString(),
		AWSAccessKeyID:     d.AwsAccessKeyID.ValueString(),
		AWSSecretAccessKey: writeOnlyOr(d.AwsSecretAccessKeyWO, d.AwsSecretAccessKey),
		AWSRoleARN:         d.RoleARN.ValueString(),
		AWSExternalID:      d.ExternalID.ValueString(),
	}
}

func DynamoDBConfigFromAPIModel(apiDynamoCfg ConnectorConfig) *DynamoDBConfig {
	return &DynamoDBConfig{
		StreamArn:          types.StringValue(apiDynamoCfg.DynamoStreamArn),
		AwsAccessKeyID:     types.StringValue(apiDynamoCfg.AWSAccessKeyID),
		AwsSecretAccessKey: types.StringValue(apiDynamoCfg.AWSSecretAccessKey),
		RoleARN:            types.StringValue(apiDynamoCfg.AWSRoleARN),
		ExternalID:         types.StringValue(apiDynamoCfg.AWSExternalID),
	}
}

type CockroachDBSharedConfig struct {
	Host              types.String `tfsdk:"host"`
	SnapshotHost      types.String `tfsdk:"snapshot_host"`
	SnapshotPort      types.Int32  `tfsdk:"snapshot_port"`
	Port              types.Int32  `tfsdk:"port"`
	Username          types.String `tfsdk:"username"`
	Password          types.String `tfsdk:"password"`
	PasswordWO        types.String `tfsdk:"password_wo"`
	PasswordWOVersion types.Int64  `tfsdk:"password_wo_version"`
}

func (c CockroachDBSharedConfig) ToAPIModel() ConnectorConfig {
	return ConnectorConfig{
		Host:         c.Host.ValueString(),
		SnapshotHost: c.SnapshotHost.ValueString(),
		SnapshotPort: c.SnapshotPort.ValueInt32(),
		Port:         c.Port.ValueInt32(),
		User:         c.Username.ValueString(),
		Password:     writeOnlyOr(c.PasswordWO, c.Password),
	}
}

func CockroachDBSharedConfigFromAPIModel(apiModel ConnectorConfig) *CockroachDBSharedConfig {
	return &CockroachDBSharedConfig{
		Host:         types.StringValue(apiModel.Host),
		SnapshotHost: types.StringValue(apiModel.SnapshotHost),
		SnapshotPort: types.Int32Value(apiModel.SnapshotPort),
		Port:         types.Int32Value(apiModel.Port),
		Username:     types.StringValue(apiModel.User),
		Password:     types.StringValue(apiModel.Password),
	}
}

type MongoDBSharedConfig struct {
	Host              types.String `tfsdk:"host"`
	Username          types.String `tfsdk:"username"`
	Password          types.String `tfsdk:"password"`
	PasswordWO        types.String `tfsdk:"password_wo"`
	PasswordWOVersion types.Int64  `tfsdk:"password_wo_version"`
}

func (m MongoDBSharedConfig) ToAPIModel() ConnectorConfig {
	return ConnectorConfig{
		Host:     m.Host.ValueString(),
		User:     m.Username.ValueString(),
		Password: writeOnlyOr(m.PasswordWO, m.Password),
	}
}

func MongoDBSharedConfigFromAPIModel(apiModel ConnectorConfig) *MongoDBSharedConfig {
	return &MongoDBSharedConfig{
		Host:     types.StringValue(apiModel.Host),
		Username: types.StringValue(apiModel.User),
		Password: types.StringValue(apiModel.Password),
	}
}

type MySQLSharedConfig struct {
	Host              types.String `tfsdk:"host"`
	SnapshotHost      types.String `tfsdk:"snapshot_host"`
	SnapshotPort      types.Int32  `tfsdk:"snapshot_port"`
	Port              types.Int32  `tfsdk:"port"`
	Username          types.String `tfsdk:"username"`
	Password          types.String `tfsdk:"password"`
	PasswordWO        types.String `tfsdk:"password_wo"`
	PasswordWOVersion types.Int64  `tfsdk:"password_wo_version"`
	TLSMode           types.String `tfsdk:"tls_mode"`
}

func (m MySQLSharedConfig) ToAPIModel() ConnectorConfig {
	return ConnectorConfig{
		Host:         m.Host.ValueString(),
		SnapshotHost: m.SnapshotHost.ValueString(),
		SnapshotPort: m.SnapshotPort.ValueInt32(),
		Port:         m.Port.ValueInt32(),
		User:         m.Username.ValueString(),
		Password:     writeOnlyOr(m.PasswordWO, m.Password),
		MySQLTLSMode: m.TLSMode.ValueString(),
	}
}

func MySQLSharedConfigFromAPIModel(apiModel ConnectorConfig) *MySQLSharedConfig {
	return &MySQLSharedConfig{
		Host:         types.StringValue(apiModel.Host),
		SnapshotHost: types.StringValue(apiModel.SnapshotHost),
		SnapshotPort: types.Int32Value(apiModel.SnapshotPort),
		Port:         types.Int32Value(apiModel.Port),
		Username:     types.StringValue(apiModel.User),
		Password:     types.StringValue(apiModel.Password),
		TLSMode:      types.StringValue(apiModel.MySQLTLSMode),
	}
}

type MSSQLSharedConfig struct {
	Host              types.String `tfsdk:"host"`
	SnapshotHost      types.String `tfsdk:"snapshot_host"`
	Port              types.Int32  `tfsdk:"port"`
	Username          types.String `tfsdk:"username"`
	Password          types.String `tfsdk:"password"`
	PasswordWO        types.String `tfsdk:"password_wo"`
	PasswordWOVersion types.Int64  `tfsdk:"password_wo_version"`
}

func (r MSSQLSharedConfig) ToAPIModel() ConnectorConfig {
	return ConnectorConfig{
		Host:         r.Host.ValueString(),
		SnapshotHost: r.SnapshotHost.ValueString(),
		Port:         r.Port.ValueInt32(),
		Username:     r.Username.ValueString(),
		Password:     writeOnlyOr(r.PasswordWO, r.Password),
	}
}

func MSSQLSharedConfigFromAPIModel(apiModel ConnectorConfig) *MSSQLSharedConfig {
	return &MSSQLSharedConfig{
		Host:         types.StringValue(apiModel.Host),
		SnapshotHost: types.StringValue(apiModel.SnapshotHost),
		Port:         types.Int32Value(apiModel.Port),
		Username:     types.StringValue(apiModel.Username),
		Password:     types.StringValue(apiModel.Password),
	}
}

type OracleSharedConfig struct {
	Host              types.String `tfsdk:"host"`
	SnapshotHost      types.String `tfsdk:"snapshot_host"`
	Port              types.Int32  `tfsdk:"port"`
	Username          types.String `tfsdk:"username"`
	Password          types.String `tfsdk:"password"`
	PasswordWO        types.String `tfsdk:"password_wo"`
	PasswordWOVersion types.Int64  `tfsdk:"password_wo_version"`
}

func (o OracleSharedConfig) ToAPIModel() ConnectorConfig {
	return ConnectorConfig{
		Host:         o.Host.ValueString(),
		SnapshotHost: o.SnapshotHost.ValueString(),
		Port:         o.Port.ValueInt32(),
		User:         o.Username.ValueString(),
		Password:     writeOnlyOr(o.PasswordWO, o.Password),
	}
}

func OracleSharedConfigFromAPIModel(apiModel ConnectorConfig) *OracleSharedConfig {
	return &OracleSharedConfig{
		Host:         types.StringValue(apiModel.Host),
		SnapshotHost: types.StringValue(apiModel.SnapshotHost),
		Port:         types.Int32Value(apiModel.Port),
		Username:     types.StringValue(apiModel.User),
		Password:     types.StringValue(apiModel.Password),
	}
}

type PostgresSharedConfig struct {
	Host              types.String `tfsdk:"host"`
	SnapshotHost      types.String `tfsdk:"snapshot_host"`
	Port              types.Int32  `tfsdk:"port"`
	Username          types.String `tfsdk:"username"`
	Password          types.String `tfsdk:"password"`
	PasswordWO        types.String `tfsdk:"password_wo"`
	PasswordWOVersion types.Int64  `tfsdk:"password_wo_version"`
}

func (p PostgresSharedConfig) ToAPIModel() ConnectorConfig {
	return ConnectorConfig{
		Host:         p.Host.ValueString(),
		SnapshotHost: p.SnapshotHost.ValueString(),
		Port:         p.Port.ValueInt32(),
		User:         p.Username.ValueString(),
		Password:     writeOnlyOr(p.PasswordWO, p.Password),
	}
}

func PostgresSharedConfigFromAPIModel(apiModel ConnectorConfig) *PostgresSharedConfig {
	return &PostgresSharedConfig{
		Host:         types.StringValue(apiModel.Host),
		SnapshotHost: types.StringValue(apiModel.SnapshotHost),
		Port:         types.Int32Value(apiModel.Port),
		Username:     types.StringValue(apiModel.User),
		Password:     types.StringValue(apiModel.Password),
	}
}

type RedshiftSharedConfig struct {
	Endpoint          types.String `tfsdk:"endpoint"`
	Username          types.String `tfsdk:"username"`
	Password          types.String `tfsdk:"password"`
	PasswordWO        types.String `tfsdk:"password_wo"`
	PasswordWOVersion types.Int64  `tfsdk:"password_wo_version"`
}

func (r RedshiftSharedConfig) ToAPIModel() ConnectorConfig {
	return ConnectorConfig{
		Endpoint: r.Endpoint.ValueString(),
		Username: r.Username.ValueString(),
		Password: writeOnlyOr(r.PasswordWO, r.Password),
	}
}

func RedshiftSharedConfigFromAPIModel(apiModel ConnectorConfig) *RedshiftSharedConfig {
	return &RedshiftSharedConfig{
		Endpoint: types.StringValue(apiModel.Endpoint),
		Username: types.StringValue(apiModel.Username),
		Password: types.StringValue(apiModel.Password),
	}
}

type S3SharedConfig struct {
	AccessKeyID              types.String `tfsdk:"access_key_id"`
	SecretAccessKey          types.String `tfsdk:"secret_access_key"`
	SecretAccessKeyWO        types.String `tfsdk:"secret_access_key_wo"`
	SecretAccessKeyWOVersion types.Int64  `tfsdk:"secret_access_key_wo_version"`
	Region                   types.String `tfsdk:"region"`
	RoleARN                  types.String `tfsdk:"role_arn"`
	ExternalID               types.String `tfsdk:"external_id"`
}

func (s S3SharedConfig) ToAPIModel() ConnectorConfig {
	return ConnectorConfig{
		AWSAccessKeyID:     s.AccessKeyID.ValueString(),
		AWSSecretAccessKey: writeOnlyOr(s.SecretAccessKeyWO, s.SecretAccessKey),
		AWSRegion:          s.Region.ValueString(),
		AWSRoleARN:         s.RoleARN.ValueString(),
		AWSExternalID:      s.ExternalID.ValueString(),
	}
}

func S3SharedConfigFromAPIModel(apiModel ConnectorConfig) *S3SharedConfig {
	return &S3SharedConfig{
		AccessKeyID:     types.StringValue(apiModel.AWSAccessKeyID),
		SecretAccessKey: types.StringValue(apiModel.AWSSecretAccessKey),
		Region:          types.StringValue(apiModel.AWSRegion),
		RoleARN:         types.StringValue(apiModel.AWSRoleARN),
		ExternalID:      types.StringValue(apiModel.AWSExternalID),
	}
}

type SMBShareConfig struct {
	Path              types.String `tfsdk:"path"`
	Username          types.String `tfsdk:"username"`
	Password          types.String `tfsdk:"password"`
	PasswordWO        types.String `tfsdk:"password_wo"`
	PasswordWOVersion types.Int64  `tfsdk:"password_wo_version"`
	PrivateLinkUUID   types.String `tfsdk:"private_link_uuid"`
}

// ToAPIModel leaves out PrivateLinkUUID, which the API takes on the connector rather than in its sharedConfig.
func (s SMBShareConfig) ToAPIModel() ConnectorConfig {
	return ConnectorConfig{
		SMBPath:  s.Path.ValueString(),
		Username: s.Username.ValueString(),
		Password: writeOnlyOr(s.PasswordWO, s.Password),
	}
}

func SMBShareConfigFromAPIModel(apiModel ConnectorConfig, privateLinkUUID *uuid.UUID) *SMBShareConfig {
	return &SMBShareConfig{
		Path:            types.StringValue(apiModel.SMBPath),
		Username:        types.StringValue(apiModel.Username),
		Password:        types.StringValue(apiModel.Password),
		PrivateLinkUUID: optionalUUIDToStringValue(privateLinkUUID),
	}
}

type SnowflakeSharedConfig struct {
	AccountIdentifier   types.String `tfsdk:"account_identifier"`
	AccountURL          types.String `tfsdk:"account_url"`
	VirtualDWH          types.String `tfsdk:"virtual_dwh"`
	Username            types.String `tfsdk:"username"`
	Password            types.String `tfsdk:"password"`
	PasswordWO          types.String `tfsdk:"password_wo"`
	PasswordWOVersion   types.Int64  `tfsdk:"password_wo_version"`
	PrivateKey          types.String `tfsdk:"private_key"`
	PrivateKeyWO        types.String `tfsdk:"private_key_wo"`
	PrivateKeyWOVersion types.Int64  `tfsdk:"private_key_wo_version"`
}

func (s SnowflakeSharedConfig) ToAPIModel() ConnectorConfig {
	return ConnectorConfig{
		SnowflakeAccountIdentifier: s.AccountIdentifier.ValueString(),
		SnowflakeAccountURL:        s.AccountURL.ValueString(),
		SnowflakeVirtualDWH:        s.VirtualDWH.ValueString(),
		SnowflakePrivateKey:        writeOnlyOr(s.PrivateKeyWO, s.PrivateKey),
		Username:                   s.Username.ValueString(),
		Password:                   writeOnlyOr(s.PasswordWO, s.Password),
	}
}

func SnowflakeSharedConfigFromAPIModel(apiModel ConnectorConfig) *SnowflakeSharedConfig {
	return &SnowflakeSharedConfig{
		AccountIdentifier: types.StringValue(apiModel.SnowflakeAccountIdentifier),
		AccountURL:        types.StringValue(apiModel.SnowflakeAccountURL),
		VirtualDWH:        types.StringValue(apiModel.SnowflakeVirtualDWH),
		PrivateKey:        types.StringValue(apiModel.SnowflakePrivateKey),
		Username:          types.StringValue(apiModel.Username),
		Password:          types.StringValue(apiModel.Password),
	}
}

type DatabricksSharedConfig struct {
	Host                         types.String `tfsdk:"host"`
	HttpPath                     types.String `tfsdk:"http_path"`
	PersonalAccessToken          types.String `tfsdk:"personal_access_token"`
	PersonalAccessTokenWO        types.String `tfsdk:"personal_access_token_wo"`
	PersonalAccessTokenWOVersion types.Int64  `tfsdk:"personal_access_token_wo_version"`
	ClientID                     types.String `tfsdk:"client_id"`
	ClientSecret                 types.String `tfsdk:"client_secret"`
	ClientSecretWO               types.String `tfsdk:"client_secret_wo"`
	ClientSecretWOVersion        types.Int64  `tfsdk:"client_secret_wo_version"`
	Volume                       types.String `tfsdk:"volume"`
}

func (d DatabricksSharedConfig) ToAPIModel() ConnectorConfig {
	return ConnectorConfig{
		Host:                          d.Host.ValueString(),
		DatabricksHttpPath:            d.HttpPath.ValueString(),
		DatabricksPersonalAccessToken: writeOnlyOr(d.PersonalAccessTokenWO, d.PersonalAccessToken),
		DatabricksClientID:            d.ClientID.ValueString(),
		DatabricksClientSecret:        writeOnlyOr(d.ClientSecretWO, d.ClientSecret),
		DatabricksVolume:              d.Volume.ValueString(),
	}
}

func DatabricksSharedConfigFromAPIModel(apiModel ConnectorConfig) *DatabricksSharedConfig {
	return &DatabricksSharedConfig{
		Host:                types.StringValue(apiModel.Host),
		HttpPath:            types.StringValue(apiModel.DatabricksHttpPath),
		PersonalAccessToken: types.StringValue(apiModel.DatabricksPersonalAccessToken),
		ClientID:            types.StringValue(apiModel.DatabricksClientID),
		ClientSecret:        types.StringValue(apiModel.DatabricksClientSecret),
		Volume:              types.StringValue(apiModel.DatabricksVolume),
	}
}

type GCSSharedConfig struct {
	ProjectID                types.String `tfsdk:"project_id"`
	CredentialsData          types.String `tfsdk:"credentials_data"`
	CredentialsDataWO        types.String `tfsdk:"credentials_data_wo"`
	CredentialsDataWOVersion types.Int64  `tfsdk:"credentials_data_wo_version"`
}

func (g GCSSharedConfig) ToAPIModel() ConnectorConfig {
	return ConnectorConfig{
		GCPProjectID:       g.ProjectID.ValueString(),
		GCPCredentialsData: writeOnlyOr(g.CredentialsDataWO, g.CredentialsData),
	}
}

func GCSSharedConfigFromAPIModel(apiModel ConnectorConfig) *GCSSharedConfig {
	return &GCSSharedConfig{
		ProjectID:       types.StringValue(apiModel.GCPProjectID),
		CredentialsData: types.StringValue(apiModel.GCPCredentialsData),
	}
}

type IcebergSharedConfig struct {
	Provider types.String `tfsdk:"provider"`

	// S3 Tables fields:
	AwsAccessKeyID              types.String `tfsdk:"access_key_id"`
	AwsSecretAccessKey          types.String `tfsdk:"secret_access_key"`
	AwsSecretAccessKeyWO        types.String `tfsdk:"secret_access_key_wo"`
	AwsSecretAccessKeyWOVersion types.Int64  `tfsdk:"secret_access_key_wo_version"`
	BucketARN                   types.String `tfsdk:"bucket_arn"`
	Region                      types.String `tfsdk:"region"`

	// REST Catalog fields:
	URI                 types.String `tfsdk:"uri"`
	Token               types.String `tfsdk:"token"`
	TokenWO             types.String `tfsdk:"token_wo"`
	TokenWOVersion      types.Int64  `tfsdk:"token_wo_version"`
	Credential          types.String `tfsdk:"credential"`
	CredentialWO        types.String `tfsdk:"credential_wo"`
	CredentialWOVersion types.Int64  `tfsdk:"credential_wo_version"`
	AuthURI             types.String `tfsdk:"auth_uri"`
	Scope               types.String `tfsdk:"scope"`
	Warehouse           types.String `tfsdk:"warehouse"`
	Prefix              types.String `tfsdk:"prefix"`
}

func (i IcebergSharedConfig) ToAPIModel() ConnectorConfig {
	return ConnectorConfig{
		IcebergProvider:    i.Provider.ValueString(),
		AWSAccessKeyID:     i.AwsAccessKeyID.ValueString(),
		AWSSecretAccessKey: writeOnlyOr(i.AwsSecretAccessKeyWO, i.AwsSecretAccessKey),
		IcebergBucketARN:   i.BucketARN.ValueString(),
		IcebergRegion:      i.Region.ValueString(),
		IcebergURI:         i.URI.ValueString(),
		Token:              writeOnlyOr(i.TokenWO, i.Token),
		IcebergCredential:  writeOnlyOr(i.CredentialWO, i.Credential),
		IcebergAuthURI:     i.AuthURI.ValueString(),
		IcebergScope:       i.Scope.ValueString(),
		IcebergWarehouse:   i.Warehouse.ValueString(),
		IcebergPrefix:      i.Prefix.ValueString(),
	}
}

func IcebergSharedConfigFromAPIModel(apiModel ConnectorConfig) *IcebergSharedConfig {
	return &IcebergSharedConfig{
		Provider:           types.StringValue(apiModel.IcebergProvider),
		AwsAccessKeyID:     types.StringValue(apiModel.AWSAccessKeyID),
		AwsSecretAccessKey: types.StringValue(apiModel.AWSSecretAccessKey),
		BucketARN:          types.StringValue(apiModel.IcebergBucketARN),
		Region:             types.StringValue(apiModel.IcebergRegion),
		URI:                types.StringValue(apiModel.IcebergURI),
		Token:              types.StringValue(apiModel.Token),
		Credential:         types.StringValue(apiModel.IcebergCredential),
		AuthURI:            types.StringValue(apiModel.IcebergAuthURI),
		Scope:              types.StringValue(apiModel.IcebergScope),
		Warehouse:          types.StringValue(apiModel.IcebergWarehouse),
		Prefix:             types.StringValue(apiModel.IcebergPrefix),
	}
}

type KeyspacesSharedConfig struct {
	Host                        types.String `tfsdk:"host"`
	Port                        types.Int32  `tfsdk:"port"`
	Region                      types.String `tfsdk:"region"`
	AwsAccessKeyID              types.String `tfsdk:"access_key_id"`
	AwsSecretAccessKey          types.String `tfsdk:"secret_access_key"`
	AwsSecretAccessKeyWO        types.String `tfsdk:"secret_access_key_wo"`
	AwsSecretAccessKeyWOVersion types.Int64  `tfsdk:"secret_access_key_wo_version"`
	RoleARN                     types.String `tfsdk:"role_arn"`
	ExternalID                  types.String `tfsdk:"external_id"`
}

func (k KeyspacesSharedConfig) ToAPIModel() ConnectorConfig {
	return ConnectorConfig{
		Host:               k.Host.ValueString(),
		Port:               k.Port.ValueInt32(),
		AWSRegion:          k.Region.ValueString(),
		AWSAccessKeyID:     k.AwsAccessKeyID.ValueString(),
		AWSSecretAccessKey: writeOnlyOr(k.AwsSecretAccessKeyWO, k.AwsSecretAccessKey),
		AWSRoleARN:         k.RoleARN.ValueString(),
		AWSExternalID:      k.ExternalID.ValueString(),
	}
}

func KeyspacesSharedConfigFromAPIModel(apiModel ConnectorConfig) *KeyspacesSharedConfig {
	return &KeyspacesSharedConfig{
		Host:               types.StringValue(apiModel.Host),
		Port:               types.Int32Value(apiModel.Port),
		Region:             types.StringValue(apiModel.AWSRegion),
		AwsAccessKeyID:     types.StringValue(apiModel.AWSAccessKeyID),
		AwsSecretAccessKey: types.StringValue(apiModel.AWSSecretAccessKey),
		RoleARN:            types.StringValue(apiModel.AWSRoleARN),
		ExternalID:         types.StringValue(apiModel.AWSExternalID),
	}
}

type MotherDuckSharedConfig struct {
	Token          types.String `tfsdk:"token"`
	TokenWO        types.String `tfsdk:"token_wo"`
	TokenWOVersion types.Int64  `tfsdk:"token_wo_version"`
}

func (m MotherDuckSharedConfig) ToAPIModel() ConnectorConfig {
	return ConnectorConfig{Token: writeOnlyOr(m.TokenWO, m.Token)}
}

func MotherDuckSharedConfigFromAPIModel(apiModel ConnectorConfig) *MotherDuckSharedConfig {
	return &MotherDuckSharedConfig{Token: types.StringValue(apiModel.Token)}
}

// PlanetScaleSharedConfig leaves out the TLS mode, which the API always sets to required for PlanetScale.
type PlanetScaleSharedConfig struct {
	Host              types.String `tfsdk:"host"`
	Port              types.Int32  `tfsdk:"port"`
	Username          types.String `tfsdk:"username"`
	Password          types.String `tfsdk:"password"`
	PasswordWO        types.String `tfsdk:"password_wo"`
	PasswordWOVersion types.Int64  `tfsdk:"password_wo_version"`
}

func (p PlanetScaleSharedConfig) ToAPIModel() ConnectorConfig {
	return ConnectorConfig{
		Host:     p.Host.ValueString(),
		Port:     p.Port.ValueInt32(),
		User:     p.Username.ValueString(),
		Password: writeOnlyOr(p.PasswordWO, p.Password),
	}
}

func PlanetScaleSharedConfigFromAPIModel(apiModel ConnectorConfig) *PlanetScaleSharedConfig {
	return &PlanetScaleSharedConfig{
		Host:     types.StringValue(apiModel.Host),
		Port:     types.Int32Value(apiModel.Port),
		Username: types.StringValue(apiModel.User),
		Password: types.StringValue(apiModel.Password),
	}
}

type KafkaSharedConfig struct {
	BootstrapServers   types.String `tfsdk:"bootstrap_servers"`
	TopicPrefix        types.String `tfsdk:"topic_prefix"`
	SASLMechanism      types.String `tfsdk:"sasl_mechanism"`
	Username           types.String `tfsdk:"username"`
	Password           types.String `tfsdk:"password"`
	PasswordWO         types.String `tfsdk:"password_wo"`
	PasswordWOVersion  types.Int64  `tfsdk:"password_wo_version"`
	RoleARN            types.String `tfsdk:"role_arn"`
	ExternalID         types.String `tfsdk:"external_id"`
	DisableTLS         types.Bool   `tfsdk:"disable_tls"`
	CACert             types.String `tfsdk:"ca_cert"`
	ClientCert         types.String `tfsdk:"client_cert"`
	ClientKey          types.String `tfsdk:"client_key"`
	ClientKeyWO        types.String `tfsdk:"client_key_wo"`
	ClientKeyWOVersion types.Int64  `tfsdk:"client_key_wo_version"`
	CreateTopics       types.Bool   `tfsdk:"create_topics"`
}

func (k KafkaSharedConfig) ToAPIModel() ConnectorConfig {
	return ConnectorConfig{
		KafkaBootstrapServers: k.BootstrapServers.ValueString(),
		KafkaTopicPrefix:      k.TopicPrefix.ValueString(),
		KafkaSASLMechanism:    k.SASLMechanism.ValueString(),
		Username:              k.Username.ValueString(),
		Password:              writeOnlyOr(k.PasswordWO, k.Password),
		AWSRoleARN:            k.RoleARN.ValueString(),
		AWSExternalID:         k.ExternalID.ValueString(),
		DisableTLS:            k.DisableTLS.ValueBool(),
		CACert:                k.CACert.ValueString(),
		ClientCert:            k.ClientCert.ValueString(),
		ClientKey:             writeOnlyOr(k.ClientKeyWO, k.ClientKey),
		KafkaCreateTopics:     k.CreateTopics.ValueBool(),
	}
}

func KafkaSharedConfigFromAPIModel(apiModel ConnectorConfig) *KafkaSharedConfig {
	return &KafkaSharedConfig{
		BootstrapServers: types.StringValue(apiModel.KafkaBootstrapServers),
		TopicPrefix:      types.StringValue(apiModel.KafkaTopicPrefix),
		SASLMechanism:    types.StringValue(apiModel.KafkaSASLMechanism),
		Username:         types.StringValue(apiModel.Username),
		Password:         types.StringValue(apiModel.Password),
		RoleARN:          types.StringValue(apiModel.AWSRoleARN),
		ExternalID:       types.StringValue(apiModel.AWSExternalID),
		DisableTLS:       types.BoolValue(apiModel.DisableTLS),
		CACert:           types.StringValue(apiModel.CACert),
		ClientCert:       types.StringValue(apiModel.ClientCert),
		ClientKey:        types.StringValue(apiModel.ClientKey),
		CreateTopics:     types.BoolValue(apiModel.KafkaCreateTopics),
	}
}

type RedisSharedConfig struct {
	Host              types.String `tfsdk:"host"`
	Port              types.Int32  `tfsdk:"port"`
	Username          types.String `tfsdk:"username"`
	Password          types.String `tfsdk:"password"`
	PasswordWO        types.String `tfsdk:"password_wo"`
	PasswordWOVersion types.Int64  `tfsdk:"password_wo_version"`
	Database          types.Int32  `tfsdk:"database"`
	TLS               types.Bool   `tfsdk:"tls"`
	ClusterMode       types.Bool   `tfsdk:"cluster_mode"`
	MaxStreamLength   types.Int64  `tfsdk:"max_stream_length"`
}

func (r RedisSharedConfig) ToAPIModel() ConnectorConfig {
	return ConnectorConfig{
		Host:                 r.Host.ValueString(),
		Port:                 r.Port.ValueInt32(),
		Username:             r.Username.ValueString(),
		Password:             writeOnlyOr(r.PasswordWO, r.Password),
		RedisDatabase:        redisDatabase(r.Database.ValueInt32()),
		RedisTLS:             r.TLS.ValueBool(),
		RedisClusterMode:     r.ClusterMode.ValueBool(),
		RedisMaxStreamLength: r.MaxStreamLength.ValueInt64(),
	}
}

func RedisSharedConfigFromAPIModel(apiModel ConnectorConfig) *RedisSharedConfig {
	return &RedisSharedConfig{
		Host:            types.StringValue(apiModel.Host),
		Port:            types.Int32Value(apiModel.Port),
		Username:        types.StringValue(apiModel.Username),
		Password:        types.StringValue(apiModel.Password),
		Database:        types.Int32Value(int32(apiModel.RedisDatabase)),
		TLS:             types.BoolValue(apiModel.RedisTLS),
		ClusterMode:     types.BoolValue(apiModel.RedisClusterMode),
		MaxStreamLength: types.Int64Value(apiModel.RedisMaxStreamLength),
	}
}

type KinesisSharedConfig struct {
	Region       types.String `tfsdk:"region"`
	RoleARN      types.String `tfsdk:"role_arn"`
	ExternalID   types.String `tfsdk:"external_id"`
	StreamName   types.String `tfsdk:"stream_name"`
	StreamPrefix types.String `tfsdk:"stream_prefix"`
}

func (k KinesisSharedConfig) ToAPIModel() ConnectorConfig {
	return ConnectorConfig{
		AWSRegion:           k.Region.ValueString(),
		AWSRoleARN:          k.RoleARN.ValueString(),
		AWSExternalID:       k.ExternalID.ValueString(),
		KinesisStreamName:   k.StreamName.ValueString(),
		KinesisStreamPrefix: k.StreamPrefix.ValueString(),
	}
}

func KinesisSharedConfigFromAPIModel(apiModel ConnectorConfig) *KinesisSharedConfig {
	return &KinesisSharedConfig{
		Region:       types.StringValue(apiModel.AWSRegion),
		RoleARN:      types.StringValue(apiModel.AWSRoleARN),
		ExternalID:   types.StringValue(apiModel.AWSExternalID),
		StreamName:   types.StringValue(apiModel.KinesisStreamName),
		StreamPrefix: types.StringValue(apiModel.KinesisStreamPrefix),
	}
}

type VeloDBSharedConfig struct {
	Host              types.String `tfsdk:"host"`
	QueryPort         types.Int32  `tfsdk:"query_port"`
	StreamLoadPort    types.Int32  `tfsdk:"stream_load_port"`
	Username          types.String `tfsdk:"username"`
	Password          types.String `tfsdk:"password"`
	PasswordWO        types.String `tfsdk:"password_wo"`
	PasswordWOVersion types.Int64  `tfsdk:"password_wo_version"`
	DisableTLS        types.Bool   `tfsdk:"disable_tls"`
}

func (v VeloDBSharedConfig) ToAPIModel() ConnectorConfig {
	return ConnectorConfig{
		Host:                 v.Host.ValueString(),
		VeloDBQueryPort:      v.QueryPort.ValueInt32(),
		VeloDBStreamLoadPort: v.StreamLoadPort.ValueInt32(),
		Username:             v.Username.ValueString(),
		Password:             writeOnlyOr(v.PasswordWO, v.Password),
		DisableTLS:           v.DisableTLS.ValueBool(),
	}
}

func VeloDBSharedConfigFromAPIModel(apiModel ConnectorConfig) *VeloDBSharedConfig {
	return &VeloDBSharedConfig{
		Host:           types.StringValue(apiModel.Host),
		QueryPort:      types.Int32Value(apiModel.VeloDBQueryPort),
		StreamLoadPort: types.Int32Value(apiModel.VeloDBStreamLoadPort),
		Username:       types.StringValue(apiModel.Username),
		Password:       types.StringValue(apiModel.Password),
		DisableTLS:     types.BoolValue(apiModel.DisableTLS),
	}
}

type DocumentDBSharedConfig struct {
	Host              types.String `tfsdk:"host"`
	Port              types.Int32  `tfsdk:"port"`
	Username          types.String `tfsdk:"username"`
	Password          types.String `tfsdk:"password"`
	PasswordWO        types.String `tfsdk:"password_wo"`
	PasswordWOVersion types.Int64  `tfsdk:"password_wo_version"`
	DisableSSL        types.Bool   `tfsdk:"disable_ssl"`
}

func (d DocumentDBSharedConfig) ToAPIModel() ConnectorConfig {
	return ConnectorConfig{
		Host:                 d.Host.ValueString(),
		Port:                 d.Port.ValueInt32(),
		User:                 d.Username.ValueString(),
		Password:             writeOnlyOr(d.PasswordWO, d.Password),
		DocumentDBDisableSSL: d.DisableSSL.ValueBool(),
	}
}

func DocumentDBSharedConfigFromAPIModel(apiModel ConnectorConfig) *DocumentDBSharedConfig {
	return &DocumentDBSharedConfig{
		Host:       types.StringValue(apiModel.Host),
		Port:       types.Int32Value(apiModel.Port),
		Username:   types.StringValue(apiModel.User),
		Password:   types.StringValue(apiModel.Password),
		DisableSSL: types.BoolValue(apiModel.DocumentDBDisableSSL),
	}
}

type ClickHouseSharedConfig struct {
	Addresses         types.List   `tfsdk:"addresses"`
	Username          types.String `tfsdk:"username"`
	Password          types.String `tfsdk:"password"`
	PasswordWO        types.String `tfsdk:"password_wo"`
	PasswordWOVersion types.Int64  `tfsdk:"password_wo_version"`
	IsInsecure        types.Bool   `tfsdk:"is_insecure"`
}

func (c ClickHouseSharedConfig) ToAPIModel() ConnectorConfig {
	// An unknown list has no elements; ToAPIModel only sends planned values, which are known.
	addresses := make([]string, 0, len(c.Addresses.Elements()))
	for _, address := range c.Addresses.Elements() {
		if s, ok := address.(types.String); ok {
			addresses = append(addresses, s.ValueString())
		}
	}
	return ConnectorConfig{
		ClickHouseAddresses:  addresses,
		Username:             c.Username.ValueString(),
		Password:             writeOnlyOr(c.PasswordWO, c.Password),
		ClickHouseIsInsecure: c.IsInsecure.ValueBool(),
	}
}

func ClickHouseSharedConfigFromAPIModel(apiModel ConnectorConfig) *ClickHouseSharedConfig {
	addresses := make([]attr.Value, 0, len(apiModel.ClickHouseAddresses))
	for _, address := range apiModel.ClickHouseAddresses {
		addresses = append(addresses, types.StringValue(address))
	}
	return &ClickHouseSharedConfig{
		Addresses:  types.ListValueMust(types.StringType, addresses),
		Username:   types.StringValue(apiModel.Username),
		Password:   types.StringValue(apiModel.Password),
		IsInsecure: types.BoolValue(apiModel.ClickHouseIsInsecure),
	}
}
