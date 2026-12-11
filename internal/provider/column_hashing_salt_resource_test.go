package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestColumnHashingSaltValidator(t *testing.T) {
	var resp resource.SchemaResponse
	(&ColumnHashingSaltResource{}).Schema(t.Context(), resource.SchemaRequest{}, &resp)
	saltAttr, ok := resp.Schema.Attributes["salt"].(schema.StringAttribute)
	require.True(t, ok)

	validate := func(value types.String) bool {
		req := validator.StringRequest{Path: path.Root("salt"), ConfigValue: value}
		var res validator.StringResponse
		for _, v := range saltAttr.Validators {
			v.ValidateString(t.Context(), req, &res)
		}
		return !res.Diagnostics.HasError()
	}
	assert.True(t, validate(types.StringValue("my-salt")))
	assert.True(t, validate(types.StringNull()))
	// "" would be sent as no salt, and the API would generate one.
	assert.False(t, validate(types.StringValue("")))
}
