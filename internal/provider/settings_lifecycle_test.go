package provider

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestAccIntegrationSettingsMigration(t *testing.T) {
	mock := newLinearMock()
	srv := mock.server(t)
	config := func(setting string) string {
		return providerConfig(srv.URL) + `
resource "linear_integrations_settings" "notifications" {
  team_id = "00000000-0000-4000-8000-000000000001"
  slack_project_comment_created    = true
  slack_initiative_comment_created = false
  ` + setting + `
}
`
	}
	const address = "linear_integrations_settings.notifications"
	omitDestination := func(setting string) string {
		return strings.Replace(config(setting), `team_id = "00000000-0000-4000-8000-000000000001"`, "", 1)
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      omitDestination("slack_issue_created = true"),
				ExpectError: regexp.MustCompile("Invalid integrations settings destination"),
			},
			{
				Config:      config(`project_id = "00000000-0000-4000-8000-000000000002"`),
				ExpectError: regexp.MustCompile("Invalid integrations settings destination"),
			},
			{
				Config:      config("slack_issue_created = false\n  slack_issue_added_to_view = true"),
				ExpectError: regexp.MustCompile("Conflicting Slack notification settings"),
			},
			{
				Config: config("slack_issue_created = true"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "slack_issue_added_to_view", "true"),
					resource.TestCheckResourceAttr(address, "slack_project_comment_created", "true"),
					resource.TestCheckResourceAttr(address, "slack_initiative_comment_created", "false"),
				),
			},
			{
				Config:           config("slack_issue_created = true\n  slack_issue_added_to_view = true"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}},
			},
			{
				Config: omitDestination("slack_issue_created = false"),
				Check:  resource.TestCheckResourceAttr(address, "slack_issue_added_to_view", "false"),
			},
			{
				Config: omitDestination("slack_issue_added_to_view = false"),
				Check: func(*terraform.State) error {
					stored := mock.only(t, "integrationsSettings")
					if _, ok := stored["slackIssueCreated"]; ok {
						return fmt.Errorf("sent a deprecated toggle: %v", stored)
					}
					if len(mock.updateInputs("integrationsSettings")) != 1 {
						return fmt.Errorf("migration replayed the write")
					}
					return nil
				},
			},
			{
				Config:       omitDestination("slack_issue_added_to_view = false"),
				ResourceName: address, ImportState: true, ImportStateVerify: true,
			},
		},
	})
	if mock.count("integrationsSettings") != 1 {
		t.Fatal("destroy deleted the remote settings")
	}
}

func TestIntegrationSettingsDestination(t *testing.T) {
	cfg := integrationsSettingsModel{TeamID: types.StringUnknown(), ContextViewType: types.StringValue("activeIssues")}
	if cfg.validateDestination().HasError() {
		t.Fatal("unknown team rejected during planning")
	}
	cfg.TeamID = types.StringNull()
	cfg.ProjectID = types.StringValue("p")
	if !cfg.validateDestination().HasError() {
		t.Fatal("context_view_type accepted without a team")
	}
	cfg.ContextViewType = types.StringNull()
	if cfg.validateDestination().HasError() {
		t.Fatal("project-only settings rejected")
	}
	cfg.ProjectID = types.StringValue("")
	if !cfg.validateDestination().HasError() {
		t.Fatal("empty destination accepted")
	}
}

func TestAccLabelGroupConversionAndRetirement(t *testing.T) {
	mock := newLinearMock()
	srv := mock.server(t)
	config := func(group bool, retirement string) string {
		options := ""
		if group {
			options = `group_type = "multiSelect"`
		}
		if retirement != "" {
			options += "\n  retired_at = " + retirement
		}
		return providerConfig(srv.URL) + fmt.Sprintf(`
resource "linear_project_label" "sample" {
  name = "Platform"
  is_group = %t
  %s
}
resource "linear_initiative_label" "sample" {
  name = "Company"
  is_group = %t
  %s
}
resource "linear_workspace_label" "sample" {
  name = "Area"
  is_group = %t
  %s
}
`, group, options, group, options, group, options)
	}
	names := []string{"linear_project_label.sample", "linear_initiative_label.sample", "linear_workspace_label.sample"}
	var checks []plancheck.PlanCheck
	for _, name := range names {
		checks = append(checks, plancheck.ExpectResourceAction(name, plancheck.ResourceActionUpdate))
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config(false, "")},
			{Config: config(true, ""), ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: checks}},
			{Config: config(true, `"2026-03-01T00:00:00Z"`), ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: checks}},
			{Config: config(true, `""`), Check: func(*terraform.State) error {
				for _, name := range []string{"issueLabel", "projectLabel", "initiativeLabel"} {
					changes := mock.updateInputs(name)
					if len(changes) != 3 {
						return fmt.Errorf("unexpected updates for %s: %v", name, changes)
					}
					if _, ok := changes[2]["retiredAt"]; !ok || changes[2]["retiredAt"] != nil {
						return fmt.Errorf("restore did not send explicit null: %v", changes[2])
					}
				}
				return nil
			}},
			{Config: config(false, ""), ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: checks}},
		},
	})
}

