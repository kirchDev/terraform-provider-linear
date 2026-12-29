package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

// These intentionally run together. The same workspace, references and
// import IDs must continue to work after one in-place edit to each resource.
func TestAccWorkspaceConfigurationLifecycle(t *testing.T) {
	mock := newLinearMock()
	srv := mock.server(t)
	mock.seed("team", homeTeamID, map[string]any{"name": "Platform", "key": "PLAT"})

	config := func(version int) string {
		assignment := `manual_user_ids = ["00000000-0000-4000-8000-000000000033"]`
		if version == 2 {
			assignment = `time_schedule_id = "00000000-0000-4000-8000-000000000044"`
		}
		return providerConfig(srv.URL) + fmt.Sprintf(`
locals {
  team = %q
  version = %d
}
resource "linear_team_membership" "example" {
  team_id = local.team
  user_id = "00000000-0000-4000-8000-000000000033"
  sort_order = local.version
}
resource "linear_triage_responsibility" "example" {
  team_id = local.team
  action = "notify"
  %s
}
resource "linear_template" "example" {
  name = "Bug report"
  team_id = local.team
  type = "issue"
  template_json = jsonencode({ title = "Incident", priority = local.version })
}
resource "linear_agent_skill" "example" {
  team_id = local.team
  title = "Release checklist"
  body = format("Review the release checklist, edition %%d.",local.version)
}
resource "linear_project_status" "example" {
  name = "Review"
  type = "started"
  color = "#bc5001"
  position = local.version
}
resource "linear_release_stage" "example" {
  name = "Canary"
  pipeline_id = "00000000-0000-4000-8000-000000000055"
  type = "started"
  color = "#bc5001"
  position = 1
  frozen = local.version == 2
}
resource "linear_emoji" "example" {
  name = format("shipit%%d",local.version)
  url = "https://assets.example.org/shipit.png"
}
resource "linear_customer_tier" "example" {
  name = "enterprise"
  display_name = "Enterprise"
  color = "#eeeeee"
  position = local.version
}
resource "linear_team_label" "example" {
  team_id = local.team
  name = format("Area %%d",local.version)
  color = "#ffffaa"
}
resource "linear_git_automation_target_branch" "example" {
  team_id = local.team
  branch_pattern = format("release-%%d",local.version)
  is_regex = false
}
resource "linear_git_automation_state" "example" {
  team_id = local.team
  event = "merge"
  state_id = "00000000-0000-4000-8000-000000000066"
  target_branch_id = linear_git_automation_target_branch.example.id
}
`, homeTeamID, version, assignment)
	}
	names := []string{"team_membership", "triage_responsibility", "template", "agent_skill", "project_status", "release_stage", "customer_tier", "team_label", "git_automation_target_branch"}
	var checkPlan []plancheck.PlanCheck
	for _, name := range names {
		checkPlan = append(checkPlan, plancheck.ExpectResourceAction("linear_"+name+".example", plancheck.ResourceActionUpdate))
	}
	checkPlan = append(checkPlan, plancheck.ExpectResourceAction("linear_emoji.example", plancheck.ResourceActionDestroyBeforeCreate))
	final := config(2)
	steps := []resource.TestStep{
		{Config: config(1), Check: resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckResourceAttr("linear_triage_responsibility.example", "manual_user_ids.#", "1"),
			resource.TestCheckResourceAttr("linear_emoji.example", "hosted_url", "https://assets.example.org/shipit.png"),
			resource.TestCheckResourceAttrPair("linear_git_automation_state.example", "target_branch_id", "linear_git_automation_target_branch.example", "id"),
		)},
		{Config: final, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: checkPlan}, Check: resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckResourceAttr("linear_release_stage.example", "frozen", "true"),
			resource.TestCheckResourceAttr("linear_project_status.example", "position", "2"),
			resource.TestCheckResourceAttr("linear_git_automation_target_branch.example", "branch_pattern", "release-2"),
			resource.TestCheckResourceAttr("linear_emoji.example", "name", "shipit2"),
			resource.TestCheckNoResourceAttr("linear_triage_responsibility.example", "manual_user_ids"),
			resource.TestCheckResourceAttr("linear_triage_responsibility.example", "time_schedule_id", "00000000-0000-4000-8000-000000000044"),
		)},
		{Config: final, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}},
	}
	for _, name := range append(names, "emoji") {
		step := resource.TestStep{ResourceName: "linear_" + name + ".example", Config: final, ImportState: true, ImportStateVerify: true}
		if name == "emoji" {
			step.ImportStateVerifyIgnore = []string{"url"}
		}
		steps = append(steps, step)
	}
	resource.Test(t, resource.TestCase{ProtoV6ProviderFactories: protoV6ProviderFactories, Steps: steps})
	for _, name := range []string{"teamMembership", "triageResponsibility", "template", "agentSkill", "projectStatus", "releaseStage", "customerTier", "issueLabel", "gitAutomationTargetBranch", "gitAutomationState", "emoji"} {
		if mock.count(name) != 0 {
			t.Errorf("%s survived destroy", name)
		}
	}
	updates := mock.updateInputs("teamMembership")
	if len(updates) != 1 || len(updates[0]) != 1 || updates[0]["sortOrder"] != float64(2) {
		t.Fatalf("membership update overwrote other settings: %v", updates)
	}
	changes := mock.updateInputs("triageResponsibility")
	if len(changes) != 1 || len(changes[0]) != 2 || changes[0]["manualSelection"] != nil || changes[0]["timeScheduleId"] == nil {
		t.Fatalf("unexpected triage switch: %v", changes)
	}
}
