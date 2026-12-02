package provider

import (
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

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

func TestPipelineResource_ColumnFilterSchemaDefaultsToEmptySet(t *testing.T) {
	ctx := t.Context()
	r := &PipelineResource{}
	var schemaResp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError())

	tablesAttr, ok := schemaResp.Schema.Attributes["tables"].(schema.MapNestedAttribute)
	require.True(t, ok)

	for _, attrName := range []string{"columns_to_exclude", "columns_to_include", "columns_to_hash", "columns_to_encrypt"} {
		setAttr, ok := tablesAttr.NestedObject.Attributes[attrName].(schema.SetAttribute)
		require.True(t, ok, "%s should be a schema.SetAttribute", attrName)
		assert.True(t, setAttr.Optional, "%s should be Optional", attrName)
		assert.True(t, setAttr.Computed, "%s should be Computed", attrName)
		assert.Equal(t, types.StringType, setAttr.ElementType, "%s should have StringType elements", attrName)
		assert.Empty(t, setAttr.PlanModifiers, "%s should not retain stale state via plan modifiers", attrName)
		require.NotNil(t, setAttr.Default, "%s should have a default empty set", attrName)

		var defResp defaults.SetResponse
		setAttr.Default.DefaultSet(ctx, defaults.SetRequest{}, &defResp)
		require.False(t, defResp.Diagnostics.HasError())
		assert.False(t, defResp.PlanValue.IsNull(), "%s default should not be null", attrName)
		assert.Empty(t, defResp.PlanValue.Elements(), "%s default should be empty", attrName)
	}
}

func TestPipelineResource_ValidateConfig_ColumnFilters(t *testing.T) {
	ctx := t.Context()
	r := &PipelineResource{}
	var schemaResp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError())

	validate := func(t *testing.T, exclude, include types.Set) resource.ValidateConfigResponse {
		t.Helper()
		tableObj, diags := types.ObjectValueFrom(ctx, tfmodels.TableAttrTypes, tfmodels.Table{
			Name:                types.StringValue("users"),
			Schema:              types.StringValue("public"),
			ExcludeColumns:      exclude,
			IncludeColumns:      include,
			PrimaryKeysOverride: types.ListNull(types.StringType),
			ColumnsToHash:       types.SetNull(types.StringType),
			ColumnsToCompress:   types.ListNull(types.StringType),
			ColumnsToEncrypt:    types.SetNull(types.StringType),
			MergePredicates:     types.ListNull(types.ObjectType{AttrTypes: tfmodels.MergePredicateAttrTypes}),
			SoftPartitioning:    types.ObjectNull(tfmodels.SoftPartitioningAttrTypes),
		})
		require.False(t, diags.HasError(), "unexpected diagnostics: %v", diags)

		tablesMap, diags := types.MapValue(
			types.ObjectType{AttrTypes: tfmodels.TableAttrTypes},
			map[string]attr.Value{"public.users": tableObj},
		)
		require.False(t, diags.HasError(), "unexpected diagnostics: %v", diags)

		state := tfsdk.State{
			Schema: schemaResp.Schema,
			Raw:    tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil),
		}
		diags = state.Set(ctx, tfmodels.Pipeline{
			Name:             types.StringValue("test-pipeline"),
			SourceReaderUUID: types.StringValue("00000000-0000-0000-0000-000000000001"),
			DestinationUUID:  types.StringValue("00000000-0000-0000-0000-000000000002"),
			Tables:           tablesMap,
			FlushConfig: types.ObjectNull(map[string]attr.Type{
				"flush_interval_seconds": types.Int64Type,
				"buffer_rows":            types.Int64Type,
				"flush_size_kb":          types.Int64Type,
			}),
			StaticColumns: types.ListNull(types.ObjectType{AttrTypes: tfmodels.StaticColumnAttrTypes}),
		})
		require.False(t, diags.HasError(), "unexpected diagnostics: %v", diags)

		var resp resource.ValidateConfigResponse
		r.ValidateConfig(ctx, resource.ValidateConfigRequest{
			Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: state.Raw},
		}, &resp)
		return resp
	}

	nonEmptyA := types.SetValueMust(types.StringType, []attr.Value{types.StringValue("col_a")})
	nonEmptyB := types.SetValueMust(types.StringType, []attr.Value{types.StringValue("col_b")})
	emptySet := types.SetValueMust(types.StringType, []attr.Value{})
	nullSet := types.SetNull(types.StringType)
	unknownSet := types.SetUnknown(types.StringType)

	{
		// Both non-empty: rejected.
		resp := validate(t, nonEmptyA, nonEmptyB)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "public.users")
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "columns_to_exclude")
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "columns_to_include")
	}
	{
		// Only exclude set (include omitted / null): allowed.
		resp := validate(t, nonEmptyA, nullSet)
		assert.False(t, resp.Diagnostics.HasError(), "unexpected diagnostics: %v", resp.Diagnostics)
	}
	{
		// Only include set (exclude omitted / null, e.g. switching from exclude to include): allowed.
		resp := validate(t, nullSet, nonEmptyB)
		assert.False(t, resp.Diagnostics.HasError(), "unexpected diagnostics: %v", resp.Diagnostics)
	}
	{
		// One non-empty, the other explicitly empty: allowed.
		resp := validate(t, emptySet, nonEmptyB)
		assert.False(t, resp.Diagnostics.HasError(), "unexpected diagnostics: %v", resp.Diagnostics)
	}
	{
		// One non-empty, the other unknown during plan: allowed.
		resp := validate(t, nonEmptyA, unknownSet)
		assert.False(t, resp.Diagnostics.HasError(), "unexpected diagnostics: %v", resp.Diagnostics)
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
