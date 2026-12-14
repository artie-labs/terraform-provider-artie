package provider

import (
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-provider-artie/internal/provider/tfmodels"
)

func TestValidateKafkaConfig(t *testing.T) {
	kafkaConfig := func(mechanism, username, password, clientCert, clientKey string) tfmodels.KafkaSharedConfig {
		return tfmodels.KafkaSharedConfig{
			SASLMechanism: types.StringValue(mechanism),
			Username:      types.StringValue(username),
			Password:      types.StringValue(password),
			ClientCert:    types.StringValue(clientCert),
			ClientKey:     types.StringValue(clientKey),
		}
	}
	{
		// SCRAM with a username and password
		assert.False(t, validateKafkaConfig(kafkaConfig("SCRAM-SHA-512", "artie", "secret", "", "")).HasError())
	}
	{
		// No SASL and no credentials
		assert.False(t, validateKafkaConfig(kafkaConfig("", "", "", "", "")).HasError())
	}
	{
		// A password without a mechanism would be dropped by the API
		assert.True(t, validateKafkaConfig(kafkaConfig("", "", "secret", "", "")).HasError())
	}
	{
		// A username without a mechanism is rejected by the API
		assert.True(t, validateKafkaConfig(kafkaConfig("", "artie", "", "", "")).HasError())
	}
	{
		// AWS-MSK-IAM doesn't use a username or password, so the API drops them
		assert.True(t, validateKafkaConfig(kafkaConfig("AWS-MSK-IAM", "artie", "secret", "", "")).HasError())
	}
	{
		// A client key without a client cert would be dropped by the API
		assert.True(t, validateKafkaConfig(kafkaConfig("", "", "", "", "key")).HasError())
	}
	{
		// Mutual TLS
		assert.False(t, validateKafkaConfig(kafkaConfig("", "", "", "cert", "key")).HasError())
	}
	{
		// An unknown mechanism, e.g. from another resource, is checked once it's known
		config := kafkaConfig("", "artie", "secret", "", "")
		config.SASLMechanism = types.StringUnknown()
		assert.False(t, validateKafkaConfig(config).HasError())
	}
}

func TestConnectorValidateConfigUnknownClickHouseAddresses(t *testing.T) {
	ctx := t.Context()
	r := &ConnectorResource{}
	var schemaResp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)

	// tfsdk.Config has no setter, so build its value as a State.
	state := tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)}
	require.False(t, state.SetAttribute(ctx, path.Root("type"), types.StringValue("clickhouse")).HasError())
	// addresses comes from another resource's output, so it's unknown until apply
	require.False(t, state.SetAttribute(ctx, path.Root("clickhouse_config").AtName("addresses"), types.ListUnknown(types.StringType)).HasError())

	req := resource.ValidateConfigRequest{Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: state.Raw}}
	var resp resource.ValidateConfigResponse
	r.ValidateConfig(ctx, req, &resp)
	assert.False(t, resp.Diagnostics.HasError(), resp.Diagnostics)
}

// connectorConfig builds a connector config from the resource schema with the given attributes set; everything else is
// null. A name like "oracle_config.password" sets a nested attribute.
func connectorConfig(t *testing.T, attributes map[string]attr.Value) tfsdk.Config {
	ctx := t.Context()
	var schemaResp resource.SchemaResponse
	(&ConnectorResource{}).Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	// tfsdk.Config has no setter, so build its value as a State.
	state := tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)}
	for name, value := range attributes {
		parts := strings.Split(name, ".")
		attributePath := path.Root(parts[0])
		for _, part := range parts[1:] {
			attributePath = attributePath.AtName(part)
		}
		require.False(t, state.SetAttribute(ctx, attributePath, value).HasError(), name)
	}
	return tfsdk.Config{Schema: schemaResp.Schema, Raw: state.Raw}
}

func validateConnectorConfig(t *testing.T, attributes map[string]attr.Value) diag.Diagnostics {
	var resp resource.ValidateConfigResponse
	(&ConnectorResource{}).ValidateConfig(t.Context(), resource.ValidateConfigRequest{Config: connectorConfig(t, attributes)}, &resp)
	return resp.Diagnostics
}

