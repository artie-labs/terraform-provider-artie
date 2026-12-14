package tfmodels

import (
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"

	"terraform-provider-artie/internal/openapi"
)

func ptr[T any](v T) *T { return &v }

func TestPipelineAutoEnableHistoryForNewTables(t *testing.T) {
	tablesMap, mapDiags := types.MapValueFrom(t.Context(), types.ObjectType{AttrTypes: TableAttrTypes}, map[string]Table{})
	assert.False(t, mapDiags.HasError(), "unexpected diags: %v", mapDiags)

	pipeline := Pipeline{
		Name:                          types.StringValue("test"),
		Tables:                        tablesMap,
		DestinationConfig:             &PipelineDestinationConfig{},
		AutoEnableHistoryForNewTables: types.BoolValue(true),
	}

	apiModel, diags := pipeline.ToAPIModel(t.Context())
	assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
	assert.True(t, *apiModel.AdvancedSettings.AutoEnableHistoryForNewTables)

	base := openapi.PayloadsFullPipeline{
		Uuid:             uuid.New(),
		Name:             "test",
		Tables:           []openapi.PayloadsTable{},
		AdvancedSettings: openapi.PayloadsPipelineAdvancedSettings{},
	}

	model, diags := PipelineFromAPIModel(t.Context(), base)
	assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
	assert.False(t, model.AutoEnableHistoryForNewTables.IsNull(), "auto_enable_history_for_new_tables should not be null when omitted")
	assert.False(t, model.AutoEnableHistoryForNewTables.ValueBool())

	base.AdvancedSettings.AutoEnableHistoryForNewTables = ptr(false)
	model, diags = PipelineFromAPIModel(t.Context(), base)
	assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
	assert.False(t, model.AutoEnableHistoryForNewTables.IsNull(), "auto_enable_history_for_new_tables should not be null when false")
	assert.False(t, model.AutoEnableHistoryForNewTables.ValueBool())

	base.AdvancedSettings.AutoEnableHistoryForNewTables = ptr(true)
	model, diags = PipelineFromAPIModel(t.Context(), base)
	assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
	assert.True(t, model.AutoEnableHistoryForNewTables.ValueBool())
}

func TestPipelineStructAsVariant(t *testing.T) {
	tablesMap, mapDiags := types.MapValueFrom(t.Context(), types.ObjectType{AttrTypes: TableAttrTypes}, map[string]Table{})
	assert.False(t, mapDiags.HasError(), "unexpected diags: %v", mapDiags)
	{
		// Set values are sent; unknown (omitted from config) is left out so the API keeps the stored value
		pipeline := Pipeline{
			Name:              types.StringValue("test"),
			Tables:            tablesMap,
			DestinationConfig: &PipelineDestinationConfig{},
			StructAsVariant:   types.BoolValue(true),
		}
		apiModel, diags := pipeline.ToAPIModel(t.Context())
		assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
		assert.True(t, *apiModel.AdvancedSettings.StructAsVariant)

		pipeline.StructAsVariant = types.BoolUnknown()
		apiModel, diags = pipeline.ToAPIModel(t.Context())
		assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
		assert.Nil(t, apiModel.AdvancedSettings.StructAsVariant)
	}
	{
		// The API omits false, which reads back as false rather than null
		base := openapi.PayloadsFullPipeline{
			Uuid:             uuid.New(),
			Name:             "test",
			Tables:           []openapi.PayloadsTable{},
			AdvancedSettings: openapi.PayloadsPipelineAdvancedSettings{},
		}
		model, diags := PipelineFromAPIModel(t.Context(), base)
		assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
		assert.Equal(t, types.BoolValue(false), model.StructAsVariant)

		base.AdvancedSettings.StructAsVariant = ptr(true)
		model, diags = PipelineFromAPIModel(t.Context(), base)
		assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
		assert.Equal(t, types.BoolValue(true), model.StructAsVariant)
	}
}

func TestPipelineAutoReplicateIgnoreRegex(t *testing.T) {
	tablesMap, mapDiags := types.MapValueFrom(t.Context(), types.ObjectType{AttrTypes: TableAttrTypes}, map[string]Table{})
	assert.False(t, mapDiags.HasError(), "unexpected diags: %v", mapDiags)

	pipeline := Pipeline{
		Name:                     types.StringValue("test"),
		Tables:                   tablesMap,
		DestinationConfig:        &PipelineDestinationConfig{},
		AutoReplicateIgnoreRegex: types.StringValue("^public\\.tmp_.*"),
	}

	apiModel, diags := pipeline.ToAPIModel(t.Context())
	assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
	assert.Equal(t, "^public\\.tmp_.*", *apiModel.AdvancedSettings.AutoReplicateIgnoreRegex)

	apiModel.AdvancedSettings.AutoReplicateIgnoreRegex = ptr("^public\\.archive_.*")
	model, diags := PipelineFromAPIModel(t.Context(), openapi.PayloadsFullPipeline{
		Uuid:             uuid.New(),
		Name:             "test",
		Tables:           []openapi.PayloadsTable{},
		AdvancedSettings: openapi.PayloadsPipelineAdvancedSettings{AutoReplicateIgnoreRegex: apiModel.AdvancedSettings.AutoReplicateIgnoreRegex, AutoEnableHistoryIgnoreRegex: apiModel.AdvancedSettings.AutoEnableHistoryIgnoreRegex},
	})
	assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
	assert.Equal(t, "^public\\.archive_.*", model.AutoReplicateIgnoreRegex.ValueString())
}

