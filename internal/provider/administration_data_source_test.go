package provider

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func dataSourceExample(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(examplesDir(t), "data-sources", "linear_"+name, "data-source.tf"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data) + "\n"
}

func TestAccAdministrationLookups(t *testing.T) {
	url := graphqlServerURL(t, func(req mockRequest) string {
		root := mockOperationName(req.Query)
		if !strings.HasPrefix(req.Query, "query ") {
			t.Error("unexpected mutation")
			return `{}`
		}
		switch root {
		case "viewer":
			return `{"data":{"viewer":{"id":"caller","name":"Admin","admin":true,"isMe":true,"active":true}}}`
		case "integrationHasScopes":
			if req.Variables["integrationId"] != catalogID || !reflect.DeepEqual(req.Variables["scopes"], []any{"channels:read", "chat:write"}) {
				t.Errorf("unexpected scope lookup: %v", req.Variables)
			}
			return `{"data":{"integrationHasScopes":{"hasAllScopes":false,"missingScopes":["channels:read"]}}}`
		case "customViewHasSubscribers":
			if req.Variables["id"] != catalogID {
				t.Error("wrong custom view")
			}
			return `{"data":{"customViewHasSubscribers":{"hasSubscribers":true}}}`
		default:
			t.Errorf("unexpected operation: %s", root)
			return `{}`
		}
	})
	config := providerConfig(url)
	for _, name := range []string{"viewer", "integration_scopes", "custom_view_subscription_status"} {
		config += dataSourceExample(t, name)
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{{Config: config, Check: resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckResourceAttr("data.linear_viewer.example", "id", "caller"),
			resource.TestCheckResourceAttr("data.linear_viewer.example", "admin", "true"),
			resource.TestCheckResourceAttr("data.linear_integration_scopes.example", "has_all_scopes", "false"),
			resource.TestCheckResourceAttr("data.linear_integration_scopes.example", "missing_scopes.0", "channels:read"),
			resource.TestCheckResourceAttr("data.linear_custom_view_subscription_status.example", "has_subscribers", "true"),
		)}},
	})
}

func TestAccViewPreferencesLookup(t *testing.T) {
	mock := newLinearMock()
	srv := mock.server(t)
	mock.seed("viewPreferences", "prefs", map[string]any{
		"type": "organization", "viewType": "customView", "customViewId": catalogID,
		"preferences": map[string]any{
			"layout":                   "board",
			"projectLabelGroupColumns": []map[string]any{{"id": "group", "active": false}},
		},
	})
	config := providerConfig(srv.URL) + dataSourceExample(t, "view_preferences") + `
data "linear_view_preferences" "empty" {
  custom_view_id = "00000000-0000-4000-8000-000000000022"
}
`
	const address = "data.linear_view_preferences.example"
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{{Config: config, Check: resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckResourceAttr(address, "id", "prefs"),
			resource.TestCheckResourceAttr(address, "configured", "true"),
			resource.TestCheckResourceAttr(address, "view_type", "customView"),
			resource.TestCheckResourceAttr(address, "preferences_json", `{"layout":"board","projectLabelGroupColumns":[{"active":false,"id":"group"}]}`),
			resource.TestCheckResourceAttr("data.linear_view_preferences.empty", "configured", "false"),
			resource.TestCheckNoResourceAttr("data.linear_view_preferences.empty", "id"),
			resource.TestCheckNoResourceAttr("data.linear_view_preferences.empty", "preferences_json"),
		)}},
	})
}

func TestIntegrationScopesRejectInconsistentReplies(t *testing.T) {
	ctx := t.Context()
	scopes, err := setOfStrings(ctx, []string{"read"})
	if err != nil {
		t.Fatal(err)
	}
	for _, payload := range []string{`{}`, `{"hasAllScopes":true,"missingScopes":["read"]}`, `{"hasAllScopes":false,"missingScopes":["write"]}`} {
		c := graphqlServer(t, func(mockRequest) string { return `{"data":{"integrationHasScopes":` + payload + `}}` })
		m := integrationScopesModel{IntegrationID: types.StringValue(catalogID), Scopes: scopes}
		if err := readIntegrationScopes(ctx, c, &m); err == nil {
			t.Errorf("accepted %s", payload)
		}
	}
}
