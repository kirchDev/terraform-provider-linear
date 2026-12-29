package provider

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// Exercise both the UUID and the filtered lookup paths. GraphQL.js also
// validates every document and the actual comparator variables in check:api.
func TestAccExistingLookups(t *testing.T) {
	ref := map[string]any{"id": "team"}
	rows := map[string]map[string]any{
		"team": {"id": "team", "key": "ENG", "name": "Engineering", "visibility": "restricted", "scimManaged": true,
			"defaultIssueState": map[string]any{"id": "state"}, "integrationsSettings": map[string]any{"id": "settings"}, "inheritWorkflowStatuses": true},
		"user":          {"id": "user", "name": "Member", "email": "member@example.com", "owner": true, "active": true, "isAssignable": true},
		"workflowState": {"id": "state", "name": "Started", "team": ref, "position": 1.5, "inheritedFrom": map[string]any{"id": "parent-state"}},
		"issueLabel":    {"id": "label", "name": "Area", "team": ref, "isGroup": true, "groupType": "multiSelect", "retiredBy": map[string]any{"id": "user"}},
		"customView": {"id": "view", "name": "Inbox", "modelName": "Issue", "team": ref, "filterData": map[string]any{"priority": 1}, "shared": false,
			"organizationViewPreferences": map[string]any{"id": "prefs"}, "filterTimezone": "UTC"},
		"template": {"id": "template", "name": "Deploy", "type": "issue", "team": ref, "templateData": map[string]any{"title": "Release"},
			"pipeline": map[string]any{"id": "pipeline"}, "hasFormFields": true, "inheritedFrom": map[string]any{"id": "parent-template"}},
		"organization": {"id": "workspace", "name": "Example", "customerCount": 17, "suggestedBranchNameEnabled": true,
			"fiscalYearStartMonth": 4, "defaultHomeViewTargetId": "view", "aiDiscussionSummariesEnabled": true, "slackProjectChannelIntegration": map[string]any{"id": "integration"}},
	}
	eq := func(v any) map[string]any { return map[string]any{"eq": v} }
	team := map[string]any{"id": eq("team")}
	lookups := map[string]map[string]any{
		"teams":          {"key": eq("ENG")},
		"users":          {"email": eq("member@example.com")},
		"workflowStates": {"name": eq("Started"), "team": team},
		"issueLabels":    {"name": eq("Area"), "team": team},
		"customViews":    {"name": eq("Inbox"), "team": team},
	}
	lists := map[string]map[string]any{
		"workflowStates": {"team": team}, "issueLabels": {"team": team},
		"customViews": {"team": team, "modelName": eq("Issue"), "shared": eq(false)},
	}
	url := graphqlServerURL(t, func(req mockRequest) string {
		root := mockOperationName(req.Query)
		if !strings.HasPrefix(req.Query, "query ") {
			t.Errorf("unexpected mutation %s", root)
			return `{}`
		}
		if root == "templateSearch" {
			want := map[string]any{"name": eq("Deploy"), "team": team, "type": eq("issue")}
			row := rows["template"]
			if req.Variables["includeArchived"] == true {
				want = map[string]any{"name": eq("Notes"), "team": map[string]any{"null": true}}
				row = map[string]any{"id": "release-note", "name": "Notes", "team": nil, "type": "releaseNote",
					"pipeline": map[string]any{"id": "pipeline"}, "templateData": map[string]any{}, "archivedAt": "2026-01-02T03:04:05Z"}
			}
			if !strings.Contains(req.Query, "first: 2") || !reflect.DeepEqual(req.Variables["filter"], want) {
				t.Errorf("wrong template search %s: %v", req.Query, req.Variables)
			}
			return graphqlData(t, map[string]any{"templateSearch": []any{row}})
		}
		if one, ok := rows[root]; ok {
			if root != "organization" && req.Variables["id"] != one["id"] {
				t.Errorf("incorrect %s id: %v", root, req.Variables)
			}
			return graphqlData(t, map[string]any{root: one})
		}
		singular := strings.TrimSuffix(root, "s")
		row, ok := rows[singular]
		if !ok {
			t.Errorf("unexpected request %s", root)
			return `{}`
		}
		filter, _ := req.Variables["filter"].(map[string]any)
		var want map[string]any
		switch req.Variables["includeArchived"] {
		case true:
			want = lists[root]
			if root == "users" && req.Variables["includeDisabled"] != true {
				t.Error("missing includeDisabled")
			}
		case false:
			if root == "users" {
				want = map[string]any{"active": eq(true)}
				if req.Variables["includeDisabled"] != false {
					t.Error("includeDisabled is not opt-in")
				}
			}
		default:
			want = lookups[root]
			if root == "users" && !strings.Contains(req.Query, "includeDisabled: true") {
				t.Error("suspended user excluded from email lookup")
			}
		}
		if !reflect.DeepEqual(filter, want) {
			t.Errorf("%s filter %v, want %v", root, filter, want)
		}
		return graphqlData(t, map[string]any{root: map[string]any{
			"nodes": []any{row}, "pageInfo": map[string]any{"hasNextPage": false},
		}})
	})
	config := providerConfig(url) + `
data "linear_organization" "workspace" {}
data "linear_template" "item" { id = "template" }
data "linear_template" "by_name" {
  name = "Deploy"
  team_id = "team"
  type = "issue"
}
data "linear_template" "notes" {
  name = "Notes"
  without_team = true
  include_archived = true
}
data "linear_team" "uuid" { id = "team" }
data "linear_team" "key" { key = "ENG" }
data "linear_teams" "all" { include_archived = true }
data "linear_user" "uuid" { id = "user" }
data "linear_user" "email" { email = "member@example.com" }
data "linear_users" "active" {}
data "linear_users" "all" {
  include_archived = true
  include_disabled = true
}
data "linear_label" "uuid" { id = "label" }
data "linear_label" "name" {
  team_id = "team"
  name = "Area"
}
data "linear_labels" "all" {
  team_id = "team"
  include_archived = true
}
data "linear_workflow_state" "uuid" { id = "state" }
data "linear_workflow_state" "name" {
  team_id = "team"
  name = "Started"
}
data "linear_workflow_states" "all" {
  team_id = "team"
  include_archived = true
}
data "linear_custom_view" "uuid" { id = "view" }
data "linear_custom_view" "name" {
  team_id = "team"
  name = "Inbox"
}
data "linear_custom_views" "all" {
  team_id = "team"
  model_name = "Issue"
  shared = false
  include_archived = true
}
`
	checks := []resource.TestCheckFunc{}
	for _, test := range [][3]string{
		{"organization.workspace", "suggested_branch_name_enabled", "true"},
		{"organization.workspace", "customer_count", "17"},
		{"organization.workspace", "default_home_view_target_id", "view"},
		{"organization.workspace", "slack_project_channel_integration_id", "integration"},
		{"template.item", "pipeline_id", "pipeline"}, {"template.item", "has_form_fields", "true"},
		{"template.item", "inherited_from_id", "parent-template"},
		{"template.by_name", "id", "template"}, {"template.notes", "id", "release-note"},
		{"template.notes", "type", "releaseNote"}, {"template.notes", "pipeline_id", "pipeline"},
		{"team.uuid", "default_issue_state_id", "state"}, {"team.key", "private", "false"},
		{"team.key", "visibility", "restricted"}, {"teams.all", "teams.0.integrations_settings_id", "settings"},
		{"user.uuid", "owner", "true"}, {"user.email", "is_assignable", "true"},
		{"users.active", "users.#", "1"}, {"users.all", "users.0.email", "member@example.com"},
		{"label.uuid", "retired_by_id", "user"}, {"label.name", "is_group", "true"}, {"labels.all", "labels.0.group_type", "multiSelect"},
		{"workflow_state.uuid", "position", "1.5"}, {"workflow_state.name", "inherited_from_id", "parent-state"},
		{"workflow_states.all", "workflow_states.0.team_id", "team"},
		{"custom_view.uuid", "organization_view_preferences_id", "prefs"}, {"custom_view.name", "filter_timezone", "UTC"},
		{"custom_views.all", "custom_views.0.filter_json", `{"priority":1}`},
	} {
		checks = append(checks, resource.TestCheckResourceAttr("data.linear_"+test[0], test[1], test[2]))
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps:                    []resource.TestStep{{Config: config, Check: resource.ComposeAggregateTestCheckFunc(checks...)}},
	})
}

