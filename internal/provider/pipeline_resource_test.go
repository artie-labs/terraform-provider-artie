package provider

import (
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"

	"terraform-provider-artie/internal/lib"
	"terraform-provider-artie/internal/openapi"
	"terraform-provider-artie/internal/provider/tfmodels"
)

func TestClearedRegexPlan(t *testing.T) {
	{
		// Left out while the other is set: cleared, so the old value in state isn't sent alongside the new one.
		planned, ok := clearedRegexPlan(types.StringNull(), types.StringValue("^billing\\."))
		assert.True(t, ok)
		assert.Equal(t, types.StringValue(""), planned)
	}
	{
		// Left out while the other is only known at apply time: unknown, so the plan can't change at apply.
		planned, ok := clearedRegexPlan(types.StringNull(), types.StringUnknown())
		assert.True(t, ok)
		assert.True(t, planned.IsUnknown())
	}
	{
		// Left out and the other isn't set or is cleared: the plan is left alone.
		_, ok := clearedRegexPlan(types.StringNull(), types.StringNull())
		assert.False(t, ok)
		_, ok = clearedRegexPlan(types.StringNull(), types.StringValue(""))
		assert.False(t, ok)
	}
	{
		// Set in the config: never overridden.
		_, ok := clearedRegexPlan(types.StringValue("^tmp_"), types.StringValue("^billing\\."))
		assert.False(t, ok)
		_, ok = clearedRegexPlan(types.StringValue(""), types.StringValue("^billing\\."))
		assert.False(t, ok)
	}
}

func TestPlannedPartitionBy(t *testing.T) {
	{
		// Left out on a time predicate: the granularity from state (e.g. set in the dashboard) is kept.
		assert.Equal(t, types.StringValue("monthly"), plannedPartitionBy(types.StringValue("time"), types.StringValue("monthly")))
	}
	{
		// No prior state: left to the API's default.
		assert.True(t, plannedPartitionBy(types.StringValue("time"), types.StringNull()).IsUnknown())
	}
	{
		// Switched to an integer predicate: dropped, since the API rejects partitionBy there.
		assert.True(t, plannedPartitionBy(types.StringValue("integer"), types.StringValue("monthly")).IsNull())
	}
	{
		// Partition type only known at apply time: the granularity from state is kept.
		assert.Equal(t, types.StringValue("monthly"), plannedPartitionBy(types.StringUnknown(), types.StringValue("monthly")))
	}
}

func TestStatusAfterUpdate(t *testing.T) {
	{
		status, ok := statusAfterUpdate(types.StringValue("paused"))
		assert.True(t, ok)
		assert.Equal(t, openapi.EnumsPipelineStatusPaused, status)
	}
	{
		status, ok := statusAfterUpdate(types.StringValue("transfer paused"))
		assert.True(t, ok)
		assert.Equal(t, openapi.EnumsPipelineStatusTransferPaused, status)
	}
	{
		// Left out: the pipeline is started instead.
		_, ok := statusAfterUpdate(types.StringNull())
		assert.False(t, ok)
	}
}

func TestPipelineSchemaMatchesModel_CursorColumn(t *testing.T) {
	ctx := t.Context()
	schemaResp := &resource.SchemaResponse{}
	(&PipelineResource{}).Schema(ctx, resource.SchemaRequest{}, schemaResp)

	apiModel := openapi.PayloadsFullPipeline{
		Uuid:             uuid.New(),
		Name:             "clickhouse-pipeline",
		SourceReaderUUID: lib.ToPtr(uuid.New()),
		DestinationUUID:  lib.ToPtr(uuid.New()),
		AdvancedSettings: openapi.PayloadsPipelineAdvancedSettings{
			FlushIntervalSeconds: lib.ToPtr(30),
			BufferRows:           lib.ToPtr(10000),
			FlushSizeKb:          lib.ToPtr(51200),
		},
		Tables: []openapi.PayloadsTable{
			{
				Uuid:   lib.ToPtr(uuid.New()),
				Name:   lib.ToPtr("events"),
				Schema: lib.ToPtr("analytics"),
				AdvancedSettings: &openapi.PayloadsTableAdvancedSettings{
					CursorColumn: lib.ToPtr("created_at"),
				},
			},
		},
	}

	model, diags := tfmodels.PipelineFromAPIModel(ctx, apiModel)
	assert.False(t, diags.HasError(), "unexpected diagnostics: %v", diags)

	state := tfsdk.State{
		Schema: schemaResp.Schema,
		Raw:    tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil),
	}
	setDiags := state.Set(ctx, &model)
	assert.False(t, setDiags.HasError(), "unexpected set diagnostics: %v", setDiags)

	var readBack tfmodels.Pipeline
	getDiags := state.Get(ctx, &readBack)
	assert.False(t, getDiags.HasError(), "unexpected get diagnostics: %v", getDiags)

	var tables map[string]tfmodels.Table
	elemDiags := readBack.Tables.ElementsAs(ctx, &tables, false)
	assert.False(t, elemDiags.HasError(), "unexpected elements diagnostics: %v", elemDiags)
	assert.Equal(t, types.StringValue("created_at"), tables["analytics.events"].CursorColumn)
}

