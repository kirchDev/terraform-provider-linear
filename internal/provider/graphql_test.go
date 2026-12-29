package provider

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/kirchDev/terraform-provider-linear/internal/client"
)

// A scripted endpoint checks the document as well as the variables. The
// lifecycle mock deliberately accepts more shapes than Linear's public API.
func graphqlServer(t *testing.T, reply func(mockRequest) string) *client.Client {
	t.Helper()
	return client.New(graphqlServerURL(t, reply), "mock")
}

func graphqlServerURL(t *testing.T, reply func(mockRequest) string) string {
	t.Helper()
	return graphqlServerURLWithStatus(t, func(req mockRequest) (int, string) {
		return http.StatusOK, reply(req)
	})
}

func graphqlServerURLWithStatus(t *testing.T, reply func(mockRequest) (int, string)) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req mockRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decoding request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		recordMockRequest(t, req)
		w.Header().Set("Content-Type", "application/json")
		status, body := reply(req)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestShortMutationPayloadNames(t *testing.T) {
	for _, tc := range []struct {
		entity entity
		field  string
	}{
		{customerStatusEntity, "status"},
		{customerTierEntity, "tier"},
		{projectStatusEntity, "status"},
		{gitAutomationTargetBranchEntity, "targetBranch"},
	} {
		t.Run(tc.entity.name, func(t *testing.T) {
			c := graphqlServer(t, func(req mockRequest) string {
				suffix := "Create"
				if _, update := req.Variables["id"]; update {
					suffix = "Update"
				}
				op := tc.entity.name + suffix
				doc := strings.Join(strings.Fields(req.Query), " ")
				if !strings.Contains(doc, "mutation "+op+"(") || !strings.Contains(doc, "{ success "+tc.field+" { id ") {
					t.Errorf("unexpected document: %s", doc)
				}
				return fmt.Sprintf(`{"data":{%q:{"success":true,%q:{"id":"returned"}}}}`, op, tc.field)
			})
			var out ref
			if err := tc.entity.create(t.Context(), c, nil, nil, &out); err != nil || out.ID != "returned" {
				t.Fatalf("create = %+v, %v", out, err)
			}
			out = ref{}
			if err := tc.entity.update(t.Context(), c, "returned", nil, &out); err != nil || out.ID != "returned" {
				t.Fatalf("update = %+v, %v", out, err)
			}
		})
	}
}

func TestMutationRequiresSuccess(t *testing.T) {
	for _, body := range []string{
		`{"data":{}}`,
		`{"data":{"teamDelete":null}}`,
		`{"data":{"teamDelete":{}}}`,
		`{"data":{"teamDelete":{"success":false}}}`,
	} {
		c := graphqlServer(t, func(mockRequest) string { return body })
		if err := teamEntity.remove(t.Context(), c, "team"); err == nil {
			t.Errorf("accepted an unconfirmed delete: %s", body)
		}
	}

	c := graphqlServer(t, func(mockRequest) string {
		return `{"data":{"teamUpdate":{"success":false,"team":{"id":"a"}}}}`
	})
	if err := teamEntity.update(t.Context(), c, "a", nil, nil); err == nil {
		t.Fatal("discarding payload also discarded a rejected update")
	}
}

func TestMalformedReadDoesNotMeanDeleted(t *testing.T) {
	for _, body := range []string{`{"data":{}}`, `{"data":{"team":[]}}`} {
		c := graphqlServer(t, func(mockRequest) string { return body })
		var out ref
		if err := teamEntity.read(t.Context(), c, "abc", &out); err == nil || errors.Is(err, errConfirmedAbsent) {
			t.Errorf("malformed response %s reported as deletion or success: %v", body, err)
		}
	}
}

func TestConnectionRequiresCompletePages(t *testing.T) {
	for _, body := range []string{
		`{"data":{"teams":{"nodes":[]}}}`,
		`{"data":{"teams":{"nodes":[],"pageInfo":{}}}}`,
		`{"data":{"teams":{"nodes":[],"pageInfo":{"hasNextPage":null}}}}`,
		`{"data":{"teams":{"nodes":null,"pageInfo":{"hasNextPage":false}}}}`,
		`{"data":{"teams":{"nodes":[],"pageInfo":{"hasNextPage":true}}}}`,
		`{"data":{"teams":{"nodes":[],"pageInfo":{"hasNextPage":true,"endCursor":"repeat"}}}}`,
	} {
		var requests atomic.Int32
		c := graphqlServer(t, func(mockRequest) string {
			if requests.Add(1) > 2 {
				t.Error("pagination failed to terminate")
				return `{}`
			}
			return body
		})
		var out []ref
		if err := connection(t.Context(), c, "teams", "", "", "id", nil, &out); err == nil {
			t.Errorf("accepted incomplete page: %s", body)
		}
	}
}