func TestPipelineAutoEnableHistoryIgnoreRegex(t *testing.T) {
	tablesMap, mapDiags := types.MapValueFrom(t.Context(), types.ObjectType{AttrTypes: TableAttrTypes}, map[string]Table{})
	assert.False(t, mapDiags.HasError(), "unexpected diags: %v", mapDiags)

	pipeline := Pipeline{
		Name:                         types.StringValue("test"),
		Tables:                       tablesMap,
		DestinationConfig:            &PipelineDestinationConfig{},
		AutoEnableHistoryIgnoreRegex: types.StringValue("^audit\\..*"),
	}

	apiModel, diags := pipeline.ToAPIModel(t.Context())
	assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
	assert.Equal(t, "^audit\\..*", *apiModel.AdvancedSettings.AutoEnableHistoryIgnoreRegex)

	apiModel.AdvancedSettings.AutoEnableHistoryIgnoreRegex = ptr("^archive\\..*")
	model, diags := PipelineFromAPIModel(t.Context(), openapi.PayloadsFullPipeline{
		Uuid:             uuid.New(),
		Name:             "test",
		Tables:           []openapi.PayloadsTable{},
		AdvancedSettings: openapi.PayloadsPipelineAdvancedSettings{AutoReplicateIgnoreRegex: apiModel.AdvancedSettings.AutoReplicateIgnoreRegex, AutoEnableHistoryIgnoreRegex: apiModel.AdvancedSettings.AutoEnableHistoryIgnoreRegex},
	})
	assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
	assert.Equal(t, "^archive\\..*", model.AutoEnableHistoryIgnoreRegex.ValueString())
}

func TestPipelineAutoReplicateIncludeRegex(t *testing.T) {
	tablesMap, mapDiags := types.MapValueFrom(t.Context(), types.ObjectType{AttrTypes: TableAttrTypes}, map[string]Table{})
	assert.False(t, mapDiags.HasError(), "unexpected diags: %v", mapDiags)

	pipeline := Pipeline{
		Name:                      types.StringValue("test"),
		Tables:                    tablesMap,
		DestinationConfig:         &PipelineDestinationConfig{},
		AutoReplicateIncludeRegex: types.StringValue("^public\\.billing_.*"),
	}

	apiModel, diags := pipeline.ToAPIModel(t.Context())
	assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
	assert.Equal(t, "^public\\.billing_.*", *apiModel.AdvancedSettings.AutoReplicateIncludeRegex)

	apiModel.AdvancedSettings.AutoReplicateIncludeRegex = ptr("^public\\.orders_.*")
	model, diags := PipelineFromAPIModel(t.Context(), openapi.PayloadsFullPipeline{
		Uuid:             uuid.New(),
		Name:             "test",
		Tables:           []openapi.PayloadsTable{},
		AdvancedSettings: openapi.PayloadsPipelineAdvancedSettings{AutoReplicateIncludeRegex: apiModel.AdvancedSettings.AutoReplicateIncludeRegex},
	})
	assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
	assert.Equal(t, "^public\\.orders_.*", model.AutoReplicateIncludeRegex.ValueString())
}

func TestPipelineAutoEnableHistoryIncludeRegex(t *testing.T) {
	tablesMap, mapDiags := types.MapValueFrom(t.Context(), types.ObjectType{AttrTypes: TableAttrTypes}, map[string]Table{})
	assert.False(t, mapDiags.HasError(), "unexpected diags: %v", mapDiags)

	pipeline := Pipeline{
		Name:                          types.StringValue("test"),
		Tables:                        tablesMap,
		DestinationConfig:             &PipelineDestinationConfig{},
		AutoEnableHistoryIncludeRegex: types.StringValue("^audit\\..*"),
	}

	apiModel, diags := pipeline.ToAPIModel(t.Context())
	assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
	assert.Equal(t, "^audit\\..*", *apiModel.AdvancedSettings.AutoEnableHistoryIncludeRegex)

	apiModel.AdvancedSettings.AutoEnableHistoryIncludeRegex = ptr("^events\\..*")
	model, diags := PipelineFromAPIModel(t.Context(), openapi.PayloadsFullPipeline{
		Uuid:             uuid.New(),
		Name:             "test",
		Tables:           []openapi.PayloadsTable{},
		AdvancedSettings: openapi.PayloadsPipelineAdvancedSettings{AutoEnableHistoryIncludeRegex: apiModel.AdvancedSettings.AutoEnableHistoryIncludeRegex},
	})
	assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
	assert.Equal(t, "^events\\..*", model.AutoEnableHistoryIncludeRegex.ValueString())
}