var smbShareConfigAttrTypes = map[string]attr.Type{"path": types.StringType, "username": types.StringType, "password": types.StringType, "password_wo": types.StringType, "password_wo_version": types.Int64Type, "private_link_uuid": types.StringType}

func smbShareConfigValue(privateLinkUUID types.String) types.Object {
	return types.ObjectValueMust(smbShareConfigAttrTypes, map[string]attr.Value{
		"path":                types.StringValue(`\\share.example.com\data`),
		"username":            types.StringValue("artie"),
		"password":            types.StringValue("secret"),
		"password_wo":         types.StringNull(),
		"password_wo_version": types.Int64Null(),
		"private_link_uuid":   privateLinkUUID,
	})
}

var mongoDBConfig = types.ObjectValueMust(
	map[string]attr.Type{"host": types.StringType, "username": types.StringType, "password": types.StringType, "password_wo": types.StringType, "password_wo_version": types.Int64Type},
	map[string]attr.Value{"host": types.StringValue("mongodb+srv://cluster.example.com"), "username": types.StringValue("artie"), "password": types.StringValue("secret"), "password_wo": types.StringNull(), "password_wo_version": types.Int64Null()},
)

func TestConnectorValidateConfigPrivateLinks(t *testing.T) {
	const linkA = "11111111-1111-1111-1111-111111111111"
	const linkB = "22222222-2222-2222-2222-222222222222"
	{
		// mongodb rejects a PrivateLink: the API would replace the connection string with the link's DNS entry
		diags := validateConnectorConfig(t, map[string]attr.Value{
			"type":                       types.StringValue("mongodb"),
			"mongodb_config":             mongoDBConfig,
			"private_link_uuid":          types.StringValue(linkA),
			"snapshot_private_link_uuid": types.StringValue(linkB),
		})
		assert.Equal(t, 2, diags.ErrorsCount(), diags)
	}
	{
		// mongodb with the link removed or left out is fine
		diags := validateConnectorConfig(t, map[string]attr.Value{"type": types.StringValue("mongodb"), "mongodb_config": mongoDBConfig, "private_link_uuid": types.StringValue("")})
		assert.False(t, diags.HasError(), diags)
	}
	{
		// smb_share: different top-level and block links conflict
		diags := validateConnectorConfig(t, map[string]attr.Value{
			"type":              types.StringValue("smb_share"),
			"private_link_uuid": types.StringValue(linkA),
			"smb_share_config":  smbShareConfigValue(types.StringValue(linkB)),
		})
		assert.True(t, diags.HasError(), diags)
	}
	{
		// smb_share: an explicit "" at the top level conflicts with a block link
		diags := validateConnectorConfig(t, map[string]attr.Value{
			"type":              types.StringValue("smb_share"),
			"private_link_uuid": types.StringValue(""),
			"smb_share_config":  smbShareConfigValue(types.StringValue(linkB)),
		})
		assert.True(t, diags.HasError(), diags)
	}
	{
		// smb_share: the block link alone is fine
		diags := validateConnectorConfig(t, map[string]attr.Value{
			"type":             types.StringValue("smb_share"),
			"smb_share_config": smbShareConfigValue(types.StringValue(linkB)),
		})
		assert.False(t, diags.HasError(), diags)
	}
}

