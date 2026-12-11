package tfmodels

import (
	"encoding/json"
	"fmt"

	"terraform-provider-artie/internal/openapi"
)

// ConnectorConfig is the shape of a connector's `sharedConfig`, which the OpenAPI spec leaves untyped.
type ConnectorConfig struct {
	Host         string `json:"host"`
	SnapshotHost string `json:"snapshotHost"`
	SnapshotPort int32  `json:"snapshotPort,omitempty"`
	Port         int32  `json:"port"`
	Endpoint     string `json:"endpoint"`
	User         string `json:"user"`
	Username     string `json:"username"`
	Password     string `json:"password"`

	// MySQL:
	MySQLTLSMode string `json:"tlsMode,omitempty"`

	// BigQuery:
	GCPProjectID       string `json:"projectID"`
	GCPLocation        string `json:"location"`
	GCPCredentialsData string `json:"credentialsData"`

	// Snowflake:
	SnowflakeAccountIdentifier string `json:"accountIdentifier"`
	SnowflakeAccountURL        string `json:"accountURL"`
	SnowflakeVirtualDWH        string `json:"virtualDWH"`
	SnowflakePrivateKey        string `json:"privateKey"`

	// Databricks:
	DatabricksHttpPath            string `json:"httpPath"`
	DatabricksPersonalAccessToken string `json:"personalAccessToken"`
	DatabricksClientID            string `json:"clientID"`
	DatabricksClientSecret        string `json:"clientSecret"`
	DatabricksVolume              string `json:"volume"`

	// Dynamo, S3, Iceberg, Keyspaces:
	AWSAccessKeyID     string `json:"awsAccessKeyID"`
	AWSSecretAccessKey string `json:"awsSecretAccessKey"`
	AWSRoleARN         string `json:"awsRoleARN"`
	AWSExternalID      string `json:"awsExternalID"`

	// Dynamo:
	DynamoStreamArn string `json:"streamsArn"`

	// S3, Keyspaces, Kinesis:
	AWSRegion string `json:"awsRegion"`

	// Kinesis:
	KinesisStreamName   string `json:"streamName,omitempty"`
	KinesisStreamPrefix string `json:"streamPrefix,omitempty"`

	// SMB share:
	SMBPath string `json:"path,omitempty"`

	// Iceberg:
	IcebergProvider  string `json:"provider"`
	IcebergBucketARN string `json:"bucketARN"`
	IcebergRegion    string `json:"region,omitempty"`

	// Iceberg REST Catalog, MotherDuck:
	Token string `json:"token,omitempty"`

	// Iceberg REST Catalog:
	IcebergURI        string `json:"uri,omitempty"`
	IcebergCredential string `json:"credential,omitempty"`
	IcebergAuthURI    string `json:"authURI,omitempty"`
	IcebergScope      string `json:"scope,omitempty"`
	IcebergWarehouse  string `json:"warehouse,omitempty"`
	IcebergPrefix     string `json:"prefix,omitempty"`

	// Kafka, VeloDB:
	DisableTLS bool `json:"disableTLS,omitempty"`

	// Kafka:
	KafkaBootstrapServers string `json:"bootstrapServers,omitempty"`
	KafkaSASLMechanism    string `json:"saslMechanism,omitempty"`
	KafkaTopicPrefix      string `json:"topicPrefix,omitempty"`
	KafkaCreateTopics     bool   `json:"createTopics,omitempty"`
	CACert                string `json:"caCert,omitempty"`
	ClientCert            string `json:"clientCert,omitempty"`
	ClientKey             string `json:"clientKey,omitempty"`

	// DocumentDB:
	DocumentDBDisableSSL bool `json:"disableSSL,omitempty"`

	// ClickHouse:
	ClickHouseAddresses  []string `json:"addresses,omitempty"`
	ClickHouseIsInsecure bool     `json:"isInsecure,omitempty"`

	// VeloDB:
	VeloDBQueryPort      int32 `json:"queryPort,omitempty"`
	VeloDBStreamLoadPort int32 `json:"streamLoadPort,omitempty"`

	// Redis:
	RedisDatabase        redisDatabase `json:"database,omitempty"`
	RedisTLS             bool          `json:"tls,omitempty"`
	RedisClusterMode     bool          `json:"clusterMode,omitempty"`
	RedisMaxStreamLength int64         `json:"maxStreamLength,omitempty"`
}

// redisDatabase is Redis's database index. ClickHouse and VeloDB return a database name as a string under the same
// key, which decodes as 0.
type redisDatabase int32

func (d *redisDatabase) UnmarshalJSON(data []byte) error {
	if data[0] == '"' {
		return nil
	}
	return json.Unmarshal(data, (*int32)(d))
}

// maskedSecret is what the API returns in place of a secret when it masks it.
const maskedSecret = "********"

func (c *ConnectorConfig) secrets() []*string {
	return []*string{
		&c.Password,
		&c.GCPCredentialsData,
		&c.SnowflakePrivateKey,
		&c.DatabricksPersonalAccessToken,
		&c.DatabricksClientSecret,
		&c.AWSSecretAccessKey,
		&c.Token,
		&c.IcebergCredential,
		&c.ClientKey,
	}
}

// maskSecrets masks every secret that's set, so an import never puts the plaintext the API returns to some Terraform
// callers into state. A masked secret still shows that one is saved, so leaving it out of the config isn't a silent
// removal.
func (c *ConnectorConfig) maskSecrets() {
	for _, secret := range c.secrets() {
		if *secret != "" {
			*secret = maskedSecret
		}
	}
}

// keepMaskedSecrets replaces each masked secret with its value from prior, since the API won't return the real one. It
// also keeps a secret that prior left empty or masked: that's how state looks when the secret comes from its `_wo`
// attribute or from an import, and the API returns plaintext secrets to some Terraform callers, which would put the
// secret back into state.
func (c *ConnectorConfig) keepMaskedSecrets(prior ConnectorConfig) {
	priorSecrets := prior.secrets()
	for i, secret := range c.secrets() {
		priorSecret := *priorSecrets[i]
		switch {
		case priorSecret == "":
			*secret = ""
		case *secret == maskedSecret:
			*secret = priorSecret
		case priorSecret == maskedSecret && *secret != "":
			*secret = maskedSecret
		}
	}
}

func (c ConnectorConfig) toAPIModel() (*map[string]any, error) {
	body, err := json.Marshal(c)
	if err != nil {
		return nil, fmt.Errorf("failed to encode connector config: %w", err)
	}

	var out map[string]any
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("failed to encode connector config: %w", err)
	}
	return &out, nil
}

func connectorConfigFromAPIModel(value *openapi.PayloadsJSONValue) (ConnectorConfig, error) {
	var out ConnectorConfig
	if value == nil {
		return out, nil
	}

	body, err := value.MarshalJSON()
	if err != nil {
		return out, fmt.Errorf("failed to decode connector config: %w", err)
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return out, fmt.Errorf("failed to decode connector config: %w", err)
	}
	return out, nil
}
