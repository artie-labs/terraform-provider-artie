package tfmodels

import (
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"

	"terraform-provider-artie/internal/openapi"
)

func TestSourceReaderFailoverReplicationSlotRoundTrip(t *testing.T) {
	model := SourceReader{
		UUID:                       types.StringValue(uuid.NewString()),
		ConnectorUUID:              types.StringValue(uuid.NewString()),
		UseFailoverReplicationSlot: types.BoolValue(true),
	}

	payload, diags := model.ToAPIModel(t.Context())
	assert.False(t, diags.HasError())
	assert.True(t, *payload.Settings.UseFailoverReplicationSlot)

	fromAPI, diags := SourceReaderFromAPIModel(t.Context(), openapi.PayloadsSourceReader{
		Uuid:          payload.Uuid,
		ConnectorUUID: payload.ConnectorUUID,
		Settings:      payload.Settings,
	})
	assert.False(t, diags.HasError())
	assert.True(t, fromAPI.UseFailoverReplicationSlot.ValueBool())
}

func TestSourceReaderReplicateTruncatesRoundTrip(t *testing.T) {
	model := SourceReader{
		UUID:               types.StringValue(uuid.NewString()),
		ConnectorUUID:      types.StringValue(uuid.NewString()),
		ReplicateTruncates: types.BoolValue(true),
	}

	payload, diags := model.ToAPIModel(t.Context())
	assert.False(t, diags.HasError())
	assert.True(t, *payload.Settings.ReplicateTruncates)

	fromAPI, diags := SourceReaderFromAPIModel(t.Context(), openapi.PayloadsSourceReader{
		Uuid:          payload.Uuid,
		ConnectorUUID: payload.ConnectorUUID,
		Settings:      payload.Settings,
	})
	assert.False(t, diags.HasError())
	assert.True(t, fromAPI.ReplicateTruncates.ValueBool())

	// Left out of the config, the setting isn't sent, so a value set in the Artie UI is kept.
	model.ReplicateTruncates = types.BoolNull()
	payload, diags = model.ToAPIModel(t.Context())
	assert.False(t, diags.HasError())
	assert.Nil(t, payload.Settings.ReplicateTruncates)
}

func TestSourceReaderToAPIModel_UnknownBackfillBatchSizeIsOmitted(t *testing.T) {
	// Left out of the config, backfill_batch_size is unknown at create. It must be omitted so the API applies its
	// default (25,000), not sent as 0, which the reader treats as its own fallback of 5,000.
	model := SourceReader{
		UUID:              types.StringValue(uuid.NewString()),
		ConnectorUUID:     types.StringValue(uuid.NewString()),
		BackfillBatchSize: types.Int64Unknown(),
	}

	payload, diags := model.ToAPIModel(t.Context())
	assert.False(t, diags.HasError())
	assert.Nil(t, payload.Settings.BackfillBatchSize)
}

func TestSourceReaderMongoDBDeploymentScopedMode(t *testing.T) {
	{
		// Set: sent to the API and read back.
		model := SourceReader{
			UUID:                        types.StringValue(uuid.NewString()),
			ConnectorUUID:               types.StringValue(uuid.NewString()),
			MongoDBDeploymentScopedMode: types.BoolValue(true),
		}

		payload, diags := model.ToAPIModel(t.Context())
		assert.False(t, diags.HasError())
		assert.True(t, *payload.Settings.DeploymentScopedMode)

		fromAPI, diags := SourceReaderFromAPIModel(t.Context(), openapi.PayloadsSourceReader{
			Uuid:          payload.Uuid,
			ConnectorUUID: payload.ConnectorUUID,
			Settings:      payload.Settings,
		})
		assert.False(t, diags.HasError())
		assert.True(t, fromAPI.MongoDBDeploymentScopedMode.ValueBool())
	}
	{
		// Left out of the config: omitted so the API keeps the stored value.
		model := SourceReader{
			UUID:                        types.StringValue(uuid.NewString()),
			ConnectorUUID:               types.StringValue(uuid.NewString()),
			MongoDBDeploymentScopedMode: types.BoolUnknown(),
		}

		payload, diags := model.ToAPIModel(t.Context())
		assert.False(t, diags.HasError())
		assert.Nil(t, payload.Settings.DeploymentScopedMode)
	}
	{
		// Unset in the API: read as false.
		fromAPI, diags := SourceReaderFromAPIModel(t.Context(), openapi.PayloadsSourceReader{
			Uuid:          uuid.New(),
			ConnectorUUID: uuid.New(),
		})
		assert.False(t, diags.HasError())
		assert.False(t, fromAPI.MongoDBDeploymentScopedMode.ValueBool())
	}
}