func TestSMBSharePrivateLinkPlanModifier(t *testing.T) {
	const link = "11111111-1111-1111-1111-111111111111"
	plan := func(attributes map[string]attr.Value, configValue types.String) (types.String, diag.Diagnostics) {
		req := planmodifier.StringRequest{Config: connectorConfig(t, attributes), ConfigValue: configValue, PlanValue: types.StringUnknown()}
		resp := &planmodifier.StringResponse{PlanValue: req.PlanValue}
		smbSharePrivateLinkPlanModifier{}.PlanModifyString(t.Context(), req, resp)
		return resp.PlanValue, resp.Diagnostics
	}
	{
		// another type with no smb_share_config: reading through the null block works and the plan is unchanged
		value, diags := plan(map[string]attr.Value{"type": types.StringValue("postgresql")}, types.StringNull())
		assert.False(t, diags.HasError(), diags)
		assert.True(t, value.IsUnknown())
	}
	{
		// smb_share leaving the top-level value out follows the block
		value, diags := plan(map[string]attr.Value{"type": types.StringValue("smb_share"), "smb_share_config": smbShareConfigValue(types.StringValue(link))}, types.StringNull())
		assert.False(t, diags.HasError(), diags)
		assert.Equal(t, types.StringValue(link), value)
	}
	{
		// smb_share with an unknown block plans unknown
		unknownBlock := types.ObjectUnknown(smbShareConfigAttrTypes)
		value, diags := plan(map[string]attr.Value{"type": types.StringValue("smb_share"), "smb_share_config": unknownBlock}, types.StringNull())
		assert.False(t, diags.HasError(), diags)
		assert.True(t, value.IsUnknown())
	}
	{
		// smb_share setting the top-level value keeps the planned value
		value, diags := plan(map[string]attr.Value{"type": types.StringValue("smb_share"), "smb_share_config": smbShareConfigValue(types.StringValue(link))}, types.StringValue(link))
		assert.False(t, diags.HasError(), diags)
		assert.True(t, value.IsUnknown())
	}
}

func TestConnectorValidateConfigSSHTunnelAndPrivateLink(t *testing.T) {
	const link = "11111111-1111-1111-1111-111111111111"
	const tunnel = "33333333-3333-3333-3333-333333333333"
	conflicts := func(diags diag.Diagnostics) []string {
		var paths []string
		for _, d := range diags.Errors() {
			withPath, ok := d.(diag.DiagnosticWithPath)
			if !ok {
				continue
			}
			if d.Summary() == "Conflicting connection settings" {
				paths = append(paths, withPath.Path().String())
			}
		}
		return paths
	}
	{
		// A tunnel and a link together: rejected, since the API refuses the pair
		diags := validateConnectorConfig(t, map[string]attr.Value{
			"type":                       types.StringValue("postgresql"),
			"ssh_tunnel_uuid":            types.StringValue(tunnel),
			"snapshot_private_link_uuid": types.StringValue(link),
		})
		assert.Equal(t, []string{"snapshot_private_link_uuid"}, conflicts(diags))
	}
	{
		// A tunnel with a link in the SMB share block: rejected too
		diags := validateConnectorConfig(t, map[string]attr.Value{
			"type":             types.StringValue("smb_share"),
			"ssh_tunnel_uuid":  types.StringValue(tunnel),
			"smb_share_config": smbShareConfigValue(types.StringValue(link)),
		})
		assert.Equal(t, []string{"smb_share_config.private_link_uuid"}, conflicts(diags))
	}
	{
		// A tunnel with the link removed: fine
		diags := validateConnectorConfig(t, map[string]attr.Value{
			"type":              types.StringValue("postgresql"),
			"ssh_tunnel_uuid":   types.StringValue(tunnel),
			"private_link_uuid": types.StringValue(""),
		})
		assert.Empty(t, conflicts(diags))
	}
}

func TestPrivateLinkSSHTunnelPlan(t *testing.T) {
	const tunnel = "33333333-3333-3333-3333-333333333333"
	{
		// Switching to a PrivateLink (top level or in the SMB share block): a tunnel left out of the config is removed
		assert.Equal(t, types.StringValue(""), privateLinkSSHTunnelPlan([]privateLinkAttribute{{path.Root("private_link_uuid"), types.StringValue("11111111-1111-1111-1111-111111111111")}}, types.StringValue(tunnel)))
		assert.Equal(t, types.StringValue(""), privateLinkSSHTunnelPlan([]privateLinkAttribute{{path.Root("smb_share_config").AtName("private_link_uuid"), types.StringValue("11111111-1111-1111-1111-111111111111")}}, types.StringValue(tunnel)))
	}
	{
		// A link only known at apply: unknown
		assert.True(t, privateLinkSSHTunnelPlan([]privateLinkAttribute{{path.Root("private_link_uuid"), types.StringUnknown()}}, types.StringValue(tunnel)).IsUnknown())
	}
	{
		// No link (left out or removed): the tunnel from state is kept
		assert.Equal(t, types.StringValue(tunnel), privateLinkSSHTunnelPlan([]privateLinkAttribute{{path.Root("private_link_uuid"), types.StringNull()}, {path.Root("snapshot_private_link_uuid"), types.StringValue("")}}, types.StringValue(tunnel)))
	}
}