func TestPipelineFromAPIModel_OmittedRegexesReadBackAsEmpty(t *testing.T) {
	// The API omits an empty regex. It reads back as "" (never null), so a config that clears one with "" matches
	// the state after apply.
	model, diags := PipelineFromAPIModel(t.Context(), openapi.PayloadsFullPipeline{
		Uuid:   uuid.New(),
		Name:   "test",
		Tables: []openapi.PayloadsTable{},
	})
	assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
	for _, regex := range []types.String{model.AutoReplicateIgnoreRegex, model.AutoReplicateIncludeRegex, model.AutoEnableHistoryIgnoreRegex, model.AutoEnableHistoryIncludeRegex} {
		assert.False(t, regex.IsNull())
		assert.Empty(t, regex.ValueString())
	}
}

func TestPipelineSwitchIgnoreToIncludeRegex(t *testing.T) {
	// Switching sends the cleared ignore regex as "" alongside the new include regex.
	tablesMap, mapDiags := types.MapValueFrom(t.Context(), types.ObjectType{AttrTypes: TableAttrTypes}, map[string]Table{})
	assert.False(t, mapDiags.HasError(), "unexpected diags: %v", mapDiags)

	pipeline := Pipeline{
		Name:                      types.StringValue("test"),
		Tables:                    tablesMap,
		DestinationConfig:         &PipelineDestinationConfig{},
		AutoReplicateIgnoreRegex:  types.StringValue(""),
		AutoReplicateIncludeRegex: types.StringValue("^public\\.billing_.*"),
	}

	apiModel, diags := pipeline.ToAPIModel(t.Context())
	assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
	assert.Equal(t, "", *apiModel.AdvancedSettings.AutoReplicateIgnoreRegex)
	assert.Equal(t, "^public\\.billing_.*", *apiModel.AdvancedSettings.AutoReplicateIncludeRegex)
}

func TestPipelineFromAPIModel_DisableAlertsReadsBackAsFalse(t *testing.T) {
	// disable_alerts is an "absent means off" toggle. The backend persists false as
	// nil, so both an omitted value and an explicit false must read back as a stable
	// false (never null), otherwise Terraform's post-apply consistency check errors:
	// ".disable_alerts: was cty.False, but now null".
	base := openapi.PayloadsFullPipeline{
		Uuid:             uuid.New(),
		Name:             "test",
		Tables:           []openapi.PayloadsTable{},
		AdvancedSettings: openapi.PayloadsPipelineAdvancedSettings{},
	}

	{
		// DisableAlerts omitted (nil) -> false
		pipeline, diags := PipelineFromAPIModel(t.Context(), base)
		assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
		assert.False(t, pipeline.DisableAlerts.IsNull(), "disable_alerts should not be null when omitted")
		assert.False(t, pipeline.DisableAlerts.ValueBool())
	}
	{
		// DisableAlerts explicitly false -> false
		base.AdvancedSettings.DisableAlerts = ptr(false)
		pipeline, diags := PipelineFromAPIModel(t.Context(), base)
		assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
		assert.False(t, pipeline.DisableAlerts.IsNull(), "disable_alerts should not be null when false")
		assert.False(t, pipeline.DisableAlerts.ValueBool())
	}
	{
		// DisableAlerts explicitly true -> true
		base.AdvancedSettings.DisableAlerts = ptr(true)
		pipeline, diags := PipelineFromAPIModel(t.Context(), base)
		assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
		assert.True(t, pipeline.DisableAlerts.ValueBool())
	}
}

func TestPipelineFromAPIModel_DatabricksAutoLiquidClustering(t *testing.T) {
	base := openapi.PayloadsFullPipeline{
		Uuid:             uuid.New(),
		Name:             "test",
		Tables:           []openapi.PayloadsTable{},
		AdvancedSettings: openapi.PayloadsPipelineAdvancedSettings{},
	}

	{
		// Omitted (nil) -> false
		pipeline, diags := PipelineFromAPIModel(t.Context(), base)
		assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
		assert.False(t, pipeline.DatabricksAutoLiquidClustering.IsNull())
		assert.False(t, pipeline.DatabricksAutoLiquidClustering.ValueBool())
	}
	{
		// Explicitly true -> true
		base.AdvancedSettings.DatabricksAutoLiquidClustering = ptr(true)
		pipeline, diags := PipelineFromAPIModel(t.Context(), base)
		assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
		assert.True(t, pipeline.DatabricksAutoLiquidClustering.ValueBool())
	}
}

