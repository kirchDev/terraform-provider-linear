package provider

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const catalogID = "a1b2c3d4-0000-4000-8000-000000000001"

// Supply all selected scalars with their declared types. Assertions below
// independently check the expected variables, root shapes and state paths.
func catalogFixture(columns catalogColumns, id string) map[string]any {
	row := map[string]any{}
	for _, field := range columns {
		var value any = "sample"
		switch field.kind.scalar() {
		case columnBool:
			value = true
		case columnFloat:
			value = 1.5
		case columnInt:
			value = 2
		case columnStrings:
			value = []string{"Issue", "Comment"}
		case columnJSON:
			value = map[string]any{"priority": 1}
		}
		switch field.name {
		case "id":
			value = id
		case "client_id":
			value = "example-client-id"
		case "archived_at":
			value = nil
			if field.kind&nonNullValue != 0 {
				value = "2026-12-03T11:00:00Z"
			}
		case "email", "email_address":
			value = "sample@example.com"
		}
		if parent, child, nested := strings.Cut(field.source, "."); nested {
			object, _ := row[parent].(map[string]any)
			if object == nil {
				object = map[string]any{}
			}
			object[child] = value
			row[parent] = object
		} else {
			row[field.source] = value
		}
	}
	return row
}

func catalogReply(t *testing.T, req mockRequest, d *catalogDataSource) string {
	t.Helper()
	row := catalogFixture(d.columns, catalogID)
	entry := any(row)
	switch d.read {
	case byID:
		if req.Variables["id"] != catalogID {
			t.Errorf("%s: wrong ID %v", d.root, req.Variables)
		}
	case byClientID:
		if req.Variables["clientId"] != "example-client-id" {
			t.Errorf("unexpected OAuth lookup %v", req.Variables)
		}
	case arrayCollection, teamSLARules, integrationTemplates:
		if d.read == integrationTemplates && req.Variables["integrationType"] != "slack" {
			t.Error("wrong template integration type")
		}
		if d.read == teamSLARules && req.Variables["teamId"] == nil {
			t.Error("SLA lookup omitted team")
		}
		if strings.Contains(req.Query, "pageInfo") || strings.Contains(req.Query, "nodes") {
			t.Errorf("%s is an array", d.root)
		}
		entry = []any{row}
	default:
		if d.includeArchived() && req.Variables["includeArchived"] != false {
			t.Errorf("%s: includeArchived = %v", d.root, req.Variables)
		}
		if !strings.Contains(req.Query, "first: 250") || !strings.Contains(req.Query, "pageInfo") {
			t.Errorf("missing pagination in %s", req.Query)
		}
		next := req.Variables["after"] == nil
		if !next {
			if req.Variables["after"] != "second" {
				t.Errorf("unexpected cursor: %v", req.Variables)
			}
			row["id"] = "a1b2c3d4-0000-4000-8000-000000000003"
		}
		entry = map[string]any{"nodes": []any{row}, "pageInfo": map[string]any{"hasNextPage": next, "endCursor": "second"}}
	}
	response := map[string]any{d.root: entry}
	if d.read == pageLoops {
		if !strings.Contains(req.Query, "organization { loops(") {
			t.Errorf("missing loop parent %s", req.Query)
		}
		response = map[string]any{"organization": response}
	}
	if d.read == teamGitRules {
		if req.Variables["id"] == nil || !strings.Contains(req.Query, "team(id: $id)") {
			t.Error("Git rules omitted team")
		}
		row["team"] = map[string]any{"id": req.Variables["id"]}
		response["id"] = req.Variables["id"]
		response = map[string]any{"team": response}
	}
	return graphqlData(t, response)
}