func TestSSHTunnelPrivateLinkPlan(t *testing.T) {
	const link = "11111111-1111-1111-1111-111111111111"
	{
		// Switching to an SSH tunnel: a link left out of the config is removed, the way main always sent null
		assert.Equal(t, types.StringValue(""), sshTunnelPrivateLinkPlan(types.StringValue("33333333-3333-3333-3333-333333333333"), types.StringValue(link)))
	}
	{
		// Tunnel only known at apply: unknown
		assert.True(t, sshTunnelPrivateLinkPlan(types.StringUnknown(), types.StringValue(link)).IsUnknown())
	}
	{
		// No tunnel (left out or removed): the link from state is kept
		assert.Equal(t, types.StringValue(link), sshTunnelPrivateLinkPlan(types.StringNull(), types.StringValue(link)))
		assert.Equal(t, types.StringValue(link), sshTunnelPrivateLinkPlan(types.StringValue(""), types.StringValue(link)))
	}
}

// validateConnectorThroughServer runs the provider server's config validation, which unlike [validateConnectorConfig]
// includes attribute validators.
func validateConnectorThroughServer(t *testing.T, attributes map[string]attr.Value, writeOnlyAllowed bool) []*tfprotov6.Diagnostic {
	server := providerserver.NewProtocol6(New("test")())()
	raw := connectorConfig(t, attributes).Raw
	config, err := tfprotov6.NewDynamicValue(raw.Type(), raw)
	require.NoError(t, err)
	resp, err := server.ValidateResourceConfig(t.Context(), &tfprotov6.ValidateResourceConfigRequest{
		TypeName:           "artie_connector",
		Config:             &config,
		ClientCapabilities: &tfprotov6.ValidateResourceConfigClientCapabilities{WriteOnlyAttributesAllowed: writeOnlyAllowed},
	})
	require.NoError(t, err)
	return resp.Diagnostics
}

func TestConnectorValidateConfigWriteOnlySecrets(t *testing.T) {
	oracle := func(password, passwordWO types.String) map[string]attr.Value {
		return map[string]attr.Value{
			"type":                      types.StringValue("oracle"),
			"oracle_config.host":        types.StringValue("oracle.example.com"),
			"oracle_config.port":        types.Int32Value(1521),
			"oracle_config.username":    types.StringValue("artie"),
			"oracle_config.password":    password,
			"oracle_config.password_wo": passwordWO,
		}
	}
	{
		// A config from before write-only secrets still validates
		assert.Empty(t, validateConnectorThroughServer(t, oracle(types.StringValue("secret"), types.StringNull()), true))
	}
	{
		// password_wo alone validates
		assert.Empty(t, validateConnectorThroughServer(t, oracle(types.StringNull(), types.StringValue("secret")), true))
	}
	{
		// Both is an error
		assert.NotEmpty(t, validateConnectorThroughServer(t, oracle(types.StringValue("secret"), types.StringValue("secret")), true))
	}
	{
		// Neither is an error, as when password was required
		assert.NotEmpty(t, validateConnectorThroughServer(t, oracle(types.StringNull(), types.StringNull()), true))
	}
	{
		// An empty write-only secret is an error
		assert.NotEmpty(t, validateConnectorThroughServer(t, oracle(types.StringNull(), types.StringValue("")), true))
	}
	{
		// Terraform before 1.11 can't send write-only values
		assert.NotEmpty(t, validateConnectorThroughServer(t, oracle(types.StringNull(), types.StringValue("secret")), false))
	}
	{
		// A version left behind after moving back to password is an error, so the change shows in the plan
		config := oracle(types.StringValue("secret"), types.StringNull())
		config["oracle_config.password_wo_version"] = types.Int64Value(1)
		assert.NotEmpty(t, validateConnectorThroughServer(t, config, true))
	}
	{
		config := oracle(types.StringNull(), types.StringValue("secret"))
		config["oracle_config.password_wo_version"] = types.Int64Value(1)
		assert.Empty(t, validateConnectorThroughServer(t, config, true))
	}
}