func TestPipelineFromAPIModel_DatabricksDisableVariantShredding(t *testing.T) {
	base := openapi.PayloadsFullPipeline{
		Uuid:             uuid.New(),
		Name:             "test",
		Tables:           []openapi.PayloadsTable{},
		AdvancedSettings: openapi.PayloadsPipelineAdvancedSettings{},
	}
	{
		// Omitted (nil) -> false
		pipeline, diags := PipelineFromAPIModel(t.Context(), base)
		assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
		assert.False(t, pipeline.DatabricksDisableVariantShredding.IsNull())
		assert.False(t, pipeline.DatabricksDisableVariantShredding.ValueBool())
	}
	{
		base.AdvancedSettings.DatabricksDisableVariantShredding = ptr(true)
		pipeline, diags := PipelineFromAPIModel(t.Context(), base)
		assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
		assert.True(t, pipeline.DatabricksDisableVariantShredding.ValueBool())
	}
}

func TestPipelineToAPIModel_TurboSettings(t *testing.T) {
	tablesMap, mapDiags := types.MapValueFrom(t.Context(), types.ObjectType{AttrTypes: TableAttrTypes}, map[string]Table{})
	assert.False(t, mapDiags.HasError(), "unexpected diags: %v", mapDiags)

	pipeline := Pipeline{
		Name:                         types.StringValue("test"),
		Tables:                       tablesMap,
		DestinationConfig:            &PipelineDestinationConfig{},
		TurboWarehouse:               types.StringValue("ARTIE_WEB_WH_LARGE"),
		TurboRowThreshold:            types.Int64Value(500000),
		TurboLatencyThresholdMinutes: types.Int64Value(30),
	}

	apiModel, diags := pipeline.ToAPIModel(t.Context())
	assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
	assert.NotNil(t, apiModel.AdvancedSettings)
	assert.Equal(t, "ARTIE_WEB_WH_LARGE", *apiModel.AdvancedSettings.TurboWarehouse)
	assert.Equal(t, 500000, *apiModel.AdvancedSettings.TurboRowThreshold)
	assert.Equal(t, 30, *apiModel.AdvancedSettings.TurboLatencyThresholdMinutes)
}

func TestPipelineToAPIModel_DatabricksDisableVariantShredding(t *testing.T) {
	tablesMap, mapDiags := types.MapValueFrom(t.Context(), types.ObjectType{AttrTypes: TableAttrTypes}, map[string]Table{})
	assert.False(t, mapDiags.HasError(), "unexpected diags: %v", mapDiags)
	pipeline := Pipeline{Name: types.StringValue("test"), Tables: tablesMap, DestinationConfig: &PipelineDestinationConfig{}}
	{
		// Left out of the config: send nothing, so a value set in the dashboard stays.
		pipeline.DatabricksDisableVariantShredding = types.BoolUnknown()
		apiModel, diags := pipeline.ToAPIModel(t.Context())
		assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
		assert.Nil(t, apiModel.AdvancedSettings.DatabricksDisableVariantShredding)
	}
	{
		pipeline.DatabricksDisableVariantShredding = types.BoolValue(true)
		apiModel, diags := pipeline.ToAPIModel(t.Context())
		assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
		assert.Equal(t, true, *apiModel.AdvancedSettings.DatabricksDisableVariantShredding)
	}
	{
		pipeline.DatabricksDisableVariantShredding = types.BoolValue(false)
		apiModel, diags := pipeline.ToAPIModel(t.Context())
		assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
		assert.Equal(t, false, *apiModel.AdvancedSettings.DatabricksDisableVariantShredding)
	}
}

func TestPipelineToAPIModel_MaxConcurrentSnapshots(t *testing.T) {
	tablesMap, mapDiags := types.MapValueFrom(t.Context(), types.ObjectType{AttrTypes: TableAttrTypes}, map[string]Table{})
	assert.False(t, mapDiags.HasError(), "unexpected diags: %v", mapDiags)

	pipeline := Pipeline{
		Name:                   types.StringValue("test"),
		Tables:                 tablesMap,
		DestinationConfig:      &PipelineDestinationConfig{},
		MaxConcurrentSnapshots: types.Int64Value(6),
	}

	apiModel, diags := pipeline.ToAPIModel(t.Context())
	assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
	assert.NotNil(t, apiModel.AdvancedSettings)
	assert.Equal(t, 6, *apiModel.AdvancedSettings.MaxConcurrentSnapshots)
}

