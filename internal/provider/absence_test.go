package provider

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/kirchDev/terraform-provider-linear/internal/client"
)

type readResult int

const (
	preserveOnError readResult = iota
	removeOnConfirmedAbsence
	keepOnSuccessfulRead
)

// Exercise the actual framework Read path with a populated previous state.
// Comparing the entire value also catches a silent reset of individual fields.
func checkResourceRead(t *testing.T, r resource.Resource, c *client.Client, attrs map[string]string, want readResult) {
	t.Helper()
	ctx := t.Context()
	var configured resource.ConfigureResponse
	r.(resource.ResourceWithConfigure).Configure(ctx, resource.ConfigureRequest{ProviderData: c}, &configured)
	if configured.Diagnostics.HasError() {
		t.Fatal(configured.Diagnostics)
	}
	var schema resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schema)
	if schema.Diagnostics.HasError() {
		t.Fatal(schema.Diagnostics)
	}
	state := tfsdk.State{Schema: schema.Schema, Raw: tftypes.NewValue(schema.Schema.Type().TerraformType(ctx), nil)}
	for key, value := range attrs {
		if d := state.SetAttribute(ctx, path.Root(key), value); d.HasError() {
			t.Fatal(d)
		}
	}
	var resp resource.ReadResponse
	r.Read(ctx, resource.ReadRequest{State: state}, &resp)
	if resp.Diagnostics.HasError() != (want == preserveOnError) {
		t.Fatalf("unexpected diagnostics for read result %d: %v", want, resp.Diagnostics)
	}
	if want == removeOnConfirmedAbsence {
		if !resp.State.Raw.IsNull() {
			t.Fatalf("expected removal, got %v", resp.State.Raw)
		}
	} else if !resp.State.Raw.Equal(state.Raw) {
		t.Fatalf("unexpected state change: %v -> %v", state.Raw, resp.State.Raw)
	}
}