func TestConnectorSchemaWriteOnlySecrets(t *testing.T) {
	var schemaResp resource.SchemaResponse
	(&ConnectorResource{}).Schema(t.Context(), resource.SchemaRequest{}, &schemaResp)
	for blockName, block := range schemaResp.Schema.Attributes {
		nested, ok := block.(schema.SingleNestedAttribute)
		if !ok {
			continue
		}
		for name, attribute := range nested.Attributes {
			if !attribute.IsSensitive() {
				continue
			}
			if strings.HasSuffix(name, "_wo") {
				assert.True(t, attribute.IsWriteOnly(), "%s.%s", blockName, name)
				continue
			}
			// Every secret has a write-only alternative
			assert.Contains(t, nested.Attributes, name+"_wo", blockName)
			assert.Contains(t, nested.Attributes, name+"_wo_version", blockName)
		}
	}
}

func TestConnectorValidateConfigWriteOnlyAuthChecks(t *testing.T) {
	{
		// Snowflake and Databricks auth checks count write-only secrets
		snowflake := map[string]attr.Value{
			"type":                                types.StringValue("snowflake"),
			"snowflake_config.account_identifier": types.StringValue("acme"),
			"snowflake_config.virtual_dwh":        types.StringValue("wh"),
			"snowflake_config.username":           types.StringValue("artie"),
			"snowflake_config.private_key_wo":     types.StringValue("key"),
		}
		assert.Empty(t, validateConnectorThroughServer(t, snowflake, true))
		databricks := map[string]attr.Value{
			"type":                               types.StringValue("databricks"),
			"databricks_config.host":             types.StringValue("h"),
			"databricks_config.http_path":        types.StringValue("p"),
			"databricks_config.volume":           types.StringValue("v"),
			"databricks_config.client_id":        types.StringValue("id"),
			"databricks_config.client_secret_wo": types.StringValue("secret"),
		}
		assert.Empty(t, validateConnectorThroughServer(t, databricks, true))
	}
	{
		// An optional secret's version left behind after removing its write-only secret is an error
		kafka := map[string]attr.Value{
			"type":                             types.StringValue("kafka"),
			"kafka_config.bootstrap_servers":   types.StringValue("b:9092"),
			"kafka_config.topic_prefix":        types.StringValue("artie"),
			"kafka_config.sasl_mechanism":      types.StringValue("SCRAM-SHA-512"),
			"kafka_config.username":            types.StringValue("artie"),
			"kafka_config.password_wo_version": types.Int64Value(1),
		}
		assert.NotEmpty(t, validateConnectorThroughServer(t, kafka, true))
		kafka["kafka_config.password_wo"] = types.StringValue("secret")
		assert.Empty(t, validateConnectorThroughServer(t, kafka, true))
	}
}