func TestPipelineToAPIModel_SnowflakeEcoScheduleUUID(t *testing.T) {
	tablesMap, mapDiags := types.MapValueFrom(t.Context(), types.ObjectType{AttrTypes: TableAttrTypes}, map[string]Table{})
	assert.False(t, mapDiags.HasError(), "unexpected diags: %v", mapDiags)

	scheduleUUID := uuid.New()
	pipeline := Pipeline{
		Name:                     types.StringValue("test"),
		Tables:                   tablesMap,
		DestinationConfig:        &PipelineDestinationConfig{},
		SnowflakeEcoScheduleUUID: types.StringValue(scheduleUUID.String()),
	}

	apiModel, diags := pipeline.ToAPIModel(t.Context())
	assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
	assert.NotNil(t, apiModel.SnowflakeEcoScheduleUUID)
	assert.Equal(t, scheduleUUID, *apiModel.SnowflakeEcoScheduleUUID)
}

func TestPipelineToAPIModel_OmittedSnowflakeEcoScheduleUUID(t *testing.T) {
	tablesMap, mapDiags := types.MapValueFrom(t.Context(), types.ObjectType{AttrTypes: TableAttrTypes}, map[string]Table{})
	assert.False(t, mapDiags.HasError(), "unexpected diags: %v", mapDiags)

	pipeline := Pipeline{
		Name:              types.StringValue("test"),
		Tables:            tablesMap,
		DestinationConfig: &PipelineDestinationConfig{},
	}

	apiModel, diags := pipeline.ToAPIModel(t.Context())
	assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
	assert.Nil(t, apiModel.SnowflakeEcoScheduleUUID)
}

func TestPipelineToAPIModel_OmittedMaxConcurrentSnapshots(t *testing.T) {
	tablesMap, mapDiags := types.MapValueFrom(t.Context(), types.ObjectType{AttrTypes: TableAttrTypes}, map[string]Table{})
	assert.False(t, mapDiags.HasError(), "unexpected diags: %v", mapDiags)

	pipeline := Pipeline{
		Name:              types.StringValue("test"),
		Tables:            tablesMap,
		DestinationConfig: &PipelineDestinationConfig{},
	}

	apiModel, diags := pipeline.ToAPIModel(t.Context())
	assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
	assert.NotNil(t, apiModel.AdvancedSettings)
	assert.Nil(t, apiModel.AdvancedSettings.MaxConcurrentSnapshots)
}

func TestPipelineFromAPIModel_MaxConcurrentSnapshots(t *testing.T) {
	apiModel := openapi.PayloadsFullPipeline{
		Uuid:   uuid.New(),
		Name:   "test",
		Tables: []openapi.PayloadsTable{},
		AdvancedSettings: openapi.PayloadsPipelineAdvancedSettings{
			MaxConcurrentSnapshots: ptr(6),
		},
	}

	pipeline, diags := PipelineFromAPIModel(t.Context(), apiModel)
	assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
	assert.Equal(t, int64(6), pipeline.MaxConcurrentSnapshots.ValueInt64())
}

func TestPipelineMaxConcurrentSnapshots_ZeroRoundTrip(t *testing.T) {
	tablesMap, mapDiags := types.MapValueFrom(t.Context(), types.ObjectType{AttrTypes: TableAttrTypes}, map[string]Table{})
	assert.False(t, mapDiags.HasError(), "unexpected diags: %v", mapDiags)

	// 0 (use the company limit) is sent as is.
	pipeline := Pipeline{
		Name:                   types.StringValue("test"),
		Tables:                 tablesMap,
		DestinationConfig:      &PipelineDestinationConfig{},
		MaxConcurrentSnapshots: types.Int64Value(0),
	}
	apiModel, diags := pipeline.ToAPIModel(t.Context())
	assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
	assert.Equal(t, 0, *apiModel.AdvancedSettings.MaxConcurrentSnapshots)

	// The API omits it from the response, and it reads back as 0, not null.
	readBack, diags := PipelineFromAPIModel(t.Context(), openapi.PayloadsFullPipeline{Uuid: uuid.New(), Name: "test", Tables: []openapi.PayloadsTable{}})
	assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
	assert.Equal(t, types.Int64Value(0), readBack.MaxConcurrentSnapshots)
}

func TestPipelineToAPIModel_OmittedTurboSettings(t *testing.T) {
	tablesMap, mapDiags := types.MapValueFrom(t.Context(), types.ObjectType{AttrTypes: TableAttrTypes}, map[string]Table{})
	assert.False(t, mapDiags.HasError(), "unexpected diags: %v", mapDiags)

	pipeline := Pipeline{
		Name:              types.StringValue("test"),
		Tables:            tablesMap,
		DestinationConfig: &PipelineDestinationConfig{},
	}

	apiModel, diags := pipeline.ToAPIModel(t.Context())
	assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
	assert.NotNil(t, apiModel.AdvancedSettings)
	assert.Nil(t, apiModel.AdvancedSettings.TurboWarehouse)
	assert.Nil(t, apiModel.AdvancedSettings.TurboRowThreshold)
	assert.Nil(t, apiModel.AdvancedSettings.TurboLatencyThresholdMinutes)
}