func TestDirectLookupErrorsPreserveState(t *testing.T) {
	const marker = `{"message":"Entity not found","extensions":{"type":"EntityNotFoundError","code":"NOT_FOUND"}}`
	for _, test := range []struct {
		name   string
		status int
		body   string
	}{
		{"missing root", 200, `{"data":{}}`},
		{"non-null root", 200, `{"data":{"issueLabel":null}}`},
		{"missing ID", 200, `{"data":{"issueLabel":{"name":"lost"}}}`},
		{"unexpected ID", 200, `{"data":{"issueLabel":{"id":"different","name":"wrong","color":"#000000","description":null,"isGroup":false,"groupType":null,"parent":null,"team":null}}}`},
		{"incomplete selection", 200, `{"data":{"issueLabel":{"id":"l","name":"partial"}}}`},
		{"incomplete relation", 200, `{"data":{"issueLabel":{"id":"l","name":"wrong","color":"#000000","description":null,"isGroup":false,"groupType":null,"parent":{},"team":null}}}`},
		{"marker only", 200, `{"errors":[` + marker + `]}`},
		{"marker and null data", 200, `{"data":null,"errors":[` + marker + `]}`},
		{"marker and data", 200, `{"data":{"issueLabel":{"id":"l"}},"errors":[` + marker + `]}`},
		{"marker and auth", 200, `{"errors":[` + marker + `,{"message":"forbidden","extensions":{"code":"FORBIDDEN"}}]}`},
		{"conflicting marker", 200, `{"data":null,"errors":[{"path":["issueLabel"],"extensions":{"type":"EntityNotFoundError","statusCode":403}}]}`},
		{"nested path", 200, `{"errors":[{"path":["issueLabel","team"],"extensions":{"type":"EntityNotFoundError"}}]}`},
		{"invalid input", 200, `{"data":null,"errors":[{"path":["issueLabel"],"message":"not found","extensions":{"type":"invalid input","code":"INPUT_ERROR","userError":true,"statusCode":400}}]}`},
		{"authentication", 401, `{"errors":[` + marker + `]}`},
		{"authorization", 403, `{"errors":[` + marker + `]}`},
		{"HTTP not found", 404, `{"errors":[` + marker + `]}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			}))
			defer server.Close()
			checkResourceRead(t, NewWorkspaceLabelResource(), client.New(server.URL, "mock"),
				map[string]string{"id": "l", "name": "Original label", "color": "#eeeeee"}, preserveOnError)
		})
	}
	for _, test := range []struct {
		root  string
		r     resource.Resource
		state map[string]string
	}{
		{"user", NewUserRoleResource(), map[string]string{"id": "u", "user_id": "u", "role": "admin"}},
		{"organization", NewWorkspaceSettingsResource(), map[string]string{"id": "w", "name": "Workspace"}},
		{"team", NewTeamResource(), map[string]string{"id": "t", "name": "Team"}},
	} {
		t.Run(test.root, func(t *testing.T) {
			c := graphqlServer(t, func(mockRequest) string { return fmt.Sprintf(`{"data":{%q:null}}`, test.root) })
			checkResourceRead(t, test.r, c, test.state, preserveOnError)
		})
	}
}

func TestNullableViewPreferencesControlRemoval(t *testing.T) {
	state := map[string]string{"id": "p", "custom_view_id": "v", "view_type": "customView", "type": "organization"}
	for _, test := range []struct {
		body string
		want readResult
	}{
		{`{"data":{"customView":null}}`, preserveOnError},
		{`{"data":{"customView":{"id":"v"}}}`, preserveOnError},
		{`{"data":{"customView":{"id":"other","organizationViewPreferences":null}}}`, preserveOnError},
		{`{"data":{"customView":{"id":"v","organizationViewPreferences":null}},"errors":[{"message":"access denied"}]}`, preserveOnError},
		{`{"data":{"customView":{"id":"v","organizationViewPreferences":null}}}`, removeOnConfirmedAbsence},
	} {
		c := graphqlServer(t, func(mockRequest) string { return test.body })
		checkResourceRead(t, NewViewPreferencesResource(), c, state, test.want)
	}
}

func TestGitAutomationConfirmsScopeAndArchives(t *testing.T) {
	const (
		authorized = `{"data":{"administrableTeams":{"nodes":[{"id":"t"}],"pageInfo":{"hasNextPage":false}}}}`
		denied     = `{"data":{"administrableTeams":{"nodes":[],"pageInfo":{"hasNextPage":false}}}}`
		empty      = `{"data":{"team":{"id":"t","gitAutomationStates":{"nodes":[],"pageInfo":{"hasNextPage":false}}}}}`
		node       = `{"id":"a","event":"merge","archivedAt":"2026-03-01T10:00:00Z","team":{"id":"t"},"state":null,"targetBranch":null}`
	)
	page := func(rows string) string { return strings.Replace(empty, "[]", "["+rows+"]", 1) }
	for _, test := range []struct {
		name, second, access string
		want                 readResult
	}{
		{"missing from complete authorized list", empty, authorized, removeOnConfirmedAbsence},
		{"archived rule is still present", page(node), "", keepOnSuccessfulRead},
		{"lost access", empty, denied, preserveOnError},
		{"wrong administrator team", empty, strings.Replace(authorized, `"t"`, `"other"`, 1), preserveOnError},
		{"admin query denied", empty, `{"errors":[{"message":"forbidden"}]}`, preserveOnError},
		{"incomplete administration page", empty, strings.Replace(authorized, `"hasNextPage":false`, `"hasNextPage":true`, 1), preserveOnError},
		{"null second parent", `{"data":{"team":null}}`, "", preserveOnError},
		{"wrong second parent", strings.Replace(empty, `"t"`, `"other"`, 1), "", preserveOnError},
		{"null connection", `{"data":{"team":{"id":"t","gitAutomationStates":null}}}`, "", preserveOnError},
		{"missing node", page("null"), "", preserveOnError},
		{"wrong node team", page(strings.Replace(node, `"t"`, `"other"`, 1)), "", preserveOnError},
		{"duplicate ID", page(node + "," + node), "", preserveOnError},
		{"missing relation", page(strings.Replace(node, `"state":null,`, "", 1)), "", preserveOnError},
		{"malformed unrelated node", page(node + `,{"id":"b","team":{"id":"t"}}`), "", preserveOnError},
		{"numeric error path", `{"data":{"team":null},"errors":[{"path":["team","gitAutomationStates","nodes",0,"team"],"extensions":{"type":"EntityNotFoundError"}}]}`, "", preserveOnError},
	} {
		t.Run(test.name, func(t *testing.T) {
			c := graphqlServer(t, func(req mockRequest) string {
				if mockOperationName(req.Query) == "administrableTeams" {
					filter, _ := req.Variables["filter"].(map[string]any)
					id, _ := filter["id"].(map[string]any)
					if test.access == "" || id["eq"] != "t" || !strings.Contains(req.Query, "includeArchived: true") {
						t.Errorf("unexpected access check: %v", req)
					}
					return test.access
				}
				if req.Variables["includeArchived"] != true || req.Variables["id"] != "t" || !strings.Contains(req.Query, "archivedAt") {
					t.Errorf("read omitted archived rules or changed team: %v", req)
				}
				if req.Variables["after"] == nil {
					return `{"data":{"team":{"id":"t","gitAutomationStates":{"nodes":[],"pageInfo":{"hasNextPage":true,"endCursor":"second"}}}}}`
				}
				return test.second
			})
			checkResourceRead(t, NewGitAutomationStateResource(), c, map[string]string{"id": "a", "team_id": "t", "event": "merge", "archived_at": "2026-03-01T10:00:00Z"}, test.want)
		})
	}
}

func TestHomeRemovalNeedsVerifiedOwnerAndAdministration(t *testing.T) {
	const (
		workspace  = `{"data":{"organization":{"id":"w"},"workspaceResourceSections":[]}}`
		viewer     = `{"data":{"viewer":{"id":"caller","active":true,"admin":true,"owner":false,"organization":{"id":"w"}}}}`
		team       = `{"data":{"teamPinnedResources":[]}}`
		authorized = `{"data":{"administrableTeams":{"nodes":[{"id":"t"}],"pageInfo":{"hasNextPage":false}}}}`
	)
	for _, test := range []struct {
		name, rows, access string
		isTeam             bool
		want               readResult
	}{
		{"verified workspace", workspace, viewer, false, removeOnConfirmedAbsence},
		{"different workspace", strings.Replace(workspace, `"w"`, `"other"`, 1), "", false, preserveOnError},
		{"different caller workspace", workspace, strings.Replace(viewer, `"w"`, `"other"`, 1), false, preserveOnError},
		{"missing workspace", `{"data":{"workspaceResourceSections":[]}}`, "", false, preserveOnError},
		{"incomplete sibling", strings.Replace(workspace, "[]", `[{"id":"other"}]`, 1), "", false, preserveOnError},
		{"inactive viewer", workspace, strings.Replace(viewer, `"active":true`, `"active":false`, 1), false, preserveOnError},
		{"lost admin access", workspace, strings.Replace(viewer, `"admin":true`, `"admin":false`, 1), false, preserveOnError},
		{"verified team", team, authorized, true, removeOnConfirmedAbsence},
		{"unknown team scope", team, `{"data":{"administrableTeams":{"nodes":[],"pageInfo":{"hasNextPage":false}}}}`, true, preserveOnError},
		{"wrong team pin", strings.Replace(team, "[]", `[{"id":"x","team":{"id":"other"}}]`, 1), "", true, preserveOnError},
	} {
		t.Run(test.name, func(t *testing.T) {
			c := graphqlServer(t, func(req mockRequest) string {
				switch mockOperationName(req.Query) {
				case "administrableTeams", "homeWorkspaceAccess":
					if test.access == "" {
						t.Error("verified permission after a malformed list")
					}
					return test.access
				case "teamPinnedResources", "workspaceResourceSections":
					return test.rows
				default:
					t.Errorf("unexpected operation: %v", req)
					return `{}`
				}
			})
			if test.isTeam {
				checkResourceRead(t, NewTeamPinnedResourceResource(), c, map[string]string{"id": "p", "team_id": "t", "document_id": "doc"}, test.want)
			} else {
				checkResourceRead(t, NewWorkspaceResourceSectionResource(), c, map[string]string{"id": "s", "workspace_id": "w", "title": "Links"}, test.want)
			}
		})
	}
}

func TestDeleteRequiresConfirmationEvenWithHistoricalMarker(t *testing.T) {
	for _, body := range []string{
		`{"data":{"issueLabelDelete":{"success":false}}}`,
		`{"data":{"issueLabelDelete":null}}`,
		`{"data":{"issueLabelDelete":{"success":false}},"errors":[{"extensions":{"type":"EntityNotFoundError"}}]}`,
		`{"data":{"issueLabelDelete":{"success":true}},"errors":[{"extensions":{"type":"EntityNotFoundError"}}]}`,
		`{"errors":[{"message":"missing","extensions":{"type":"EntityNotFoundError","code":"NOT_FOUND"}}]}`,
	} {
		c := graphqlServer(t, func(mockRequest) string { return body })
		if err := issueLabelEntity.remove(t.Context(), c, "l"); err == nil {
			t.Fatalf("accepted unconfirmed delete: %s", body)
		}
	}
}

func TestBranchDeleteRequiresTeamAuthority(t *testing.T) {
	r := NewGitAutomationTargetBranchResource().(*gitAutomationTargetBranchResource)
	r.client = graphqlServer(t, func(req mockRequest) string {
		switch mockOperationName(req.Query) {
		case "gitAutomationStates":
			return `{"data":{"team":{"id":"t","gitAutomationStates":{"nodes":[],"pageInfo":{"hasNextPage":false}}}}}`
		case "administrableTeams":
			return `{"data":{"administrableTeams":{"nodes":[],"pageInfo":{"hasNextPage":false}}}}`
		default:
			t.Errorf("attempted mutation without verified access: %v", req)
			return `{}`
		}
	})
	if err := r.removeBranch(t.Context(), "t", "branch"); err == nil {
		t.Fatal("unverified branch delete succeeded")
	}
}