func TestSourceReaderArchiveConnectorRoundTrip(t *testing.T) {
	archiveConnectorUUID := uuid.New()
	model := SourceReader{
		UUID:                   types.StringValue(uuid.NewString()),
		ConnectorUUID:          types.StringValue(uuid.NewString()),
		MSSQLReplicationMethod: types.StringValue("trn_log_backup"),
		ArchiveConnectorUUID:   types.StringValue(archiveConnectorUUID.String()),
	}

	payload, diags := model.ToAPIModel(t.Context())
	assert.False(t, diags.HasError())
	assert.Equal(t, archiveConnectorUUID, *payload.ArchiveConnectorUUID)
	// The API only keeps the archive connector with this location type
	assert.Equal(t, openapi.EnumsMSSQLArchiveLocationTypeSmbShare, *payload.Settings.ArchiveLocationType)
	assert.Equal(t, archiveConnectorUUID, *SourceReaderCreateRequestFromAPIModel(payload).ArchiveConnectorUUID)

	fromAPI, diags := SourceReaderFromAPIModel(t.Context(), payload)
	assert.False(t, diags.HasError())
	assert.Equal(t, archiveConnectorUUID.String(), fromAPI.ArchiveConnectorUUID.ValueString())

	// Without one, neither is sent
	model.ArchiveConnectorUUID = types.StringNull()
	payload, diags = model.ToAPIModel(t.Context())
	assert.False(t, diags.HasError())
	assert.Nil(t, payload.ArchiveConnectorUUID)
	assert.Nil(t, payload.Settings.ArchiveLocationType)
	fromAPI, diags = SourceReaderFromAPIModel(t.Context(), payload)
	assert.False(t, diags.HasError())
	assert.Equal(t, "", fromAPI.ArchiveConnectorUUID.ValueString())
}

func TestSourceReaderOracleSnapshotServiceNameRoundTrip(t *testing.T) {
	model := SourceReader{
		UUID:                      types.StringValue(uuid.NewString()),
		ConnectorUUID:             types.StringValue(uuid.NewString()),
		OracleSnapshotServiceName: types.StringValue("ORCL_STBY"),
	}

	payload, diags := model.ToAPIModel(t.Context())
	assert.False(t, diags.HasError())
	assert.Equal(t, "ORCL_STBY", *payload.Settings.SnapshotServiceName)

	fromAPI, diags := SourceReaderFromAPIModel(t.Context(), openapi.PayloadsSourceReader{
		Uuid:          payload.Uuid,
		ConnectorUUID: payload.ConnectorUUID,
		Settings:      payload.Settings,
	})
	assert.False(t, diags.HasError())
	assert.Equal(t, "ORCL_STBY", fromAPI.OracleSnapshotServiceName.ValueString())
}

func TestSourceReaderOmittedNameRoundTrip(t *testing.T) {
	{
		// Omitted name (unknown at create) sends "" and reads back ""
		model := SourceReader{
			ConnectorUUID: types.StringValue(uuid.NewString()),
			Name:          types.StringUnknown(),
		}
		payload, diags := model.ToAPIPayload(t.Context())
		assert.False(t, diags.HasError())
		assert.Equal(t, "", payload.Name)
		createReq := SourceReaderCreateRequestFromAPIModel(payload)
		assert.Equal(t, "", *createReq.Name)

		fromAPI, diags := SourceReaderFromAPIModel(t.Context(), openapi.PayloadsSourceReader{
			Uuid:          uuid.New(),
			ConnectorUUID: payload.ConnectorUUID,
			Name:          "",
		})
		assert.False(t, diags.HasError())
		assert.Equal(t, types.StringValue(""), fromAPI.Name)
	}
	{
		model := SourceReader{
			UUID:          types.StringValue(uuid.NewString()),
			ConnectorUUID: types.StringValue(uuid.NewString()),
			Name:          types.StringValue("Orders reader"),
		}
		payload, diags := model.ToAPIModel(t.Context())
		assert.False(t, diags.HasError())
		assert.Equal(t, "Orders reader", payload.Name)

		fromAPI, diags := SourceReaderFromAPIModel(t.Context(), payload)
		assert.False(t, diags.HasError())
		assert.Equal(t, types.StringValue("Orders reader"), fromAPI.Name)
	}
}