func TestPipelineFromAPIModel_TurboSettings(t *testing.T) {
	apiModel := openapi.PayloadsFullPipeline{
		Uuid:   uuid.New(),
		Name:   "test",
		Tables: []openapi.PayloadsTable{},
		AdvancedSettings: openapi.PayloadsPipelineAdvancedSettings{
			TurboWarehouse:               ptr("ARTIE_WEB_WH_LARGE"),
			TurboRowThreshold:            ptr(500000),
			TurboLatencyThresholdMinutes: ptr(30),
		},
	}

	pipeline, diags := PipelineFromAPIModel(t.Context(), apiModel)
	assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
	assert.Equal(t, "ARTIE_WEB_WH_LARGE", pipeline.TurboWarehouse.ValueString())
	assert.Equal(t, int64(500000), pipeline.TurboRowThreshold.ValueInt64())
	assert.Equal(t, int64(30), pipeline.TurboLatencyThresholdMinutes.ValueInt64())
}

func TestFlushConfigFromAPIModel(t *testing.T) {
	{
		// zero object
		var object types.Object
		flushConfig, diags := buildFlushConfig(t.Context(), object)
		assert.False(t, diags.HasError(), "expected no error when creating nil object")
		assert.Nil(t, flushConfig)
	}
	{
		// null object
		nullObject := types.ObjectNull(flushAttrTypes)
		flushConfig, diags := buildFlushConfig(t.Context(), nullObject)
		assert.False(t, diags.HasError(), "expected no error when creating null object")
		assert.Nil(t, flushConfig)
	}
	{
		// unknown object
		unknownObject := types.ObjectUnknown(flushAttrTypes)
		flushConfig, diags := buildFlushConfig(t.Context(), unknownObject)
		assert.False(t, diags.HasError(), "expected no error when creating unknown object")
		assert.Nil(t, flushConfig)
	}
	{
		// object is set
		flushObject, diags := types.ObjectValue(flushAttrTypes, map[string]attr.Value{
			"flush_interval_seconds": types.Int64Value(100),
			"buffer_rows":            types.Int64Value(5000),
			"flush_size_kb":          types.Int64Value(1000),
		})

		assert.False(t, diags.HasError(), "failed to create flush object")

		flushConfig, diags := buildFlushConfig(t.Context(), flushObject)
		assert.False(t, diags.HasError(), "failed to create flush config")
		assert.NotNil(t, flushConfig)

		assert.Equal(t, flushConfig.FlushIntervalSeconds.ValueInt64(), int64(100))
		assert.Equal(t, flushConfig.BufferRows.ValueInt64(), int64(5000))
		assert.Equal(t, flushConfig.FlushSizeKB.ValueInt64(), int64(1000))

		tablesMap, mapDiags := types.MapValueFrom(t.Context(), types.ObjectType{AttrTypes: TableAttrTypes}, map[string]Table{})
		assert.False(t, mapDiags.HasError(), "unexpected diags: %v", mapDiags)
		apiModel, diags := Pipeline{Name: types.StringValue("test"), Tables: tablesMap, DestinationConfig: &PipelineDestinationConfig{}, FlushConfig: flushObject}.ToAPIModel(t.Context())
		assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
		assert.Equal(t, 100, *apiModel.AdvancedSettings.FlushIntervalSeconds)
		assert.Equal(t, 5000, *apiModel.AdvancedSettings.BufferRows)
		assert.Equal(t, 1000, *apiModel.AdvancedSettings.FlushSizeKb)
	}
}

func TestPipelineFromAPIModel_PartialFlushRules(t *testing.T) {
	apiModel := openapi.PayloadsFullPipeline{
		Uuid:   uuid.New(),
		Name:   "test",
		Tables: []openapi.PayloadsTable{},
		AdvancedSettings: openapi.PayloadsPipelineAdvancedSettings{
			BufferRows: ptr(5000),
		},
	}

	pipeline, diags := PipelineFromAPIModel(t.Context(), apiModel)
	assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
	flushConfig, diags := buildFlushConfig(t.Context(), pipeline.FlushConfig)
	assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
	assert.Equal(t, int64(5000), flushConfig.BufferRows.ValueInt64())
	assert.True(t, flushConfig.FlushIntervalSeconds.IsNull())
	assert.True(t, flushConfig.FlushSizeKB.IsNull())

	// With none of them set, flush_rules is a typed null, which the schema accepts.
	pipeline, diags = PipelineFromAPIModel(t.Context(), openapi.PayloadsFullPipeline{Uuid: uuid.New(), Name: "test", Tables: []openapi.PayloadsTable{}})
	assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
	assert.Equal(t, types.ObjectNull(flushAttrTypes), pipeline.FlushConfig)
}

