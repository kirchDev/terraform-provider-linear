package provider

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestManagedPreferenceKeys(t *testing.T) {
	for _, jsonText := range []string{`null`, `[]`, `{"bad } mutation {":true}`, `{"__typename":"x"}`} {
		if _, err := managedPreferenceKeys(jsontypes.NewNormalizedValue(jsonText)); err == nil {
			t.Errorf("accepted %s", jsonText)
		}
	}
	keys, err := managedPreferenceKeys(jsontypes.NewNormalizedValue(`{"projectLabelGroupColumns":[],"layout":"board","initiativeLabelGroupColumns":[]}`))
	if err != nil || strings.Join(keys, " ") != "initiativeLabelGroupColumns { id active } layout projectLabelGroupColumns { id active }" {
		t.Fatalf("selection = %v, %v", keys, err)
	}
}

func TestViewPreferencesReadDoesNotAdoptAReplacement(t *testing.T) {
	for _, body := range []string{
		`{"data":{"customView":{"id":"view"}}}`,
		`{"data":{"customView":{"id":"view","organizationViewPreferences":{"type":"organization","id":"other","viewType":"customView"}}}}`,
		`{"data":{"customView":{"id":"view","organizationViewPreferences":{"type":"user","id":"a","viewType":"customView"}}}}`,
	} {
		c := graphqlServer(t, func(mockRequest) string { return body })
		m := viewPreferencesModel{ID: types.StringValue("a"), CustomViewID: types.StringValue("view")}
		err := (&viewPreferencesResource{client: c}).refresh(t.Context(), &m)
		if err == nil || errors.Is(err, errConfirmedAbsent) || m.ID.ValueString() != "a" {
			t.Fatalf("response %s, error %v, state %+v", body, err, m)
		}
	}
}

func TestAccViewPreferencesNestedColumns(t *testing.T) {
	mock := newLinearMock()
	srv := mock.server(t)
	config := func(group string, active bool) string {
		return providerConfig(srv.URL) + fmt.Sprintf(`
resource "linear_view_preferences" "test" {
  custom_view_id = "00000000-0000-4000-8000-000000000001"
  view_type = "customView"
  preferences_json = jsonencode({
    layout = "board"
    projectLabelGroupColumns = [{ id = "00000000-0000-4000-8000-000000000002", active = %t }]
  })
  insights_json = jsonencode({ group = %q })
}
`, active, group)
	}
	const address = "linear_view_preferences.test"
	current := config("priority", false)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config("status", true)},
			{Config: current, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate)}}},
			{Config: current, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}},
			{Config: current, ResourceName: address, ImportState: true, ImportStateId: "00000000-0000-4000-8000-000000000001",
				ImportStateVerify: true, ImportStateVerifyIgnore: []string{"preferences_json", "insights_json"}},
		},
	})
	if mock.count("viewPreferences") != 0 {
		t.Fatal("preferences survived destroy")
	}
}

func TestAccEmailIntakeDestinationAndEnabled(t *testing.T) {
	mock := newLinearMock()
	srv := mock.server(t)
	config := func(field string) string {
		return providerConfig(srv.URL) + fmt.Sprintf(`
resource "linear_email_intake_address" "test" {
  %s = "00000000-0000-4000-8000-000000000010"
  enabled = false
}
`, field)
	}
	const address = "linear_email_intake_address.test"
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config("team_id"), Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(address, "address", "mock-routing"),
				resource.TestCheckResourceAttr(address, "email_address", "mock-routing@example.org"),
				resource.TestCheckResourceAttr(address, "enabled", "false"),
			)},
			{Config: config("template_id"), Check: resource.TestCheckNoResourceAttr(address, "team_id")},
			{Config: config("team_id"), Check: resource.TestCheckNoResourceAttr(address, "template_id")},
			{Config: config("team_id"), ResourceName: address, ImportState: true, ImportStateVerify: true},
		},
	})
	updates := mock.updateInputs("emailIntakeAddress")
	if len(updates) != 3 || updates[0]["enabled"] != false || len(updates[0]) != 1 ||
		len(updates[1]) != 1 || updates[1]["templateId"] == nil || len(updates[2]) != 1 || updates[2]["teamId"] == nil {
		t.Fatalf("unexpected intake writes: %#v", updates)
	}
}

