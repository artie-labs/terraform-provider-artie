package provider

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"

	"terraform-provider-artie/internal/lib"
	"terraform-provider-artie/internal/openapi"
	"terraform-provider-artie/internal/provider/tfmodels"
)

// fakePipelineAPI stores one pipeline and applies updates the way the dashboard does: a left-out
// dynamoDBBackfillConfig keeps the stored one, a sent one replaces it.
type fakePipelineAPI struct {
	stored              openapi.PayloadsFullPipeline
	updateCalls         []map[string]any
	validateSourceCalls []map[string]any
}

func (f *fakePipelineAPI) handler(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case req.URL.Path == "/pipelines/validate-unsaved-source":
			var raw map[string]any
			assert.NoError(t, json.NewDecoder(req.Body).Decode(&raw))
			f.validateSourceCalls = append(f.validateSourceCalls, raw)
			_, _ = w.Write([]byte(`{}`))
		case req.URL.Path == "/pipelines/validate-unsaved-destination":
			_, _ = w.Write([]byte(`{}`))
		case strings.HasSuffix(req.URL.Path, "/start"):
			_, _ = w.Write([]byte(`{}`))
		case req.Method == http.MethodPost && req.URL.Path == "/pipelines/"+f.stored.Uuid.String():
			var raw map[string]any
			var body openapi.RouterPipelineUpdateRequest
			dec := json.NewDecoder(req.Body)
			assert.NoError(t, dec.Decode(&raw))
			encoded, err := json.Marshal(raw)
			assert.NoError(t, err)
			assert.NoError(t, json.Unmarshal(encoded, &body))
			f.updateCalls = append(f.updateCalls, raw)
			f.stored.Name = lib.RemovePtr(body.Pipeline.Name)
			if body.Pipeline.AdvancedSettings != nil && body.Pipeline.AdvancedSettings.DynamoDBBackfillConfig != nil {
				f.stored.AdvancedSettings.DynamoDBBackfillConfig = body.Pipeline.AdvancedSettings.DynamoDBBackfillConfig
			}
			assert.NoError(t, json.NewEncoder(w).Encode(f.stored))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}
}

func sentDynamoDBBackfillConfig(t *testing.T, body map[string]any) (any, bool) {
	pipeline, ok := body["pipeline"].(map[string]any)
	assert.True(t, ok)
	settings, ok := pipeline["advancedSettings"].(map[string]any)
	assert.True(t, ok)
	cfg, ok := settings["dynamoDBBackfillConfig"]
	return cfg, ok
}