func TestPipelineToAPIModel_UnknownSettingsAreOmitted(t *testing.T) {
	// On create, an optional+computed setting the config leaves out is unknown. It must be omitted so the API applies
	// its default (e.g. includeArtieUpdatedAtColumn defaults to true), not sent as false or "".
	tablesMap, mapDiags := types.MapValueFrom(t.Context(), types.ObjectType{AttrTypes: TableAttrTypes}, map[string]Table{})
	assert.False(t, mapDiags.HasError(), "unexpected diags: %v", mapDiags)

	pipeline := Pipeline{
		Name:                        types.StringValue("test"),
		Tables:                      tablesMap,
		DestinationConfig:           &PipelineDestinationConfig{},
		IncludeArtieUpdatedAtColumn: types.BoolUnknown(),
		StagingSchema:               types.StringUnknown(),
	}

	apiModel, diags := pipeline.ToAPIModel(t.Context())
	assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
	assert.Nil(t, apiModel.AdvancedSettings.IncludeArtieUpdatedAtColumn)
	assert.Nil(t, apiModel.AdvancedSettings.StagingSchema)
}

func TestPipelineDestinationConfigValidate(t *testing.T) {
	{
		// dataset left out, empty, or unknown: valid, so existing state with dataset = "" keeps working.
		assert.NoError(t, PipelineDestinationConfig{Dataset: types.StringNull()}.Validate())
		assert.NoError(t, PipelineDestinationConfig{Dataset: types.StringValue("")}.Validate())
		assert.NoError(t, PipelineDestinationConfig{Dataset: types.StringUnknown()}.Validate())
	}
	{
		// dataset set: rejected, since the API would drop it.
		assert.ErrorContains(t, PipelineDestinationConfig{Dataset: types.StringValue("analytics")}.Validate(), "`database`")
	}
}

func TestPipelineArtieUpdatedAtColumnName(t *testing.T) {
	base := openapi.PayloadsFullPipeline{Uuid: uuid.New(), Name: "test", Tables: []openapi.PayloadsTable{}}
	{
		// The API omits the default name, so it must read back as "", never null, to match a config that resets it.
		pipeline, diags := PipelineFromAPIModel(t.Context(), base)
		assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
		assert.False(t, pipeline.ArtieUpdatedAtColumnName.IsNull())
		assert.Equal(t, "", pipeline.ArtieUpdatedAtColumnName.ValueString())
	}
	{
		base.AdvancedSettings.ArtieUpdatedAtColumnName = ptr("synced_at")
		pipeline, diags := PipelineFromAPIModel(t.Context(), base)
		assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
		assert.Equal(t, "synced_at", pipeline.ArtieUpdatedAtColumnName.ValueString())

		apiModel, diags := pipeline.ToAPIModel(t.Context())
		assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
		assert.Equal(t, "synced_at", *apiModel.AdvancedSettings.ArtieUpdatedAtColumnName)
	}
	{
		// Left out of the config on create, it's unknown and must be omitted so the API keeps its default.
		pipeline, diags := PipelineFromAPIModel(t.Context(), base)
		assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
		pipeline.ArtieUpdatedAtColumnName = types.StringUnknown()
		apiModel, diags := pipeline.ToAPIModel(t.Context())
		assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
		assert.Nil(t, apiModel.AdvancedSettings.ArtieUpdatedAtColumnName)
	}
}

func TestPipelineFromAPIModel_AutoStopDroppedTables(t *testing.T) {
	// The dashboard saves false by omitting the key, so omitted must read back as false, never null, or Terraform's
	// post-apply consistency check fails.
	base := openapi.PayloadsFullPipeline{Uuid: uuid.New(), Name: "test", Tables: []openapi.PayloadsTable{}}
	{
		pipeline, diags := PipelineFromAPIModel(t.Context(), base)
		assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
		assert.False(t, pipeline.AutoStopDroppedTables.IsNull())
		assert.False(t, pipeline.AutoStopDroppedTables.ValueBool())
	}
	{
		base.AdvancedSettings.AutoStopDroppedTables = ptr(true)
		pipeline, diags := PipelineFromAPIModel(t.Context(), base)
		assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
		assert.True(t, pipeline.AutoStopDroppedTables.ValueBool())
	}
}

