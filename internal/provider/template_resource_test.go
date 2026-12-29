package provider

import (
	"encoding/json"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

func TestTemplateBodyRepresentations(t *testing.T) {
	const plain = `{"title":"Incident","priority":1}`
	const encoded = `"{\"priority\":1,\"title\":\"Incident\"}"`
	for _, input := range []string{plain, encoded} {
		for _, reply := range []string{plain, encoded} {
			m := templateModel{TemplateJSON: jsontypes.NewNormalizedValue(input)}
			if d := m.validate(t.Context()); d.HasError() {
				t.Fatal(d)
			}
			if err := m.decode(t.Context(), json.RawMessage(`{"id":"one","templateData":`+reply+`}`)); err != nil {
				t.Fatal(err)
			}
			if m.TemplateJSON.ValueString() != input {
				t.Fatal("equivalent configuration representation changed")
			}
			body, ok := m.input(t.Context(), true)["templateData"].(map[string]any)
			if !ok || body["title"] != "Incident" {
				t.Fatalf("expected decoded template, got %v", body)
			}
		}
	}
	for _, invalid := range []string{`null`, `42`, `[]`, `"broken"`, `"[1]"`} {
		m := templateModel{TemplateJSON: jsontypes.NewNormalizedValue(invalid)}
		if !m.validate(t.Context()).HasError() {
			t.Errorf("accepted %s", invalid)
		}
	}
	var imported templateModel
	if err := imported.decode(t.Context(), json.RawMessage(`{"id":"one","templateData":`+encoded+`}`)); err != nil {
		t.Fatal(err)
	}
	if imported.TemplateJSON.ValueString() != `{"priority":1,"title":"Incident"}` {
		t.Fatalf("expected an object after import, got %v", imported.TemplateJSON)
	}
}

func TestAccTemplateScope(t *testing.T) {
	mock := newLinearMock()
	srv := mock.server(t)
	config := func(kind, params string) string {
		return providerConfig(srv.URL) + fmt.Sprintf(`
resource "linear_template" "item" {
  name = "Ship"
  type = %q
  template_json = jsonencode({ title = "Release" })
  %s
}
`, kind, params)
	}
	const address = "linear_template.item"
	const pipeline = `pipeline_id = "00000000-0000-4000-8000-000000000022"`
	const team = `team_id = "00000000-0000-4000-8000-000000000023"`
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config("releaseNote", ""), ExpectError: regexp.MustCompile("Missing template pipeline")},
			{Config: config("releaseNote", pipeline+"\n  "+team), ExpectError: regexp.MustCompile("Invalid release note template")},
			{Config: config("issue", pipeline), ExpectError: regexp.MustCompile("Unexpected template pipeline")},
			{Config: config("releaseNote", pipeline), Check: resource.TestCheckResourceAttr(address, "pipeline_id", "00000000-0000-4000-8000-000000000022")},
			{Config: config("releaseNote", ""), ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}},
			{Config: config("issue", team), Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckNoResourceAttr(address, "pipeline_id"),
				resource.TestCheckResourceAttr(address, "team_id", "00000000-0000-4000-8000-000000000023"),
			)},
		},
	})
}