func TestAccScheduleAndReleasePipeline(t *testing.T) {
	mock := newLinearMock()
	srv := mock.server(t)
	config := func(rollover bool, email string) string {
		return providerConfig(srv.URL) + fmt.Sprintf(`
resource "linear_time_schedule" "on_call" {
  name = "On call"
  next_shift_by_user_id_json = jsonencode({
    "00000000-0000-4000-8000-000000000003" = {
      startsAt = "2026-02-01T09:00:00Z"
      endsAt = "2026-02-01T17:00:00Z"
    }
  })
  entries = [{
    starts_at = "2026-02-01T09:00:00Z"
    ends_at = "2026-02-01T17:00:00Z"
    user_id = "00000000-0000-4000-8000-000000000003"
    overridden_user_email = %q
  }]
}
resource "linear_release_pipeline" "scheduled" {
  name = "Production"
  type = "scheduled"
  team_ids = ["00000000-0000-4000-8000-000000000001"]
  rollover_issues_on_completion = %t
}
`, email, rollover)
	}
	const rota = "linear_time_schedule.on_call"
	const pipeline = "linear_release_pipeline.scheduled"
	updated := config(true, "sam@example.com")
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config(false, "pat@example.com")},
			{Config: updated, Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(rota, "entries.0.overridden_user_email", "sam@example.com"),
				resource.TestCheckResourceAttrSet(rota, "next_shift_by_user_id_json"),
				resource.TestCheckResourceAttr(pipeline, "rollover_issues_on_completion", "true"),
				resource.TestCheckResourceAttr(pipeline, "team_ids.#", "1"),
			)},
			{Config: updated, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}},
			{Config: updated, ResourceName: rota, ImportState: true, ImportStateVerify: true},
			{Config: updated, ResourceName: pipeline, ImportState: true, ImportStateVerify: true},
		},
	})
}

func TestCompletePipelineTeams(t *testing.T) {
	c := graphqlServer(t, func(req mockRequest) string {
		if req.Variables["after"] != "more" || req.Variables["id"] != "p" {
			t.Errorf("unexpected pagination variables %v", req.Variables)
		}
		return `{"data":{"releasePipeline":{"id":"p","teams":{"nodes":[{"id":"second"}],"pageInfo":{"hasNextPage":false}}}}}`
	})
	raw, err := completePipelineTeams(t.Context(), c, json.RawMessage(`{"id":"p","teams":{"nodes":[{"id":"first"}],"pageInfo":{"hasNextPage":true,"endCursor":"more"}}}`))
	if err != nil || !strings.Contains(string(raw), "first") || !strings.Contains(string(raw), "second") {
		t.Fatalf("pipeline = %s, error = %v", raw, err)
	}
}

func TestIncludeDisabledReachesUsersQuery(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		c := graphqlServer(t, func(req mockRequest) string {
			if req.Variables["includeDisabled"] != enabled || !strings.Contains(req.Query, "includeDisabled: $includeDisabled") {
				t.Errorf("missing includeDisabled: %s %v", req.Query, req.Variables)
			}
			if _, ok := req.Variables["filter"]; ok == enabled {
				t.Errorf("wrong active filter: %v", req.Variables)
			}
			return `{"data":{"users":{"nodes":[{"id":"u","owner":true,"isMe":true,"disableReason":"downgrade"}],"pageInfo":{"hasNextPage":false}}}}`
		})
		m := usersDataSourceModel{IncludeDisabled: types.BoolValue(enabled)}
		if err := readUsers(t.Context(), c, &m); err != nil || len(m.Users) != 1 || !m.Users[0].Owner.ValueBool() || !m.Users[0].IsMe.ValueBool() || m.Users[0].DisableReason.ValueString() != "downgrade" {
			t.Fatalf("users = %+v, error = %v", m, err)
		}
	}
}