func TestGitAutomationTargetBranchReadAndImport(t *testing.T) {
	c := graphqlServer(t, func(req mockRequest) string {
		switch {
		case strings.Contains(req.Query, "query teams("):
			return `{"data":{"teams":{"nodes":[{"id":"t"}],"pageInfo":{"hasNextPage":false}}}}`
		case !strings.Contains(req.Query, "targetBranch { id branchPattern isRegex team { id } }") || req.Variables["id"] != "t":
			t.Errorf("wrong target branch read: %s", req.Query)
			return `{}`
		case req.Variables["after"] == nil:
			return `{"data":{"team":{"id":"t","gitAutomationStates":{"nodes":[{"id":"a","team":{"id":"t"},"targetBranch":null}],"pageInfo":{"hasNextPage":true,"endCursor":"second"}}}}}`
		case req.Variables["after"] == "second":
			return `{"data":{"team":{"id":"t","gitAutomationStates":{"nodes":[{"id":"b","team":{"id":"t"},"targetBranch":{"id":"branch","branchPattern":"main","isRegex":false,"team":{"id":"t"}}}],"pageInfo":{"hasNextPage":false}}}}}`
		default:
			t.Error("unexpected cursor")
			return `{}`
		}
	})
	for _, team := range []string{"", "t"} {
		raw, err := findGitAutomation(t.Context(), c, team, "branch", true)
		if err != nil || !strings.Contains(string(raw), "main") {
			t.Fatalf("branch read = %s, %v", raw, err)
		}
		_, err = findGitAutomation(t.Context(), c, team, "unlinked", true)
		var unavailable *unobservableError
		if err == nil || errors.Is(err, errConfirmedAbsent) || errors.As(err, &unavailable) != (team != "") {
			t.Fatalf("unlinked branch with team %q: %v", team, err)
		}
	}
}

func TestCreateKeepsIDIfPipelinePaginationFails(t *testing.T) {
	ctx := t.Context()
	r := NewReleasePipelineResource().(*standardResource)
	r.client = graphqlServer(t, func(req mockRequest) string {
		if mockOperationName(req.Query) == "releasePipelineCreate" {
			return `{"data":{"releasePipelineCreate":{"success":true,"releasePipeline":{"id":"created","teams":{"nodes":[],"pageInfo":{"hasNextPage":true,"endCursor":"next"}}}}}}`
		}
		return `{"errors":[{"message":"cannot load next page"}]}`
	})
	model := releasePipelineModel{Name: types.StringValue("Pipeline"), Type: types.StringValue("scheduled"), IncludePathPatterns: types.ListNull(types.StringType), TeamIDs: types.SetNull(types.StringType)}
	plan := tfsdk.Plan{Schema: r.schema()}
	if diags := plan.Set(ctx, &model); diags.HasError() {
		t.Fatal(diags)
	}
	resp := resource.CreateResponse{State: tfsdk.State{Schema: r.schema(), Raw: tftypes.NewValue(plan.Raw.Type(), nil)}}
	r.Create(ctx, resource.CreateRequest{Plan: plan}, &resp)
	if !resp.Diagnostics.HasError() {
		t.Fatal("ignored pagination failure")
	}
	var id types.String
	if d := resp.State.GetAttribute(ctx, path.Root("id"), &id); d.HasError() || id.ValueString() != "created" {
		t.Fatalf("lost successful mutation ID: %v, %v, %v", id, d, resp.Diagnostics)
	}
}

func TestMembershipProtectsUserAndParentTeams(t *testing.T) {
	c := graphqlServer(t, func(req mockRequest) string {
		if !strings.Contains(req.Query, "teamMembershipDelete(id: $id, alsoLeaveParentTeams: false)") || req.Variables["id"] != "membership" {
			t.Errorf("membership delete did not preserve ancestor teams: %s", req.Query)
		}
		return `{"data":{"teamMembershipDelete":{"success":true}}}`
	})
	if err := teamMembershipEntity.remove(t.Context(), c, "membership"); err != nil {
		t.Fatal(err)
	}
	for _, row := range []string{
		`{"id":"membership","team":{"id":"team"}}`,
		`{"id":"membership","team":{"id":"team"},"user":{"id":"other"}}`,
		`{"id":"membership","team":{"id":"other"},"user":{"id":"user"}}`,
		`{"id":"membership","team":{},"user":{"id":"user"}}`,
	} {
		model := teamMembershipModel{TeamID: types.StringValue("team"), UserID: types.StringValue("user")}
		if err := model.decode(t.Context(), json.RawMessage(row)); err == nil {
			t.Errorf("accepted a different membership: %s", row)
		}
	}
}