func TestLookupsRequireOneMatchingObject(t *testing.T) {
	for _, tc := range []struct {
		root   string
		source *standardDataSource
		model  any
	}{
		{"teams", NewTeamDataSource().(*standardDataSource), &teamDataSourceModel{Key: types.StringValue("ENG")}},
		{"issueLabels", NewLabelDataSource().(*standardDataSource), &labelDataSourceModel{Name: types.StringValue("Test"), TeamID: types.StringValue("t")}},
		{"workflowStates", NewWorkflowStateDataSource().(*standardDataSource), &workflowStateDataSourceModel{Name: types.StringValue("Test"), TeamID: types.StringValue("t")}},
		{"customViews", NewCustomViewDataSource().(*standardDataSource), &customViewDataSourceModel{Name: types.StringValue("Test"), TeamID: types.StringValue("t")}},
	} {
		t.Run(tc.root, func(t *testing.T) {
			const match = `{"id":"a","name":"Test","team":{"id":"t"},"key":"ENG"}`
			for _, nodes := range []string{"", match + "," + match, `{"id":"a","name":"Test","team":{"id":"other"},"key":"BAD"}`, `{"name":"Test","team":{"id":"t"},"key":"ENG"}`} {
				c := graphqlServer(t, func(mockRequest) string {
					return fmt.Sprintf(`{"data":{%q:{"nodes":[%s],"pageInfo":{"hasNextPage":false}}}}`, tc.root, nodes)
				})
				if err := tc.source.read(t.Context(), c, tc.model); err == nil {
					t.Errorf("accepted nodes %q", nodes)
				}
			}
		})
	}
}

