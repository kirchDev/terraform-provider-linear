package provider

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

func TestSettingsJSONShape(t *testing.T) {
	team := jsonObjectValidator{roles: []string{"member", "owner"}}
	for _, tc := range []struct {
		v         validator.String
		raw       string
		wantError bool
	}{
		{team, `{"labelManagement":"member"}`, false},
		{team, `{"labelManagement":"owner"}`, false},
		{team, `{"labelManagement":"admin"}`, true},
		{team, `{"labelManagement":true}`, true},
		{jsonObjectValidator{}, `{"nested":{"empty":[]}}`, false},
		{jsonObjectValidator{}, `[]`, true},
		{jsonObjectValidator{}, `null`, true},
		{ipRestrictionsValidator{}, `[]`, false},
		{ipRestrictionsValidator{}, `[{"range":"203.0.113.0/24","type":"allow","enabled":true}]`, false},
		{ipRestrictionsValidator{}, `{}`, true},
	} {
		resp := validator.StringResponse{}
		tc.v.ValidateString(t.Context(), validator.StringRequest{ConfigValue: types.StringValue(tc.raw)}, &resp)
		if resp.Diagnostics.HasError() != tc.wantError {
			t.Errorf("%s: %v", tc.raw, resp.Diagnostics)
		}
	}
}

func TestSettingsReadComparesManagedKeys(t *testing.T) {
	raw := json.RawMessage(`{"labelManagement":"owner","memberManagement":"member"}`)
	config := jsontypes.NewNormalizedValue(`{"labelManagement":"member"}`)
	got := selectedSettings(config, raw)
	if got.ValueString() != `{"labelManagement":"owner"}` {
		t.Fatalf("expected managed drift, got %v", got)
	}
	if got := selectedSettings(jsontypes.NewNormalizedNull(), raw); got.ValueString() != string(raw) {
		t.Fatal("import lost keys")
	}
}

func TestAccSecuritySettingsExamples(t *testing.T) {
	mock := newLinearMock()
	seedWorkspace(mock)
	srv := mock.server(t)
	config := providerConfig(srv.URL)
	for _, name := range []string{"team", "workspace_settings"} {
		data, err := os.ReadFile(filepath.Join(examplesDir(t), "resources", "linear_"+name, "resource.tf"))
		if err != nil {
			t.Fatal(err)
		}
		config += string(data) + "\n"
	}
	invalid := strings.Replace(config, `labelManagement    = "owner"`, `labelManagement    = "admin"`, 1)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: invalid, ExpectError: regexp.MustCompile("Invalid Linear security role")},
			{Config: config},
			{Config: config, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}},
		},
	})
	if len(mock.updateInputs("organization")) != 1 {
		t.Fatal("replayed workspace adoption")
	}
}
