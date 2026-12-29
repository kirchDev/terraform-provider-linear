package provider

import (
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

// A reserved status can be imported but cannot be edited or archived.
// A new status, including a replacement in another team, cannot use it.
func TestAccWorkflowState_duplicateTypeIsReadOnly(t *testing.T) {
	mock := newLinearMock()
	srv := mock.server(t)
	const id = "00000000-0000-4000-8000-000000000123"
	const address = "linear_workflow_state.duplicate"
	mock.seed("workflowState", id, map[string]any{
		"name": "Duplicate", "color": "#95a2b3", "type": "duplicate", "position": 1.0,
		"team": map[string]any{"id": "00000000-0000-4000-8000-000000000999"},
	})
	config := providerConfig(srv.URL) + `
resource "linear_workflow_state" "duplicate" {
  team_id = "00000000-0000-4000-8000-000000000999"
  name    = "Duplicate"
  color   = "#95a2b3"
  type    = "duplicate"
}
`
	invalid := regexp.MustCompile("Unassignable Linear status type")
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config, ExpectError: invalid},
			{Config: strings.Replace(config, `"duplicate"`+"\n}", `"triage"`+"\n}", 1), ExpectError: invalid},
			{Config: config, ResourceName: address, ImportState: true, ImportStateId: id, ImportStatePersist: true},
			{Config: config, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}},
			{Config: strings.Replace(config, "000999", "000998", 1), ExpectError: invalid},
			{Config: strings.Replace(config, "#95a2b3", "#5e6ad2", 1), ExpectError: regexp.MustCompile("Cannot edit a protected Linear workflow state")},
		},
	})
	if len(mock.updateInputs("workflowState")) != 0 || mock.count("workflowState") != 1 {
		t.Error("a protected workflow state was changed or archived")
	}
}

func TestAccWorkflowStateInheritedStatusStaysOnParent(t *testing.T) {
	mock := newLinearMock()
	srv := mock.server(t)
	mock.seed("workflowState", "inherited", map[string]any{
		"name": "Doing", "color": "#f2c94c", "type": "started", "position": 1.0,
		"team": map[string]any{"id": "child"}, "inheritedFrom": map[string]any{"id": "parent-state"},
	})
	const address = "linear_workflow_state.inherited"
	config := providerConfig(srv.URL) + `
resource "linear_workflow_state" "inherited" {
  team_id = "child"
  name = "Doing"
  color = "#f2c94c"
  type = "started"
}
`
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config, ResourceName: address, ImportState: true, ImportStateId: "inherited", ImportStatePersist: true},
			{Config: config, Check: resource.TestCheckResourceAttr(address, "inherited_from_id", "parent-state")},
			{Config: strings.Replace(config, "Doing", "Renamed", 1), ExpectError: regexp.MustCompile("Cannot edit a protected Linear workflow state")},
		},
	})
	if len(mock.updateInputs("workflowState")) != 0 || mock.count("workflowState") != 1 {
		t.Error("an inherited workflow state was changed or archived")
	}
}

func TestAccProjectStatusPausedIsImportOnly(t *testing.T) {
	mock := newLinearMock()
	srv := mock.server(t)
	const id = "00000000-0000-4000-8000-000000000124"
	const address = "linear_project_status.paused"
	mock.seed("projectStatus", id, map[string]any{"name": "Paused", "color": "#95a2b3", "type": "paused", "position": 1.0, "indefinite": true})
	config := providerConfig(srv.URL) + `
resource "linear_project_status" "paused" {
  name     = "Paused"
  position = 1
  color    = "#95a2b3"
  type     = "paused"
}
`
	invalid := regexp.MustCompile("Unassignable Linear status type")
	modern := strings.Replace(config, `type     = "paused"`, `type     = "planned"`, 1)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config, ExpectError: invalid},
			{Config: config, ResourceName: address, ImportState: true, ImportStateId: id, ImportStatePersist: true},
			{Config: config, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}},
			{Config: strings.Replace(config, "#95a2b3", "#5e6ad2", 1), Check: resource.TestCheckResourceAttr(address, "indefinite", "true")},
			{Config: modern, Check: resource.TestCheckResourceAttr(address, "type", "planned")},
			{Config: config, ExpectError: invalid},
		},
	})
	if writes := mock.updateInputs("projectStatus"); len(writes) != 2 || len(writes[0]) != 1 || writes[1]["type"] != "planned" {
		t.Fatalf("unexpected writes: %v", writes)
	}
}

// Changing the type or the team has to replace the state: Linear's
// workflowStateUpdate carries neither field, so an in-place update would
// silently do nothing.
func TestAccWorkflowState_typeChangeReplaces(t *testing.T) {
	mock := newLinearMock()
	srv := mock.server(t)

	state := func(stateType string) string {
		return `
resource "linear_workflow_state" "test" {
  team_id = "00000000-0000-4000-8000-000000000999"
  name    = "In Review"
  color   = "#0f7488"
  type    = "` + stateType + `"
}
`
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: providerConfig(srv.URL) + state("unstarted")},
			{
				Config: providerConfig(srv.URL) + state("started"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("linear_workflow_state.test",
							plancheck.ResourceActionDestroyBeforeCreate),
					},
				},
			},
		},
	})
}

// A name or colour change, by contrast, is an ordinary in-place update.
func TestAccWorkflowState_nameChangeUpdatesInPlace(t *testing.T) {
	mock := newLinearMock()
	srv := mock.server(t)

	state := func(name string) string {
		return `
resource "linear_workflow_state" "test" {
  team_id = "00000000-0000-4000-8000-000000000999"
  name    = "` + name + `"
  color   = "#0f7488"
  type    = "started"
}
`
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: providerConfig(srv.URL) + state("In Review")},
			{
				Config: providerConfig(srv.URL) + state("Under Review"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("linear_workflow_state.test", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.TestCheckResourceAttr("linear_workflow_state.test", "name", "Under Review"),
			},
		},
	})
}
