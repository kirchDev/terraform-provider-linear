package provider

import (
	"context"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Linear accepts RFC 3339 DateTime inputs and can return the same instant in
// UTC with a different fractional precision.
type dateTimeValidator struct{ allowRestore bool }

func (v dateTimeValidator) Description(context.Context) string {
	if v.allowRestore {
		return "An RFC 3339 timestamp or an empty string to restore."
	}
	return "An RFC 3339 timestamp."
}

func (v dateTimeValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v dateTimeValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	value := req.ConfigValue.ValueString()
	if v.allowRestore && value == "" {
		return
	}
	if _, err := time.Parse(time.RFC3339Nano, value); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid Linear date and time", v.Description(ctx))
	}
}

func timestampValue(current types.String, fromAPI *string) types.String {
	if fromAPI == nil {
		return keepCleared(current, types.StringNull())
	}
	want, wantErr := time.Parse(time.RFC3339Nano, current.ValueString())
	actual, actualErr := time.Parse(time.RFC3339Nano, *fromAPI)
	if wantErr == nil && actualErr == nil && want.Equal(actual) {
		return current
	}
	return types.StringValue(*fromAPI)
}

func putRetirement(in map[string]any, value types.String) {
	if value.IsNull() || value.IsUnknown() {
		return
	}
	if value.ValueString() == "" {
		in["retiredAt"] = nil
	} else {
		in["retiredAt"] = value.ValueString()
	}
}