func TestAccViewPreferencesPreserveUIOverrides(t *testing.T) {
	mock := newLinearMock()
	srv := mock.server(t)
	config := func(group string) string {
		return providerConfig(srv.URL) + fmt.Sprintf(`
resource "linear_view_preferences" "example" {
  custom_view_id = "00000000-0000-4000-8000-000000000001"
  view_type = "customView"
  preferences_json = jsonencode({ issueGrouping = %q })
}
`, group)
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config("status"), Check: func(*terraform.State) error {
					id := mock.only(t, "viewPreferences")["id"].(string)
					mock.fill(t, "viewPreferences", id, map[string]any{"preferences": map[string]any{"issueGrouping": "status", "layout": "board", "timelineZoomScale": float64(2)}})
					return nil
				},
			},
			{
				Config: config("priority"), Check: resource.TestCheckResourceAttr("linear_view_preferences.example", "preferences_json", `{"issueGrouping":"priority"}`),
			},
		},
	})
	if mock.count("viewPreferences") != 1 {
		t.Fatal("destroy deleted other display settings")
	}
	overrides := mock.only(t, "viewPreferences")["preferences"].(map[string]any)
	if len(overrides) != 2 || overrides["layout"] != "board" || overrides["timelineZoomScale"] != float64(2) {
		t.Fatalf("unexpected overrides after destroy: %v", overrides)
	}
	updates := mock.updateInputs("viewPreferences")
	if len(updates) != 2 || len(updates[0]["preferences"].(map[string]any)) != 3 {
		t.Fatalf("unexpected display replacements: %v", updates)
	}
}

func TestViewPreferencesPreserveImportedSettings(t *testing.T) {
	for _, tc := range []struct {
		name, fields, overrides string
		wantError               bool
	}{
		{"existing override", `[{"name":"layout","type":{"kind":"ENUM","name":"Layout"}},{"name":"issueGrouping","type":{"kind":"ENUM","name":"Layout"}}]`, `{"layout":"board","issueGrouping":"none"}`, false},
		{"partial response", `[{"name":"layout","type":{"kind":"ENUM","name":"Layout"}},{"name":"issueGrouping","type":{"kind":"ENUM","name":"Layout"}}]`, `{"issueGrouping":"none"}`, true},
		{"missing introspection", `null`, `{}`, true},
		{"invalid fields", `[{"name":"layout }"}]`, `{}`, true},
		{"unknown preference", `[{"name":"layout","type":{"kind":"ENUM","name":"Layout"}}]`, `{"layout":"board"}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := graphqlServer(t, func(req mockRequest) string {
				switch mockOperationName(req.Query) {
				case "viewPreferenceFieldsForMerge":
					return fmt.Sprintf(`{"data":{"__type":{"fields":%s}}}`, tc.fields)
				case "viewPreferencesForMerge":
					return fmt.Sprintf(`{"data":{"customView":{"id":"view","organizationViewPreferences":{"type":"organization","id":"prefs","viewType":"customView","preferences":%s}}}}`, tc.overrides)
				default:
					t.Errorf("unexpected mutation: %s", req.Query)
					return `{}`
				}
			})
			r := viewPreferencesResource{client: c}
			imported := viewPreferencesModel{ID: types.StringValue("prefs"), CustomViewID: types.StringValue("view")}
			merged, changed, err := r.mergePreferences(t.Context(), &imported, map[string]any{"issueGrouping": "assignee"})
			if (err != nil) != tc.wantError {
				t.Fatalf("merge error = %v", err)
			}
			if !tc.wantError && (!changed || merged["layout"] != "board" || merged["issueGrouping"] != "assignee") {
				t.Fatalf("import discarded unrelated settings: %v", merged)
			}
		})
	}
}

func TestNewCompositeDisplaySettingDoesNotEraseOverrides(t *testing.T) {
	c := graphqlServer(t, func(req mockRequest) string {
		if !strings.Contains(req.Query, "__type(") || !strings.Contains(req.Query, "ofType") {
			t.Errorf("queried or wrote unrecognized display fields: %s", req.Query)
		}
		return `{"data":{"__type":{"fields":[
          {"name":"layout","type":{"kind":"ENUM","name":"Layout"}},
          {"name":"newColumns","type":{"kind":"LIST","ofType":{"kind":"NON_NULL","ofType":{"kind":"OBJECT","name":"NewColumn"}}}}
        ]}}}`
	})
	names, keys, err := viewPreferenceFields(t.Context(), c, false)
	if err != nil || len(keys) != 1 || keys[0] != "layout" || names["newColumns"] {
		t.Fatalf("inventory selected an unsupported object: %v, %v", keys, err)
	}
	r := viewPreferencesResource{client: c}
	if _, _, err := r.mergePreferences(t.Context(), &viewPreferencesModel{}, map[string]any{}); err == nil || !strings.Contains(err.Error(), "newColumns") {
		t.Fatalf("unsafe display replacement: %v", err)
	}
}