func TestConnectorValidateConfigWriteOnlyOptionalSecret(t *testing.T) {
	clickHouse := func(password, passwordWO types.String) map[string]attr.Value {
		return map[string]attr.Value{
			"type":                          types.StringValue("clickhouse"),
			"clickhouse_config.addresses":   types.ListValueMust(types.StringType, []attr.Value{types.StringValue("ch.example.com:9440")}),
			"clickhouse_config.password":    password,
			"clickhouse_config.password_wo": passwordWO,
		}
	}
	{
		// A config from before write-only secrets still validates
		assert.Empty(t, validateConnectorThroughServer(t, clickHouse(types.StringValue("secret"), types.StringNull()), true))
	}
	{
		// password_wo alone validates
		assert.Empty(t, validateConnectorThroughServer(t, clickHouse(types.StringNull(), types.StringValue("secret")), true))
	}
	{
		// The password stays optional, so neither validates
		assert.Empty(t, validateConnectorThroughServer(t, clickHouse(types.StringNull(), types.StringNull()), true))
	}
	{
		// Both is an error
		assert.NotEmpty(t, validateConnectorThroughServer(t, clickHouse(types.StringValue("secret"), types.StringValue("secret")), true))
	}
	{
		// A version left behind after removing password_wo is an error, so the removal shows in the plan
		config := clickHouse(types.StringNull(), types.StringNull())
		config["clickhouse_config.password_wo_version"] = types.Int64Value(1)
		assert.NotEmpty(t, validateConnectorThroughServer(t, config, true))
	}
}

func TestConnectorValidateConfigWriteOnlyIceberg(t *testing.T) {
	s3Tables := func(secret, secretWO types.String) map[string]attr.Value {
		return map[string]attr.Value{
			"type":                                types.StringValue("iceberg"),
			"iceberg_config.provider":             types.StringValue("s3tables"),
			"iceberg_config.access_key_id":        types.StringValue("AKIA"),
			"iceberg_config.secret_access_key":    secret,
			"iceberg_config.secret_access_key_wo": secretWO,
			"iceberg_config.bucket_arn":           types.StringValue("arn:aws:s3tables:us-east-1:123456789012:bucket/b"),
			"iceberg_config.region":               types.StringValue("us-east-1"),
		}
	}
	rest := func(attributes map[string]attr.Value) map[string]attr.Value {
		config := map[string]attr.Value{
			"type":                     types.StringValue("iceberg"),
			"iceberg_config.provider":  types.StringValue("rest"),
			"iceberg_config.uri":       types.StringValue("https://catalog.example.com"),
			"iceberg_config.warehouse": types.StringValue("wh"),
		}
		for name, value := range attributes {
			config[name] = value
		}
		return config
	}
	{
		// S3 Tables: the secret key or its write-only alternative is required
		assert.Empty(t, validateConnectorThroughServer(t, s3Tables(types.StringValue("secret"), types.StringNull()), true))
		assert.Empty(t, validateConnectorThroughServer(t, s3Tables(types.StringNull(), types.StringValue("secret")), true))
		assert.NotEmpty(t, validateConnectorThroughServer(t, s3Tables(types.StringNull(), types.StringNull()), true))
		assert.NotEmpty(t, validateConnectorThroughServer(t, s3Tables(types.StringValue("secret"), types.StringValue("secret")), true))
	}
	{
		// REST: token_wo counts as a token
		assert.Empty(t, validateConnectorThroughServer(t, rest(map[string]attr.Value{"iceberg_config.token_wo": types.StringValue("t")}), true))
	}
	{
		// REST: neither a token nor a credential is an error
		assert.NotEmpty(t, validateConnectorThroughServer(t, rest(nil), true))
	}
	{
		// REST: credential_wo counts as a credential, so it needs auth_uri without a token
		assert.NotEmpty(t, validateConnectorThroughServer(t, rest(map[string]attr.Value{"iceberg_config.credential_wo": types.StringValue("c")}), true))
		assert.Empty(t, validateConnectorThroughServer(t, rest(map[string]attr.Value{
			"iceberg_config.credential_wo": types.StringValue("c"),
			"iceberg_config.auth_uri":      types.StringValue("https://auth.example.com"),
		}), true))
	}
}