func TestMaxConcurrentSnapshotsPlan(t *testing.T) {
	schemaResp := &resource.SchemaResponse{}
	(&PipelineResource{}).Schema(t.Context(), resource.SchemaRequest{}, schemaResp)
	attr, ok := schemaResp.Schema.Attributes["max_concurrent_snapshots"].(schema.Int64Attribute)
	assert.True(t, ok)
	// An existing pipeline: the modifiers do nothing while the whole resource state is null.
	priorState := tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(t.Context()), nil)}
	assert.False(t, priorState.SetAttribute(t.Context(), path.Root("name"), "p").HasError())
	plan := func(state types.Int64) types.Int64 {
		req := planmodifier.Int64Request{State: priorState, StateValue: state, PlanValue: types.Int64Unknown(), ConfigValue: types.Int64Null()}
		resp := &planmodifier.Int64Response{PlanValue: req.PlanValue}
		for _, m := range attr.PlanModifiers {
			m.PlanModifyInt64(t.Context(), req, resp)
		}
		return resp.PlanValue
	}
	// Left out of the config, it keeps the value in state.
	assert.Equal(t, types.Int64Value(0), plan(types.Int64Value(0)))
	// State from before 0 was read back can be null; the API will return 0, so it must stay unknown.
	assert.True(t, plan(types.Int64Null()).IsUnknown())
}

func TestPipelineTableMSMFlushCount(t *testing.T) {
	ctx := t.Context()
	schemaResp := &resource.SchemaResponse{}
	(&PipelineResource{}).Schema(ctx, resource.SchemaRequest{}, schemaResp)

	tablesAttr, ok := schemaResp.Schema.Attributes["tables"].(schema.MapNestedAttribute)
	assert.True(t, ok)
	attr, ok := tablesAttr.NestedObject.Attributes["msm_flush_count"].(schema.Int64Attribute)
	assert.True(t, ok)

	{
		// Schema and model round-trip through tfsdk.State.
		apiModel := openapi.PayloadsFullPipeline{
			Uuid:             uuid.New(),
			Name:             "msm-pipeline",
			SourceReaderUUID: lib.ToPtr(uuid.New()),
			DestinationUUID:  lib.ToPtr(uuid.New()),
			AdvancedSettings: openapi.PayloadsPipelineAdvancedSettings{
				FlushIntervalSeconds: lib.ToPtr(30),
				BufferRows:           lib.ToPtr(10000),
				FlushSizeKb:          lib.ToPtr(51200),
			},
			Tables: []openapi.PayloadsTable{
				{
					Uuid:   lib.ToPtr(uuid.New()),
					Name:   lib.ToPtr("events"),
					Schema: lib.ToPtr("public"),
					AdvancedSettings: &openapi.PayloadsTableAdvancedSettings{
						MsmFlushCount: lib.ToPtr(4),
					},
				},
			},
		}

		model, diags := tfmodels.PipelineFromAPIModel(ctx, apiModel)
		assert.False(t, diags.HasError(), "unexpected diagnostics: %v", diags)

		state := tfsdk.State{
			Schema: schemaResp.Schema,
			Raw:    tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil),
		}
		assert.False(t, state.Set(ctx, &model).HasError())

		var readBack tfmodels.Pipeline
		assert.False(t, state.Get(ctx, &readBack).HasError())

		var tables map[string]tfmodels.Table
		assert.False(t, readBack.Tables.ElementsAs(ctx, &tables, false).HasError())
		assert.Equal(t, types.Int64Value(4), tables["public.events"].MSMFlushCount)
	}
	{
		// Validator accepts 0 and positive values, rejects negative values.
		validate := func(val int64) bool {
			req := validator.Int64Request{
				Path:        path.Root("tables").AtMapKey("public.events").AtName("msm_flush_count"),
				ConfigValue: types.Int64Value(val),
			}
			resp := &validator.Int64Response{}
			for _, v := range attr.Validators {
				v.ValidateInt64(ctx, req, resp)
			}
			return resp.Diagnostics.HasError()
		}
		assert.False(t, validate(0))
		assert.False(t, validate(3))
		assert.True(t, validate(-1))
	}
	{
		// Plan modifier preserves non-null state and keeps null state unknown for upgrade compatibility.
		priorState := tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)}
		assert.False(t, priorState.SetAttribute(ctx, path.Root("name"), "p").HasError())
		plan := func(state types.Int64) types.Int64 {
			req := planmodifier.Int64Request{State: priorState, StateValue: state, PlanValue: types.Int64Unknown(), ConfigValue: types.Int64Null()}
			resp := &planmodifier.Int64Response{PlanValue: req.PlanValue}
			for _, m := range attr.PlanModifiers {
				m.PlanModifyInt64(ctx, req, resp)
			}
			return resp.PlanValue
		}
		assert.Equal(t, types.Int64Value(0), plan(types.Int64Value(0)))
		assert.Equal(t, types.Int64Value(4), plan(types.Int64Value(4)))
		assert.True(t, plan(types.Int64Null()).IsUnknown())
	}
}
