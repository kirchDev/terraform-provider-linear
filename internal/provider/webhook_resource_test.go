package provider

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestAccWebhookScopeAndImport(t *testing.T) {
	mock := newLinearMock()
	srv := mock.server(t)
	config := func(scope, stream string, enabled bool) string {
		return providerConfig(srv.URL) + fmt.Sprintf(`
resource "linear_webhook" "callback" {
  url = "https://example.org/callback"
  resource_types = [%s]
  enabled = %t
  %s
}
`, stream, enabled, scope)
	}
	const address = "linear_webhook.callback"
	const team = `team_id = "00000000-0000-4000-8000-000000000001"`
	const all = "all_public_teams = true"
	const stream = `"Issue"`
	omit := config("", stream, true)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: omit, ExpectError: regexp.MustCompile("Invalid webhook scope")},
			{Config: config(team, `"AuditEntry", "Issue"`, true), ExpectError: regexp.MustCompile("Invalid webhook subscription")},
			{Config: config(team, stream, true)},
			{Config: omit, ResourceName: address, ImportState: true, ImportStateVerify: true},
			{Config: omit, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}},
			{Config: config("", stream, false), Check: func(*terraform.State) error {
				updates := mock.updateInputs("webhook")
				if len(updates) != 1 || len(updates[0]) != 1 || updates[0]["enabled"] != false {
					return fmt.Errorf("unrelated webhook changes: %v", updates)
				}
				return nil
			}},
			{Config: config(team+"\n  "+all, stream, false), Check: func(*terraform.State) error {
				stored := mock.only(t, "webhook")
				if stored["teamId"] != nil || stored["allPublicTeams"] != true {
					return fmt.Errorf("team was not ignored: %v", stored)
				}
				return nil
			}},
			{Config: config(all, stream, false), Check: resource.TestCheckNoResourceAttr(address, "team_id")},
			{Config: config("all_public_teams = false", stream, false), ExpectError: regexp.MustCompile("Invalid webhook scope")},
			{Config: config(team, stream, false), Check: resource.TestCheckResourceAttr(address, "all_public_teams", "false")},
		},
	})
	if mock.count("webhook") != 0 {
		t.Fatal("webhook survived destroy")
	}
	if strings.Contains(webhookEntity.fields, "secret") {
		t.Fatal("selected webhook secret")
	}
}