func TestConnectorValidateConfigWriteOnlyMotherDuckAndRedis(t *testing.T) {
	motherDuck := func(token, tokenWO types.String) map[string]attr.Value {
		return map[string]attr.Value{
			"type":                       types.StringValue("motherduck"),
			"motherduck_config.token":    token,
			"motherduck_config.token_wo": tokenWO,
		}
	}
	redis := func(password, passwordWO types.String) map[string]attr.Value {
		return map[string]attr.Value{
			"type":                     types.StringValue("redis"),
			"redis_config.host":        types.StringValue("redis.example.com"),
			"redis_config.port":        types.Int32Value(6379),
			"redis_config.password":    password,
			"redis_config.password_wo": passwordWO,
		}
	}
	{
		// MotherDuck: the token was required, so exactly one of token and token_wo is
		assert.Empty(t, validateConnectorThroughServer(t, motherDuck(types.StringValue("t"), types.StringNull()), true))
		assert.Empty(t, validateConnectorThroughServer(t, motherDuck(types.StringNull(), types.StringValue("t")), true))
		assert.NotEmpty(t, validateConnectorThroughServer(t, motherDuck(types.StringNull(), types.StringNull()), true))
		assert.NotEmpty(t, validateConnectorThroughServer(t, motherDuck(types.StringValue("t"), types.StringValue("t")), true))
	}
	{
		// Redis: the password stays optional, and conflicts with password_wo
		assert.Empty(t, validateConnectorThroughServer(t, redis(types.StringValue("p"), types.StringNull()), true))
		assert.Empty(t, validateConnectorThroughServer(t, redis(types.StringNull(), types.StringValue("p")), true))
		assert.Empty(t, validateConnectorThroughServer(t, redis(types.StringNull(), types.StringNull()), true))
		assert.NotEmpty(t, validateConnectorThroughServer(t, redis(types.StringValue("p"), types.StringValue("p")), true))
	}
}

func TestConnectorValidateConfigWriteOnlyAWSKeys(t *testing.T) {
	// Without role_arn, the static-credential checks count secret_access_key_wo.
	check := func(connectorType string, attributes map[string]attr.Value) {
		block := connectorType + "_config."
		attributes["type"] = types.StringValue(connectorType)
		attributes[block+"access_key_id"] = types.StringValue("AKIA")
		assert.NotEmpty(t, validateConnectorThroughServer(t, attributes, true), connectorType)
		attributes[block+"secret_access_key_wo"] = types.StringValue("secret")
		assert.Empty(t, validateConnectorThroughServer(t, attributes, true), connectorType)
	}
	{
		check("dynamodb", map[string]attr.Value{"dynamodb_config.stream_arn": types.StringValue("arn:aws:dynamodb:us-east-1:1:table/t/stream/s")})
	}
	{
		check("keyspaces", map[string]attr.Value{
			"keyspaces_config.host":   types.StringValue("cassandra.us-east-1.amazonaws.com"),
			"keyspaces_config.port":   types.Int32Value(9142),
			"keyspaces_config.region": types.StringValue("us-east-1"),
		})
	}
	{
		check("s3", map[string]attr.Value{"s3_config.region": types.StringValue("us-east-1")})
	}
	{
		check("delta", map[string]attr.Value{"delta_config.region": types.StringValue("us-east-1")})
	}
}

func TestConnectorValidateConfigKinesis(t *testing.T) {
	kinesis := func(streamName, streamPrefix types.String) map[string]attr.Value {
		return map[string]attr.Value{
			"type":                         types.StringValue("kinesis"),
			"kinesis_config.region":        types.StringValue("us-east-1"),
			"kinesis_config.role_arn":      types.StringValue("arn:aws:iam::123456789012:role/artie"),
			"kinesis_config.external_id":   types.StringValue("artie-external-id"),
			"kinesis_config.stream_name":   streamName,
			"kinesis_config.stream_prefix": streamPrefix,
		}
	}
	{
		// One stream for every table, or one per table
		assert.Empty(t, validateConnectorThroughServer(t, kinesis(types.StringValue("cdc"), types.StringNull()), true))
		assert.Empty(t, validateConnectorThroughServer(t, kinesis(types.StringNull(), types.StringValue("cdc")), true))
	}
	{
		// Exactly one of stream_name and stream_prefix
		assert.NotEmpty(t, validateConnectorThroughServer(t, kinesis(types.StringNull(), types.StringNull()), true))
		assert.NotEmpty(t, validateConnectorThroughServer(t, kinesis(types.StringValue("cdc"), types.StringValue("cdc")), true))
		assert.NotEmpty(t, validateConnectorThroughServer(t, kinesis(types.StringValue(""), types.StringNull()), true))
	}
	{
		// kinesis_config is required
		assert.NotEmpty(t, validateConnectorThroughServer(t, map[string]attr.Value{"type": types.StringValue("kinesis")}, true))
	}
}