func TestPipelineDynamoDBBackfillConfig(t *testing.T) {
	ctx := t.Context()
	tablesMap, mapDiags := types.MapValueFrom(ctx, types.ObjectType{AttrTypes: TableAttrTypes}, map[string]Table{})
	assert.False(t, mapDiags.HasError(), "unexpected diags: %v", mapDiags)

	stored := &openapi.PayloadsDynamoDBSnapshotConfig{
		Enabled:        ptr(true),
		Bucket:         ptr(""),
		OptionalFolder: ptr("exports"),
		ExportArn:      ptr("arn:aws:dynamodb:us-east-1:123456789012:table/orders/export/01700000000000-abcdef12"),
	}
	{
		// Not set on the pipeline: reads back null.
		model, diags := PipelineFromAPIModel(ctx, openapi.PayloadsFullPipeline{Uuid: uuid.New(), Tables: []openapi.PayloadsTable{}})
		assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
		assert.True(t, model.DynamoDBBackfillConfig.IsNull())
	}
	{
		// A config set in the dashboard reads back whole (maxParallelism is omitted at 0) and is sent back unchanged.
		model, diags := PipelineFromAPIModel(ctx, openapi.PayloadsFullPipeline{
			Uuid:             uuid.New(),
			Tables:           []openapi.PayloadsTable{},
			AdvancedSettings: openapi.PayloadsPipelineAdvancedSettings{DynamoDBBackfillConfig: stored},
		})
		assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
		assert.Equal(t, map[string]attr.Value{
			"enabled":         types.BoolValue(true),
			"bucket":          types.StringValue(""),
			"optional_folder": types.StringValue("exports"),
			"export_arn":      types.StringValue(*stored.ExportArn),
			"max_parallelism": types.Int64Value(0),
		}, model.DynamoDBBackfillConfig.Attributes())

		model.DestinationConfig = &PipelineDestinationConfig{}
		apiModel, diags := model.ToAPIModel(ctx)
		assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
		assert.Equal(t, &openapi.PayloadsDynamoDBSnapshotConfig{
			Enabled:        ptr(true),
			Bucket:         ptr(""),
			OptionalFolder: ptr("exports"),
			ExportArn:      stored.ExportArn,
			MaxParallelism: ptr(0),
		}, apiModel.AdvancedSettings.DynamoDBBackfillConfig)
	}
	{
		// Null or unknown isn't sent, so the API keeps the config it has.
		for _, value := range []types.Object{types.ObjectNull(DynamoDBBackfillConfigAttrTypes), types.ObjectUnknown(DynamoDBBackfillConfigAttrTypes)} {
			pipeline := Pipeline{Tables: tablesMap, DestinationConfig: &PipelineDestinationConfig{}, DynamoDBBackfillConfig: value}
			apiModel, diags := pipeline.ToAPIModel(ctx)
			assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
			assert.Nil(t, apiModel.AdvancedSettings.DynamoDBBackfillConfig)
		}
	}
	{
		// Turned off in Terraform: sent as disabled.
		value, diags := types.ObjectValue(DynamoDBBackfillConfigAttrTypes, map[string]attr.Value{
			"enabled":         types.BoolValue(false),
			"bucket":          types.StringValue(""),
			"optional_folder": types.StringValue(""),
			"export_arn":      types.StringValue(""),
			"max_parallelism": types.Int64Value(4),
		})
		assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
		pipeline := Pipeline{Tables: tablesMap, DestinationConfig: &PipelineDestinationConfig{}, DynamoDBBackfillConfig: value}
		apiModel, diags := pipeline.ToAPIModel(ctx)
		assert.False(t, diags.HasError(), "unexpected diags: %v", diags)
		assert.False(t, *apiModel.AdvancedSettings.DynamoDBBackfillConfig.Enabled)
		assert.Equal(t, 4, *apiModel.AdvancedSettings.DynamoDBBackfillConfig.MaxParallelism)
	}
}

func TestDynamoDBBackfillConfigValidate(t *testing.T) {
	cfg := func(enabled types.Bool, bucket, exportARN types.String) DynamoDBBackfillConfig {
		return DynamoDBBackfillConfig{Enabled: enabled, Bucket: bucket, ExportARN: exportARN}
	}
	empty := types.StringValue("")
	arn := types.StringValue("arn:aws:dynamodb:us-east-1:123456789012:table/orders/export/1")
	{
		// Enabled without an export ARN, with or without a bucket: nothing would start the export.
		assert.ErrorContains(t, cfg(types.BoolValue(true), empty, empty).Validate(), "needs `export_arn`")
		assert.ErrorContains(t, cfg(types.BoolValue(true), types.StringNull(), types.StringNull()).Validate(), "needs `export_arn`")
		assert.ErrorContains(t, cfg(types.BoolValue(true), types.StringValue("artie-exports"), empty).Validate(), "needs `export_arn`")
	}
	assert.NoError(t, cfg(types.BoolValue(true), empty, arn).Validate())
	assert.NoError(t, cfg(types.BoolValue(true), types.StringValue("artie-exports"), arn).Validate())
	assert.NoError(t, cfg(types.BoolValue(false), empty, empty).Validate())
	{
		// Known only at apply time: passes.
		assert.NoError(t, cfg(types.BoolValue(true), empty, types.StringUnknown()).Validate())
		assert.NoError(t, cfg(types.BoolUnknown(), empty, empty).Validate())
	}
}
