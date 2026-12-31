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

func TestSourceReaderTableSkipNoOpUpdates(t *testing.T) {
	{
		// Explicit true and false are sent and read back as set.
		for _, val := range []bool{true, false} {
			apiTable, diags := SourceReaderTable{
				Name:            types.StringValue("orders"),
				Schema:          types.StringValue("public"),
				SkipNoOpUpdates: types.BoolValue(val),
			}.ToAPIModel(t.Context())
			assert.False(t, diags.HasError(), "unexpected diagnostics: %v", diags)
			assert.Equal(t, val, *apiTable.SkipNoOpUpdates)

			tablesMap, diags := SourceReaderTablesFromAPIModel(t.Context(), &openapi.PayloadsSourceReaderTablesConfig{"public.orders": apiTable})
			assert.False(t, diags.HasError(), "unexpected diagnostics: %v", diags)
			tables := map[string]SourceReaderTable{}
			assert.False(t, tablesMap.ElementsAs(t.Context(), &tables, false).HasError())
			assert.Equal(t, types.BoolValue(val), tables["public.orders"].SkipNoOpUpdates)
		}
	}
	{
		// Unknown or null is left out of the request, so the API keeps its stored value.
		for _, val := range []types.Bool{types.BoolUnknown(), types.BoolNull()} {
			apiTable, diags := SourceReaderTable{Name: types.StringValue("orders"), SkipNoOpUpdates: val}.ToAPIModel(t.Context())
			assert.False(t, diags.HasError(), "unexpected diagnostics: %v", diags)
			assert.Nil(t, apiTable.SkipNoOpUpdates)
		}
	}
	{
		// Absent in the API response reads back as false, not null.
		tablesMap, diags := SourceReaderTablesFromAPIModel(t.Context(), &openapi.PayloadsSourceReaderTablesConfig{"orders": {Name: ptr("orders")}})
		assert.False(t, diags.HasError(), "unexpected diagnostics: %v", diags)
		tables := map[string]SourceReaderTable{}
		assert.False(t, tablesMap.ElementsAs(t.Context(), &tables, false).HasError())
		assert.Equal(t, types.BoolValue(false), tables["orders"].SkipNoOpUpdates)
	}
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