// Run the checked-in usage examples as one real provider configuration.
// Every connection serves two pages, so a first-page-only result fails.
func TestAccCatalogExamples(t *testing.T) {
	index := map[string]*catalogDataSource{}
	var config strings.Builder
	var checks []resource.TestCheckFunc
	for _, factory := range New("test")().DataSources(t.Context()) {
		d, ok := factory().(*catalogDataSource)
		if !ok {
			continue
		}
		index[d.root] = d
		example, err := os.ReadFile(filepath.Join(examplesDir(t), "data-sources", "linear_"+d.typeName, "data-source.tf"))
		if err != nil {
			t.Fatal(err)
		}
		config.Write(example)
		config.WriteString("\n")
		address := "data.linear_" + d.typeName + ".example"
		switch d.read {
		case byID, byClientID:
			checks = append(checks, resource.TestCheckResourceAttr(address, "id", catalogID))
		case teamSLARules, integrationTemplates, arrayCollection:
			checks = append(checks, resource.TestCheckResourceAttr(address, d.typeName+".#", "1"))
		default:
			checks = append(checks, resource.TestCheckResourceAttr(address, d.typeName+".#", "2"))
		}
	}
	recordCatalogContract(t, index)
	checks = append(checks,
		resource.TestCheckResourceAttr("data.linear_jira_project.example", "integration_id", "sample"),
		resource.TestCheckResourceAttr("data.linear_jira_projects.example", "jira_projects.1.is_default", "true"),
		resource.TestCheckResourceAttr("data.linear_organization_invite.example", "email", "sample@example.com"),
		resource.TestCheckResourceAttr("data.linear_webhook.example", "resource_types.1", "Comment"),
		resource.TestCheckResourceAttr("data.linear_integration_template.example", "integration_id", "sample"),
		resource.TestCheckResourceAttr("data.linear_sla_configurations.example", "sla_configurations.0.conditions_json", `{"priority":1}`),
		resource.TestCheckResourceAttr("data.linear_git_automation_states.example", "git_automation_states.1.is_regex", "true"),
		resource.TestCheckResourceAttr("data.linear_project_statuses.example", "project_statuses.0.position", "1.5"),
		resource.TestCheckResourceAttr("data.linear_issue_priorities.example", "issue_priorities.0.priority", "2"),
		resource.TestCheckNoResourceAttr("data.linear_integrations.example", "integrations.0.archived_at"),
	)
	url := graphqlServerURL(t, func(req mockRequest) string {
		d, ok := index[mockOperationName(req.Query)]
		if !ok || !strings.HasPrefix(req.Query, "query ") {
			t.Errorf("unexpected operation: %s", req.Query)
			return `{}`
		}
		return catalogReply(t, req, d)
	})
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps:                    []resource.TestStep{{Config: providerConfig(url) + config.String(), Check: resource.ComposeAggregateTestCheckFunc(checks...)}},
	})
}

func TestCatalogRejectsPartialOrAmbiguousResults(t *testing.T) {
	for _, row := range []string{
		`null`,
		`{"id":"i","service":"slack"}`,
		`{"id":"i","service":"slack","team":{},"organization":{"id":"o"},"creator":{"id":"creator"},"archivedAt":null}`,
		`{"id":"other","service":"slack","team":null,"organization":{"id":"o"},"creator":{"id":"creator"},"archivedAt":null}`,
	} {
		d := NewIntegrationDataSource().(*catalogDataSource)
		d.client = graphqlServer(t, func(mockRequest) string {
			return `{"data":{"integration":` + strings.Replace(row, `"i"`, `"`+catalogID+`"`, 1) + `}}`
		})
		if _, err := d.fetch(t.Context(), catalogID, false); err == nil {
			t.Errorf("accepted %s", row)
		}
	}
	row := json.RawMessage(`{"id":"i","service":"slack","team":null,"organization":{"id":"o"},"creator":{"id":"creator"},"archivedAt":null}`)
	if _, err := integrationColumns.list(t.Context(), []json.RawMessage{row, row}); err == nil {
		t.Error("accepted a duplicate ID across pages")
	}
}

func TestCatalogHandlesEmptyAndNullableSelections(t *testing.T) {
	d := NewIntegrationsDataSource().(*catalogDataSource)
	d.client = graphqlServer(t, func(req mockRequest) string {
		if req.Variables["includeArchived"] != true {
			t.Error("dropped archive option")
		}
		return `{"data":{"integrations":{"nodes":[],"pageInfo":{"hasNextPage":false}}}}`
	})
	got, err := d.fetch(t.Context(), "", true)
	if err != nil {
		t.Fatal(err)
	}
	list := got["integrations"].(types.List)
	if list.IsNull() || len(list.Elements()) != 0 {
		t.Fatalf("expected empty list, got %v", list)
	}
	columns := catalogColumns{{"team_id", "team.id", columnString, "Team."}, {"manual", "manualSelection.userIds", columnStrings, "Users."}}
	nulls, err := columns.decode(t.Context(), json.RawMessage(`{"team":null,"manualSelection":null}`))
	if err != nil || !nulls["team_id"].IsNull() || !nulls["manual"].IsNull() {
		t.Fatalf("values=%v error=%v", nulls, err)
	}
}

func TestCatalogPrivacy(t *testing.T) {
	for _, factory := range []func() datasource.DataSource{NewWebhookDataSource, NewWebhooksDataSource} {
		d := factory().(*catalogDataSource)
		for _, name := range []string{"secret", "url", "failures"} {
			if selects(d.columns.selection(), name) {
				t.Errorf("requested private webhook %s", name)
			}
		}
	}
	for name, fields := range map[string]catalogColumns{"email": organizationInviteColumns, "email_address": emailIntakeAddressColumns, "address": emailIntakeAddressColumns} {
		if !fields.attributes()[name].IsSensitive() {
			t.Errorf("%s is not sensitive", name)
		}
	}
}