func TestGitAutomationTargetBranchDeletePreflight(t *testing.T) {
	for _, tc := range []struct {
		name, second string
		allow        bool
	}{
		{"linked on later page", `{"id":"rule","team":{"id":"team"},"targetBranch":{"id":"branch","team":{"id":"team"},"branchPattern":"main","isRegex":false}}`, false},
		{"missing branch selection", `{"id":"rule","team":{"id":"team"}}`, false},
		{"missing rule ID", `{"team":{"id":"team"},"targetBranch":null}`, false},
		{"different branch", `{"id":"rule","team":{"id":"team"},"targetBranch":{"id":"other","team":{"id":"team"},"branchPattern":"main","isRegex":false}}`, true},
		{"unscoped rule", `{"id":"rule","team":{"id":"team"},"targetBranch":null}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var deletes atomic.Int32
			r := NewGitAutomationTargetBranchResource().(*gitAutomationTargetBranchResource)
			r.client = graphqlServer(t, func(req mockRequest) string {
				if strings.Contains(req.Query, "mutation ") {
					if mockOperationName(req.Query) != "gitAutomationTargetBranchDelete" || req.Variables["id"] != "branch" {
						t.Errorf("unexpected write: %s", req.Query)
					}
					deletes.Add(1)
					return `{"data":{"gitAutomationTargetBranchDelete":{"success":true}}}`
				}
				if mockOperationName(req.Query) == "administrableTeams" {
					return `{"data":{"administrableTeams":{"nodes":[{"id":"team"}],"pageInfo":{"hasNextPage":false}}}}`
				}
				if req.Variables["includeArchived"] != true || req.Variables["id"] != "team" {
					t.Errorf("incomplete preflight: %v", req.Variables)
				}
				if req.Variables["after"] == nil {
					return `{"data":{"team":{"id":"team","gitAutomationStates":{"nodes":[],"pageInfo":{"hasNextPage":true,"endCursor":"next"}}}}}`
				}
				return `{"data":{"team":{"id":"team","gitAutomationStates":{"nodes":[` + tc.second + `],"pageInfo":{"hasNextPage":false}}}}}`
			})
			err := r.removeBranch(t.Context(), "team", "branch")
			if (err == nil) != tc.allow || (deletes.Load() == 1) != tc.allow {
				t.Fatalf("delete allowed=%t, err=%v, deletes=%d", tc.allow, err, deletes.Load())
			}
		})
	}
}

func TestUpdateVerifiesTheMutationReceipt(t *testing.T) {
	for _, row := range []string{"null", "{}", `{"id":"other"}`} {
		c := graphqlServer(t, func(mockRequest) string {
			return `{"data":{"teamUpdate":{"success":true,"team":` + row + `}}}`
		})
		if err := teamEntity.update(t.Context(), c, "expected", map[string]any{"name": "new"}, nil); err == nil {
			t.Errorf("accepted a missing or wrong update receipt: %s", row)
		}
	}
}

func TestDirectReadRequiresEverySelectedAttribute(t *testing.T) {
	const fields = "id title team { id } users(first: 250) { nodes { id } pageInfo { hasNextPage endCursor } } flag"
	for _, row := range []string{
		`{"id":"a","team":null,"users":{},"flag":true}`,
		`{"id":"a","title":"good","team":{},"users":{},"flag":true}`,
		`{"id":"a","title":"good","team":{"id":""},"users":{},"flag":true}`,
		`{"id":"a","title":"good","team":{"id":"t"},"flag":true}`,
		`{"id":"a","title":"good","team":null,"users":{}}`,
	} {
		if err := checkResourceFields(json.RawMessage(row), fields); err == nil {
			t.Errorf("accepted incomplete resource: %s", row)
		}
	}
	if err := checkResourceFields(json.RawMessage(`{"id":"a","title":"good","team":null,"users":{},"flag":false}`), fields); err != nil {
		t.Errorf("nullable reference or false value rejected: %v", err)
	}
}
