package provider

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// Expose the common builder on wrappers only to this test. Resource-specific
// plan checks still run separately in the complete mock lifecycle tests.
func (r *standardResource) inputBuilder() *standardResource { return r }

type mutationSample struct {
	Attribute string `json:"attribute"`
	Operation string `json:"operation"`
	Field     string `json:"field"`
	Value     any    `json:"value"`
}

// Check optional fields independently so two mutually exclusive arguments
// never have to occur together in a fixture. No requests are issued here.
// GraphQL.js checks each resulting value against the exact SDK input field.
func TestPublicMutationInputs(t *testing.T) {
	ctx := t.Context()
	var samples []mutationSample
	for _, newResource := range New("test")().Resources(ctx) {
		r := newResource()
		var meta resource.MetadataResponse
		r.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "linear"}, &meta)
		var schemaResp resource.SchemaResponse
		r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
		if schemaResp.Diagnostics.HasError() {
			t.Fatal(schemaResp.Diagnostics)
		}
		s := schemaResp.Schema
		base := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}
		if d := base.SetAttribute(ctx, path.Root("id"), "fixture"); d.HasError() {
			t.Fatal(d)
		}

		// The role mutation uses scalar arguments. Shared preferences build
		// their input from an introspected selection. Both are covered by
		// complete requests in the mock suite.
		switch r.(type) {
		case *userRoleResource, *viewPreferencesResource:
			continue
		}
		before := builderInputs(t, r, base)
		for name, a := range s.Attributes {
			if (!a.IsRequired() && !a.IsOptional()) || a.GetDeprecationMessage() != "" {
				continue
			}
			attr := meta.TypeName + "." + name
			plan := base
			if d := plan.SetAttribute(ctx, path.Root(name), sampleAttribute(t, attr, a)); d.HasError() {
				t.Fatalf("%s: %v", attr, d)
			}
			start := len(samples)
			for op, inputs := range builderInputs(t, r, plan) {
				for key, value := range changedInput(inputs, before[op]) {
					samples = append(samples, mutationSample{attr, op, key, value})
				}
			}
			if len(samples) == start {
				t.Errorf("%s is configurable but never changes a mutation input", attr)
			}
		}
	}
	if dir := os.Getenv("LINEAR_MOCK_CONTRACT_DIR"); dir != "" {
		data, err := json.Marshal(samples)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "inputs.json"), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func builderInputs(t *testing.T, r resource.Resource, state tfsdk.State) map[string]map[string]any {
	t.Helper()
	ctx := t.Context()
	if _, ok := r.(*workspaceSettingsResource); ok {
		var model workspaceSettingsModel
		if d := state.Get(ctx, &model); d.HasError() {
			t.Fatal(d)
		}
		in, err := model.input(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return map[string]map[string]any{"organizationUpdate": in}
	}
	b := r.(interface{ inputBuilder() *standardResource }).inputBuilder()
	model := b.newModel()
	if d := state.Get(ctx, model); d.HasError() {
		t.Fatal(d)
	}
	name := b.entity.name
	inputs := map[string]map[string]any{name + "Create": model.input(ctx, false)}
	if name != "emoji" && name != "integrationTemplate" {
		inputs[name+"Update"] = model.input(ctx, true)
	}
	return inputs
}

func sampleAttribute(t *testing.T, name string, a schema.Attribute) any {
	t.Helper()
	// Use public enum values and dates. All values are local test data.
	switch name {
	case "linear_team.private", "linear_team.scim_managed":
		return false
	case "linear_team.cycle_enabled_start_date", "linear_team.retired_at", "linear_workspace_label.retired_at", "linear_team_label.retired_at", "linear_project_label.retired_at", "linear_initiative_label.retired_at":
		return "2026-03-01T10:00:00Z"
	case "linear_team_label.group_type", "linear_workspace_label.group_type", "linear_initiative_label.group_type", "linear_project_label.group_type":
		return "multiSelect"
	case "linear_git_automation_state.event":
		return "merge"
	case "linear_email_intake_address.type":
		return "team"
	case "linear_release_pipeline.type":
		return "scheduled"
	case "linear_project_status.type", "linear_release_stage.type":
		return "started"
	case "linear_workspace_settings.default_feed_summary_schedule":
		return "weekly"
	case "linear_workspace_settings.initiative_update_reminders_day", "linear_workspace_settings.project_update_reminders_day":
		return "Monday"
	case "linear_integrations_settings.context_view_type":
		return "backlog"
	case "linear_time_schedule.entries":
		return []timeScheduleEntryModel{{
			StartsAt: types.StringValue("2026-03-01T10:00:00Z"),
			EndsAt:   types.StringValue("2026-03-01T11:00:00Z"),
			UserID:   types.StringValue("00000000-0000-4000-8000-000000000022"),
		}}
	}
	switch a := a.(type) {
	case schema.BoolAttribute:
		return true
	case schema.StringAttribute:
		if a.CustomType != nil {
			return "{}"
		}
		return "example"
	case schema.Float64Attribute:
		return float64(2)
	case schema.Int64Attribute:
		return int64(2)
	case schema.ListAttribute, schema.SetAttribute:
		return []string{"example"}
	default:
		t.Fatalf("%s needs an input sample for %T", name, a)
		return nil
	}
}