func TestPipelineDynamoDBBackfillConfigSetOutsideTerraform(t *testing.T) {
	ctx := t.Context()
	schemaResp := &resource.SchemaResponse{}
	(&PipelineResource{}).Schema(ctx, resource.SchemaRequest{}, schemaResp)
	s := schemaResp.Schema

	setInUI := &openapi.PayloadsDynamoDBSnapshotConfig{
		Enabled:        lib.ToPtr(true),
		Bucket:         lib.ToPtr(""),
		OptionalFolder: lib.ToPtr(""),
		ExportArn:      lib.ToPtr("arn:aws:dynamodb:us-east-1:123456789012:table/orders/export/01700000000000-abcdef12"),
	}
	newAPI := func() *fakePipelineAPI {
		return &fakePipelineAPI{stored: openapi.PayloadsFullPipeline{
			Uuid:             uuid.New(),
			Name:             "DynamoDB to Databricks",
			SourceReaderUUID: lib.ToPtr(uuid.New()),
			DestinationUUID:  lib.ToPtr(uuid.New()),
			DataPlaneName:    "aws-us-east-1",
			Tables:           []openapi.PayloadsTable{},
			AdvancedSettings: openapi.PayloadsPipelineAdvancedSettings{
				FlushIntervalSeconds:   lib.ToPtr(30),
				BufferRows:             lib.ToPtr(10000),
				FlushSizeKb:            lib.ToPtr(51200),
				DynamoDBBackfillConfig: setInUI,
			},
		}}
	}
	toState := func(api *fakePipelineAPI) (tfsdk.State, tfmodels.Pipeline) {
		model, diags := tfmodels.PipelineFromAPIModel(ctx, api.stored)
		assert.False(t, diags.HasError(), "unexpected diagnostics: %v", diags)
		state := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}
		setDiags := state.Set(ctx, &model)
		assert.False(t, setDiags.HasError(), "unexpected set diagnostics: %v", setDiags)
		return state, model
	}
	// update applies planned, with configured as the config's dynamodb_backfill_config (the rest of the config isn't read).
	update := func(api *fakePipelineAPI, planned tfmodels.Pipeline, configured types.Object) tfsdk.State {
		server := httptest.NewServer(api.handler(t))
		t.Cleanup(server.Close)
		client, err := openapi.NewClientWithResponses(server.URL)
		assert.NoError(t, err)

		plan := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}
		assert.False(t, plan.Set(ctx, &planned).HasError())
		configAsPlan := tfsdk.Plan{Schema: s, Raw: plan.Raw.Copy()}
		assert.False(t, configAsPlan.SetAttribute(ctx, path.Root("dynamodb_backfill_config"), configured).HasError())
		config := tfsdk.Config{Schema: s, Raw: configAsPlan.Raw}
		resp := &resource.UpdateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}}
		(&PipelineResource{client: client}).Update(ctx, resource.UpdateRequest{Config: config, Plan: plan}, resp)
		assert.False(t, resp.Diagnostics.HasError(), "unexpected diagnostics: %v", resp.Diagnostics)
		return resp.State
	}
	leftOut := types.ObjectNull(tfmodels.DynamoDBBackfillConfigAttrTypes)
	{
		// Left out of the config: the plan keeps the value from state, so there's no diff.
		attribute, ok := s.Attributes["dynamodb_backfill_config"].(schema.SingleNestedAttribute)
		assert.True(t, ok)
		priorState, prior := toState(newAPI())
		req := planmodifier.ObjectRequest{
			Path:        path.Root("dynamodb_backfill_config"),
			State:       priorState,
			ConfigValue: types.ObjectNull(tfmodels.DynamoDBBackfillConfigAttrTypes),
			StateValue:  prior.DynamoDBBackfillConfig,
			PlanValue:   types.ObjectUnknown(tfmodels.DynamoDBBackfillConfigAttrTypes),
		}
		resp := &planmodifier.ObjectResponse{PlanValue: req.PlanValue}
		for _, modifier := range attribute.ObjectPlanModifiers() {
			modifier.PlanModifyObject(ctx, req, resp)
		}
		assert.Equal(t, prior.DynamoDBBackfillConfig, resp.PlanValue)
	}
	{
		// Another setting changes while the block is left out: the config isn't sent, to the update or to the source
		// check, and the state after apply matches the state before it.
		api := newAPI()
		priorState, planned := toState(api)
		planned.Name = types.StringValue("DynamoDB to Databricks (staging)")
		newState := update(api, planned, leftOut)

		assert.Len(t, api.updateCalls, 1)
		_, ok := sentDynamoDBBackfillConfig(t, api.updateCalls[0])
		assert.False(t, ok, "dynamoDBBackfillConfig should be left out of the update")
		assert.Len(t, api.validateSourceCalls, 1)
		assert.NotContains(t, api.validateSourceCalls[0], "dynamoDBBackfillConfig")
		assert.Equal(t, setInUI, api.stored.AdvancedSettings.DynamoDBBackfillConfig)

		var before, after types.Object
		assert.False(t, priorState.GetAttribute(ctx, path.Root("dynamodb_backfill_config"), &before).HasError())
		assert.False(t, newState.GetAttribute(ctx, path.Root("dynamodb_backfill_config"), &after).HasError())
		assert.Equal(t, before, after)
	}
	{
		// Changed in the dashboard after the plan: the stale planned value isn't sent, so the change is kept.
		api := newAPI()
		_, planned := toState(api)
		changed := *setInUI
		changed.ExportArn = lib.ToPtr("arn:aws:dynamodb:us-east-1:123456789012:table/orders/export/01800000000000-fedcba98")
		api.stored.AdvancedSettings.DynamoDBBackfillConfig = &changed
		newState := update(api, planned, leftOut)
		assert.Equal(t, changed.ExportArn, api.stored.AdvancedSettings.DynamoDBBackfillConfig.ExportArn)
		// The state takes the dashboard's value, not the plan's. Terraform then reports the difference as an
		// inconsistent result, without undoing the change.
		var after tfmodels.DynamoDBBackfillConfig
		assert.False(t, newState.GetAttribute(ctx, path.Root("dynamodb_backfill_config"), &after).HasError())
		assert.Equal(t, types.StringValue(*changed.ExportArn), after.ExportARN)
	}
	{
		// No config on the pipeline and none in Terraform: the plan is null, nothing is sent, and it reads back null.
		api := newAPI()
		api.stored.AdvancedSettings.DynamoDBBackfillConfig = nil
		_, planned := toState(api)
		assert.True(t, planned.DynamoDBBackfillConfig.IsNull())
		newState := update(api, planned, leftOut)

		_, ok := sentDynamoDBBackfillConfig(t, api.updateCalls[0])
		assert.False(t, ok)
		var after types.Object
		assert.False(t, newState.GetAttribute(ctx, path.Root("dynamodb_backfill_config"), &after).HasError())
		assert.True(t, after.IsNull())
	}
	{
		// Set in Terraform: every field is sent, to the update and to the source check.
		api := newAPI()
		_, planned := toState(api)
		configured, diags := types.ObjectValue(tfmodels.DynamoDBBackfillConfigAttrTypes, map[string]attr.Value{
			"enabled":         types.BoolValue(true),
			"bucket":          types.StringValue(""),
			"optional_folder": types.StringValue(""),
			"export_arn":      types.StringValue("arn:aws:dynamodb:us-east-1:123456789012:table/orders/export/01900000000000-01234567"),
			"max_parallelism": types.Int64Value(4),
		})
		assert.False(t, diags.HasError())
		planned.DynamoDBBackfillConfig = configured
		update(api, planned, configured)

		want := map[string]any{
			"enabled":        true,
			"bucket":         "",
			"optionalFolder": "",
			"exportArn":      "arn:aws:dynamodb:us-east-1:123456789012:table/orders/export/01900000000000-01234567",
			"maxParallelism": float64(4),
		}
		sent, ok := sentDynamoDBBackfillConfig(t, api.updateCalls[0])
		assert.True(t, ok)
		assert.Equal(t, want, sent)
		assert.Equal(t, want, api.validateSourceCalls[0]["dynamoDBBackfillConfig"])
		assert.Equal(t, 4, *api.stored.AdvancedSettings.DynamoDBBackfillConfig.MaxParallelism)
	}
}
