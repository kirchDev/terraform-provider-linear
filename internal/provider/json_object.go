package provider

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// Normalized compares documents semantically. GraphQL's JSONObject and input
// object types also require an object at the top level, even for an empty one.
type jsonObjectValidator struct{ roles []string }

func (jsonObjectValidator) Description(context.Context) string {
	return "Supply a JSON object. Use {} for an empty object."
}

func (v jsonObjectValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v jsonObjectValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal([]byte(req.ConfigValue.ValueString()), &object); err != nil || object == nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Expected a JSON object", v.Description(ctx))
		return
	}
	if len(v.roles) == 0 {
		return
	}
	for key, raw := range object {
		if string(raw) == "null" {
			continue
		}
		var role string
		if err := json.Unmarshal(raw, &role); err != nil || !slices.Contains(v.roles, role) {
			resp.Diagnostics.AddAttributeError(req.Path, "Invalid Linear security role", "Use one of "+strings.Join(v.roles, ", ")+" for "+key+".")
		}
	}
}

// Team and workspace role policies and authentication settings are typed
// input objects. Linear returns them with defaults for additional keys. Only
// compare fields already present in the plan or prior state. Imports have no
// prior key set, so their first read returns the whole object.
func selectedSettings(current jsontypes.Normalized, raw json.RawMessage) jsontypes.Normalized {
	if current.IsNull() || current.IsUnknown() {
		return jsonAttr(raw)
	}
	var wanted, live map[string]json.RawMessage
	if json.Unmarshal([]byte(current.ValueString()), &wanted) != nil || wanted == nil ||
		json.Unmarshal(raw, &live) != nil || live == nil {
		return jsonAttr(raw)
	}
	for key := range live {
		if _, ok := wanted[key]; !ok {
			delete(live, key)
		}
	}
	selected, err := json.Marshal(live)
	if err != nil {
		return jsonAttr(raw)
	}
	return jsonAttr(selected)
}

// The historical IP restriction input is a list of typed records, unlike
// the workspace's other JSON settings.
type ipRestrictionsValidator struct{}

func (ipRestrictionsValidator) Description(context.Context) string {
	return "Supply a JSON array of IP restriction objects."
}

func (v ipRestrictionsValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v ipRestrictionsValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	var rows []map[string]json.RawMessage
	if err := json.Unmarshal([]byte(req.ConfigValue.ValueString()), &rows); err != nil || rows == nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Expected IP restrictions", v.Description(ctx))
	}
}
