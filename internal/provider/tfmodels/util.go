package tfmodels

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	"terraform-provider-artie/internal/lib"
)

func parseUUID(value types.String) (uuid.UUID, diag.Diagnostics) {
	if value.ValueString() == "" {
		return uuid.UUID{}, []diag.Diagnostic{diag.NewErrorDiagnostic("UUID is empty", "")}
	}

	u, err := uuid.Parse(value.ValueString())
	if err != nil {
		return uuid.UUID{}, []diag.Diagnostic{diag.NewErrorDiagnostic("Unable to parse UUID", fmt.Sprintf("value: %q", value.ValueString()))}
	}

	return u, nil
}

func parseOptionalUUID(value types.String) (*uuid.UUID, diag.Diagnostics) {
	if value.ValueString() == "" {
		return nil, nil
	}

	u, diags := parseUUID(value)
	if diags.HasError() {
		return nil, diags
	}

	return &u, diags
}

func optionalUUIDToStringValue(value *uuid.UUID) types.String {
	if value == nil {
		return types.StringValue("")
	}
	return types.StringValue(value.String())
}

func parseOptionalList[T any](ctx context.Context, value types.List) (*[]T, diag.Diagnostics) {
	if value.IsNull() || value.IsUnknown() {
		return nil, nil
	}

	elements := make([]T, 0, len(value.Elements()))
	diags := value.ElementsAs(ctx, &elements, false)

	return &elements, diags
}

func parseList[T any](ctx context.Context, value types.List) ([]T, diag.Diagnostics) {
	if value.IsNull() || value.IsUnknown() {
		return nil, nil
	}

	elements := make([]T, 0, len(value.Elements()))
	diags := value.ElementsAs(ctx, &elements, false)

	return elements, diags
}

func parseOptionalSet[T any](ctx context.Context, value types.Set) (*[]T, diag.Diagnostics) {
	if value.IsNull() {
		return nil, nil
	}
	if value.IsUnknown() {
		return nil, nil
	}

	elements := make([]T, 0, len(value.Elements()))
	diags := value.ElementsAs(ctx, &elements, false)

	return &elements, diags
}

// optionalStringListToListValue converts a pointer to a slice of strings to a Terraform List value.
// If the pointer is nil, it returns an empty list rather than a null list.
func optionalStringListToListValue(ctx context.Context, value *[]string) (types.List, diag.Diagnostics) {
	if value == nil {
		return types.ListValueFrom(ctx, types.StringType, []types.String{})
	}

	return types.ListValueFrom(ctx, types.StringType, *value)
}

// optionalStringListToSetValue converts a pointer to a slice of strings to a Terraform Set value.
// If the pointer is nil, it returns an empty set rather than a null set.
func optionalStringListToSetValue(ctx context.Context, value *[]string) (types.Set, diag.Diagnostics) {
	if value == nil {
		return types.SetValueFrom(ctx, types.StringType, []types.String{})
	}

	return types.SetValueFrom(ctx, types.StringType, *value)
}

func parseOptionalObject[T any](ctx context.Context, value *types.Object) (*T, diag.Diagnostics) {
	if value.IsNull() || value.IsUnknown() {
		return nil, nil
	}

	var t T
	diags := value.As(ctx, &t, basetypes.ObjectAsOptions{
		UnhandledNullAsEmpty:    true,
		UnhandledUnknownAsEmpty: true,
	})

	return &t, diags
}

// boolPointerValueOrFalse converts a *bool from the API into a Terraform Bool, treating nil
// as false rather than null. The API stores these "absent means off" toggles as nil when
// false, so this lets an explicit `false` round-trip without a post-apply consistency error.
func boolPointerValueOrFalse(value *bool) types.Bool {
	if value == nil {
		return types.BoolValue(false)
	}
	return types.BoolValue(*value)
}

// IsKnownAndEmpty returns true if the value is known (not null/unknown) and is an empty string.
func IsKnownAndEmpty(value types.String) bool {
	return !value.IsUnknown() && value.ValueString() == ""
}

// IsKnownAndNonEmpty returns true if the value is known (not null/unknown) and is a non-empty string.
func IsKnownAndNonEmpty(value types.String) bool {
	return !value.IsUnknown() && value.ValueString() != ""
}

// IsKnown returns true if the value is neither null nor unknown.
func IsKnown[T attr.Value](value T) bool {
	return !value.IsNull() && !value.IsUnknown()
}

// IsExplicitlyTrue returns true if the value is explicitly set (not null/unknown) and is true.
func IsExplicitlyTrue(value types.Bool) bool {
	return IsKnown(value) && value.ValueBool()
}

// IsExplicitlyFalse returns true if the value is explicitly set (not null/unknown) and is false.
func IsExplicitlyFalse(value types.Bool) bool {
	return IsKnown(value) && !value.ValueBool()
}

// nonEmptyStringPointer returns nil for a null, unknown, or empty string, so the field is omitted from the request body
// the same way the hand-written client's `omitempty` tags did.
func nonEmptyStringPointer(value types.String) *string {
	if value.ValueString() == "" {
		return nil
	}
	return value.ValueStringPointer()
}

// nonEmptyStringValue is the inverse of nonEmptyStringPointer: nil or empty reads back as null.
func nonEmptyStringValue(value *string) types.String {
	if lib.RemovePtr(value) == "" {
		return types.StringNull()
	}
	return types.StringValue(*value)
}

// int64ToIntPointer converts a Terraform Int64 to the *int the OpenAPI client uses, returning nil for null or unknown.
func int64ToIntPointer(value types.Int64) *int {
	if value.IsNull() || value.IsUnknown() {
		return nil
	}
	return lib.ToPtr(int(value.ValueInt64()))
}

// boolPointer returns nil for null or unknown, so a setting left out of the config is omitted from the request and the
// API applies its default. [types.Bool.ValueBoolPointer] would send false for unknown.
func boolPointer(value types.Bool) *bool {
	if value.IsUnknown() {
		return nil
	}
	return value.ValueBoolPointer()
}

// stringPointer is [boolPointer] for strings. [types.String.ValueStringPointer] would send "" for unknown.
func stringPointer(value types.String) *string {
	if value.IsUnknown() {
		return nil
	}
	return value.ValueStringPointer()
}