func TestTemplateSearchRequiresOneExactMatch(t *testing.T) {
	const item = `{"id":"id","name":"Deploy","type":"issue","team":{"id":"team"},"templateData":{}}`
	for _, result := range []string{
		`null`, `[]`, `[null]`, "[" + item + "," + item + "]",
		"[" + strings.Replace(item, "Deploy", "deploy", 1) + "]",
		"[" + strings.Replace(item, "issue", "project", 1) + "]",
		"[" + strings.Replace(item, `"id":"team"`, `"id":"other"`, 1) + "]",
		"[" + strings.Replace(item, `"id":"id"`, `"id":""`, 1) + "]",
		"[" + strings.Replace(item, `"id":"id"`, `"id":"id","archivedAt":"2026-01-02T03:04:05Z"`, 1) + "]",
	} {
		c := graphqlServer(t, func(mockRequest) string { return `{"data":{"templateSearch":` + result + "}}" })
		m := templateDataSourceModel{Name: types.StringValue("Deploy"), Type: types.StringValue("issue"), TeamID: types.StringValue("team")}
		if err := readTemplate(t.Context(), c, &m); err == nil {
			t.Errorf("accepted mismatched template result %s", result)
		}
	}
	for _, m := range []templateDataSourceModel{{}, {WithoutTeam: types.BoolValue(true), TeamID: types.StringValue("team"), Name: types.StringValue("Test")}} {
		if err := readTemplate(t.Context(), nil, &m); err == nil {
			t.Error("accepted incomplete or conflicting search")
		}
	}
}