func TestConnectorValidateConfigVeloDB(t *testing.T) {
	veloDB := func(password, passwordWO types.String) map[string]attr.Value {
		return map[string]attr.Value{
			"type":                           types.StringValue("velodb"),
			"velodb_config.host":             types.StringValue("doris.example.com"),
			"velodb_config.query_port":       types.Int32Value(9030),
			"velodb_config.stream_load_port": types.Int32Value(8030),
			"velodb_config.username":         types.StringValue("artie"),
			"velodb_config.password":         password,
			"velodb_config.password_wo":      passwordWO,
		}
	}
	{
		// The password is optional, and conflicts with password_wo
		assert.Empty(t, validateConnectorThroughServer(t, veloDB(types.StringValue("p"), types.StringNull()), true))
		assert.Empty(t, validateConnectorThroughServer(t, veloDB(types.StringNull(), types.StringValue("p")), true))
		assert.Empty(t, validateConnectorThroughServer(t, veloDB(types.StringNull(), types.StringNull()), true))
		assert.NotEmpty(t, validateConnectorThroughServer(t, veloDB(types.StringValue("p"), types.StringValue("p")), true))
	}
	{
		// velodb_config is required
		assert.NotEmpty(t, validateConnectorThroughServer(t, map[string]attr.Value{"type": types.StringValue("velodb")}, true))
	}
}

func TestConnectorNameSchemaAndPlanModifier(t *testing.T) {
	ctx := t.Context()
	var schemaResp resource.SchemaResponse
	(&ConnectorResource{}).Schema(ctx, resource.SchemaRequest{}, &schemaResp)

	attr, ok := schemaResp.Schema.Attributes["name"].(schema.StringAttribute)
	require.True(t, ok)
	assert.True(t, attr.IsOptional())
	assert.True(t, attr.IsComputed())

	plan := func(config, state, initialPlan types.String) types.String {
		var priorState tfsdk.State
		if !state.IsNull() {
			priorState = tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)}
			require.False(t, priorState.SetAttribute(ctx, path.Root("name"), state).HasError())
		}
		req := planmodifier.StringRequest{
			Path:        path.Root("name"),
			State:       priorState,
			ConfigValue: config,
			StateValue:  state,
			PlanValue:   initialPlan,
		}
		resp := &planmodifier.StringResponse{PlanValue: initialPlan}
		for _, modifier := range attr.StringPlanModifiers() {
			modifier.PlanModifyString(ctx, req, resp)
			require.False(t, resp.Diagnostics.HasError(), resp.Diagnostics)
			req.PlanValue = resp.PlanValue
		}
		return resp.PlanValue
	}
	{
		// Create with name omitted: stays unknown so apply can store ""
		assert.True(t, plan(types.StringNull(), types.StringNull(), types.StringUnknown()).IsUnknown())
	}
	{
		// Update with name omitted and "" in state: keeps "" (no diff)
		assert.Equal(t, types.StringValue(""), plan(types.StringNull(), types.StringValue(""), types.StringUnknown()))
	}
	{
		// Update with name omitted and a saved name in state: keeps the saved name
		assert.Equal(t, types.StringValue("Prod DB"), plan(types.StringNull(), types.StringValue("Prod DB"), types.StringUnknown()))
	}
	{
		// Explicit "" clears a saved name
		assert.Equal(t, types.StringValue(""), plan(types.StringValue(""), types.StringValue("Prod DB"), types.StringValue("")))
	}
}