func TestAccIntegrationSettingsAdoptAndReapply(t *testing.T) {
	const team = "00000000-0000-4000-8000-000000000001"
	mock := newLinearMock()
	mock.seed("integrationsSettings", "existing", map[string]any{
		"team":                  map[string]any{"id": team},
		"slackIssueAddedToView": true, "slackProjectUpdateCreated": true, "slackIssueSlaHighRisk": false,
	})
	srv := mock.server(t)
	config := providerConfig(srv.URL) + fmt.Sprintf(`
resource "linear_integrations_settings" "notifications" {
  team_id = %q
  slack_issue_added_to_view = false
}
`, team)
	const address = "linear_integrations_settings.notifications"
	check := resource.ComposeAggregateTestCheckFunc(
		resource.TestCheckResourceAttr(address, "id", "existing"),
		resource.TestCheckResourceAttr(address, "slack_issue_added_to_view", "false"),
		resource.TestCheckResourceAttr(address, "slack_project_update_created", "true"),
		resource.TestCheckResourceAttr(address, "slack_issue_sla_high_risk", "false"),
	)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config, Check: check},
			{Config: config, Destroy: true},
			{Config: config, Check: check},
			{
				Config:      strings.Replace(config, fmt.Sprintf("team_id = %q", team), `context_view_type = "backlog"`, 1),
				ExpectError: regexp.MustCompile("Invalid integrations settings destination"),
			},
		},
	})
	updates := mock.updateInputs("integrationsSettings")
	if mock.count("integrationsSettings") != 1 || len(updates) != 1 || len(updates[0]) != 1 || updates[0]["slackIssueAddedToView"] != false {
		t.Fatalf("adoption lost existing settings, duplicated them, or overwrote unrelated notifications: %v", updates)
	}
}

func TestIntegrationSettingsRequireUniqueDestination(t *testing.T) {
	for _, name := range []string{"team", "project", "initiative"} {
		t.Run(name, func(t *testing.T) {
			cfg := integrationsSettingsModel{}
			switch name {
			case "team":
				cfg.TeamID = types.StringValue("t")
			case "project":
				cfg.ProjectID = types.StringValue("t")
			case "initiative":
				cfg.InitiativeID = types.StringValue("t")
			}
			destination := map[string]any{"id": "s", "team": nil, "project": nil, "initiative": nil, "contextViewType": nil}
			destination[name] = map[string]any{"id": "t"}
			payload, err := json.Marshal(destination)
			if err != nil {
				t.Fatal(err)
			}
			for _, tc := range []struct {
				target, settings        string
				wantExisting, wantError bool
			}{
				{"t", `null`, false, false},
				{"t", string(payload), true, false},
				{"wrong", `null`, false, true},
				{"t", `{"id":"s"}`, false, true},
				{"t", `{"id":"s","team":{"id":"other"},"project":null,"initiative":null,"contextViewType":null}`, false, true},
				{"t", `{"id":"s","team":{"id":"t"},"project":null,"initiative":null,"contextViewType":"backlog"}`, false, true},
				{"t", `{"id":"s","team":{"id":"t"},"project":{"id":"t"},"initiative":null,"contextViewType":null}`, false, true},
			} {
				c := graphqlServer(t, func(req mockRequest) string {
					if !strings.HasPrefix(req.Query, "query "+name+"(") || req.Variables["id"] != "t" {
						t.Errorf("unexpected settings preflight %s", req.Query)
					}
					return fmt.Sprintf(`{"data":{%q:{"id":%q,"integrationsSettings":%s}}}`, name, tc.target, tc.settings)
				})
				r := NewIntegrationsSettingsResource().(*integrationsSettingsResource)
				r.client = c
				got, err := r.existingSettings(t.Context(), &cfg)
				if (err != nil) != tc.wantError || (got != nil) != tc.wantExisting {
					t.Errorf("settings %s: got %+v, error %v", tc.settings, got, err)
				}
			}
		})
	}
}

func TestUserEmailIncludesDisabled(t *testing.T) {
	const person = "inactive@example.com"
	for _, count := range []int{0, 1, 2} {
		c := graphqlServer(t, func(req mockRequest) string {
			if !strings.Contains(req.Query, "includeDisabled: true") {
				t.Error("email lookup excludes disabled users")
			}
			var rows []map[string]any
			for i := range count {
				rows = append(rows, map[string]any{"id": fmt.Sprint(i), "active": false, "email": person, "disableReason": "suspended"})
			}
			return graphqlData(t, map[string]any{"users": map[string]any{"nodes": append([]map[string]any{}, rows...), "pageInfo": map[string]any{"hasNextPage": false}}})
		})
		m := userDataSourceModel{Email: types.StringValue(person)}
		err := readUser(t.Context(), c, &m)
		if (err == nil) != (count == 1) || (err == nil && (m.Active.ValueBool() || m.DisableReason.ValueString() != "suspended")) {
			t.Fatalf("matches=%d, error=%v, user=%+v", count, err, m)
		}
	}
}
