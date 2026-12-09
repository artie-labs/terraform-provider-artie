package provider

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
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
	stored      openapi.PayloadsFullPipeline
	updateCalls []map[string]any
}

func (f *fakePipelineAPI) handler(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasPrefix(req.URL.Path, "/pipelines/validate-unsaved-"):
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
	update := func(api *fakePipelineAPI, planned tfmodels.Pipeline) tfsdk.State {
		server := httptest.NewServer(api.handler(t))
		t.Cleanup(server.Close)
		client, err := openapi.NewClientWithResponses(server.URL)
		assert.NoError(t, err)

		plan := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}
		assert.False(t, plan.Set(ctx, &planned).HasError())
		resp := &resource.UpdateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}}
		(&PipelineResource{client: client}).Update(ctx, resource.UpdateRequest{Plan: plan}, resp)
		assert.False(t, resp.Diagnostics.HasError(), "unexpected diagnostics: %v", resp.Diagnostics)
		return resp.State
	}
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
		// Another setting changes while the block is left out: the planned (prior) config is sent back unchanged and
		// the state after apply matches the state before it.
		api := newAPI()
		priorState, planned := toState(api)
		planned.Name = types.StringValue("DynamoDB to Databricks (staging)")
		newState := update(api, planned)

		assert.Len(t, api.updateCalls, 1)
		sent, ok := sentDynamoDBBackfillConfig(t, api.updateCalls[0])
		assert.True(t, ok)
		assert.Equal(t, map[string]any{
			"enabled":        true,
			"bucket":         "",
			"optionalFolder": "",
			"exportArn":      *setInUI.ExportArn,
			"maxParallelism": float64(0),
		}, sent)
		assert.Equal(t, setInUI.ExportArn, api.stored.AdvancedSettings.DynamoDBBackfillConfig.ExportArn)

		var before, after types.Object
		assert.False(t, priorState.GetAttribute(ctx, path.Root("dynamodb_backfill_config"), &before).HasError())
		assert.False(t, newState.GetAttribute(ctx, path.Root("dynamodb_backfill_config"), &after).HasError())
		assert.Equal(t, before, after)
	}
	{
		// Planned as unknown (no prior value to keep): nothing is sent, and the stored config is read back.
		api := newAPI()
		_, planned := toState(api)
		planned.DynamoDBBackfillConfig = types.ObjectUnknown(tfmodels.DynamoDBBackfillConfigAttrTypes)
		newState := update(api, planned)

		_, ok := sentDynamoDBBackfillConfig(t, api.updateCalls[0])
		assert.False(t, ok, "dynamoDBBackfillConfig should be left out of the request")
		var after tfmodels.DynamoDBBackfillConfig
		assert.False(t, newState.GetAttribute(ctx, path.Root("dynamodb_backfill_config"), &after).HasError())
		assert.Equal(t, types.StringValue(*setInUI.ExportArn), after.ExportARN)
		assert.True(t, after.Enabled.ValueBool())
	}
}