func TestAccHomeDataSources(t *testing.T) {
	for _, scope := range []string{"team", "workspace"} {
		t.Run(scope, func(t *testing.T) {
			mock := newLinearMock()
			team := map[string]any{"id": homeTeamID}
			mock.seed(scope+"ResourceSection", "default", map[string]any{"title": "Main", "sortOrder": 1, "isDefault": true, "team": team})
			mock.seed(scope+"PinnedResource", "pin", map[string]any{
				"sortOrder": 1, "showAsCard": false, "team": team, "section": map[string]any{"id": "default"}, "document": nil,
				"entityExternalLink": map[string]any{"id": "link"}, "cardSortOrder": nil,
			})
			srv := mock.server(t)
			args := ""
			if scope == "team" {
				args = fmt.Sprintf("team_id = %q", homeTeamID)
			}
			address := "data.linear_" + scope + "_home.example"
			config := providerConfig(srv.URL) + fmt.Sprintf(`
data "linear_%s_home" "example" {
  %s
}
`, scope, args)
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: protoV6ProviderFactories,
				Steps: []resource.TestStep{{Config: config, Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "sections.0.is_default", "true"),
					resource.TestCheckResourceAttr(address, "pins.0.section_id", "default"),
					resource.TestCheckResourceAttr(address, "pins.0.entity_external_link_id", "link"),
				)}},
			})
		})
	}
}

func TestCatalogUUIDAndGitScope(t *testing.T) {
	emoji := NewEmojiDataSource().(*catalogDataSource)
	git := NewGitAutomationStatesDataSource().(*catalogDataSource)
	for _, tc := range []struct {
		source *catalogDataSource
		key    string
	}{{emoji, "shipit"}, {git, "ENG"}} {
		if _, err := tc.source.fetch(t.Context(), tc.key, false); err == nil || !strings.Contains(err.Error(), "UUID") {
			t.Fatalf("invalid lookup %s: %v", tc.key, err)
		}
	}
	emoji.client = graphqlServer(t, func(req mockRequest) string {
		if req.Variables["id"] != catalogID {
			t.Errorf("query did not use canonical ID")
		}
		return graphqlData(t, map[string]any{"emoji": catalogFixture(emoji.columns, catalogID)})
	})
	upper := strings.ToUpper(catalogID)
	if got, err := emoji.fetch(t.Context(), upper, false); err != nil || got["id"].(types.String).ValueString() != upper {
		t.Fatalf("uppercase UUID lookup returned %v, %v", got, err)
	}
	for _, team := range []string{"", "wrong", catalogID} {
		git.client = graphqlServer(t, func(req mockRequest) string {
			if req.Variables["includeArchived"] != true {
				t.Error("missing archived rules")
			}
			return fmt.Sprintf(`{"data":{"team":{"id":%q,"gitAutomationStates":{"nodes":[],"pageInfo":{"hasNextPage":false}}}}}`, team)
		})
		if _, err := git.fetch(t.Context(), catalogID, true); (err == nil) != (team == catalogID) {
			t.Errorf("wrong scope result for %q: %v", team, err)
		}
	}
}

// Export the actual fixed Go projections alongside the mock requests. The
// GraphQL gate independently checks scalar types and nullability in the SDL.
func recordCatalogContract(t *testing.T, index map[string]*catalogDataSource) {
	t.Helper()
	dir := os.Getenv("LINEAR_MOCK_CONTRACT_DIR")
	if dir == "" {
		return
	}
	kinds := map[columnType]string{
		columnString: "String", columnSensitive: "String", columnBool: "Boolean", columnFloat: "Float", columnInt: "Int", columnStrings: "[String!]", columnJSON: "JSONObject",
	}
	contract := map[string]any{}
	add := func(path string, columns catalogColumns) {
		var fields []map[string]any
		for _, col := range columns {
			fields = append(fields, map[string]any{"field": col.source, "kind": kinds[col.kind.scalar()],
				"nonNullValue": col.kind&nonNullValue != 0, "nonNullParent": col.kind&nonNullParent != 0})
		}
		contract[path] = fields
	}
	for _, d := range index {
		parent := "Query"
		switch d.read {
		case pageLoops:
			parent = "Organization"
		case teamGitRules:
			parent = "Team"
		}
		add(parent+"."+d.root, d.columns)
	}
	for _, prefix := range []string{"team", "workspace"} {
		add("Query."+prefix+"PinnedResources", homePinColumns)
		add("Query."+prefix+"ResourceSections", homeSectionColumns)
	}
	b, err := json.Marshal(contract)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "catalog.json"), b, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestCatalogRejectsNullRequiredFields(t *testing.T) {
	for _, invalid := range []string{
		`"service":null`,
		`"creator":null`,
		`"team":{"id":null}`,
		`"organization":{"id":null}`,
	} {
		row := map[string]any{"id": "i", "service": "slack", "team": nil, "organization": map[string]any{"id": "o"}, "creator": map[string]any{"id": "u"}, "archivedAt": nil}
		if err := json.Unmarshal([]byte("{"+invalid+"}"), &row); err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(row)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := integrationColumns.decode(t.Context(), raw); err == nil {
			t.Errorf("accepted null in %s", invalid)
		}
	}
	item := catalogColumn{"resources", "resourceTypes", columnStrings | nonNullValue, "Resource types"}
	if _, err := item.value(t.Context(), map[string]json.RawMessage{"resourceTypes": json.RawMessage(`["Issue",null]`)}); err == nil {
		t.Fatal("accepted a null list member")
	}
}
