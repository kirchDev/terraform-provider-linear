package provider

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

const roleTargetID = "00000000-0000-4000-8000-000000000001"
const roleViewerID = "00000000-0000-4000-8000-000000000002"

func roleFixture(id, role string) map[string]any {
	return map[string]any{
		"id": id, "admin": role == "admin", "app": role == "app", "owner": role == "owner", "guest": role == "guest",
		"active": true, "isMe": id == roleViewerID, "organization": map[string]any{"id": "workspace", "scimEnabled": false},
	}
}

func graphqlData(t *testing.T, data map[string]any) string {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"data": data})
	if err != nil {
		t.Errorf("encode GraphQL fixture: %v", err)
	}
	return string(raw)
}

func TestUserRoleRejectsUnsafeChanges(t *testing.T) {
	for _, tc := range []struct {
		name, desired string
		user, viewer  map[string]any
	}{
		{"wrong subject", "admin", map[string]any{"id": "other"}, nil},
		{"self by id", "admin", nil, map[string]any{"id": roleTargetID}},
		{"self by flag", "admin", map[string]any{"isMe": true}, nil},
		{"missing self flag", "admin", map[string]any{"isMe": nil}, nil},
		{"inactive member", "guest", map[string]any{"active": false}, nil},
		{"inactive viewer", "admin", nil, map[string]any{"active": false}},
		{"viewer is not caller", "admin", nil, map[string]any{"isMe": false}},
		{"missing viewer id", "admin", nil, map[string]any{"id": nil}},
		{"missing viewer flags", "admin", nil, map[string]any{"guest": nil}},
		{"missing target flags", "admin", map[string]any{"admin": nil}, nil},
		{"ambiguous guest", "admin", map[string]any{"admin": true, "guest": true}, nil},
		{"ambiguous owner", "admin", map[string]any{"admin": true, "owner": true}, nil},
		{"ambiguous viewer", "admin", nil, map[string]any{"owner": true}},
		{"service target", "admin", map[string]any{"app": true}, nil},
		{"service viewer", "admin", nil, map[string]any{"app": true}},
		{"unknown target org", "admin", map[string]any{"organization": nil}, nil},
		{"unknown viewer org", "admin", nil, map[string]any{"organization": nil}},
		{"wrong workspace", "admin", map[string]any{"organization": map[string]any{"id": "other", "scimEnabled": false}}, nil},
		{"missing target SCIM", "admin", map[string]any{"organization": map[string]any{"id": "workspace"}}, nil},
		{"missing viewer SCIM", "admin", nil, map[string]any{"organization": map[string]any{"id": "workspace"}}},
		{"SCIM enabled", "admin", map[string]any{"organization": map[string]any{"id": "workspace", "scimEnabled": true}}, nil},
		{"SCIM on viewer", "admin", nil, map[string]any{"organization": map[string]any{"id": "workspace", "scimEnabled": true}}},
		{"non-admin caller", "admin", nil, map[string]any{"admin": false}},
		{"admin granting ownership", "owner", nil, nil},
		{"admin removing ownership", "user", map[string]any{"owner": true}, nil},
		{"destination app", "app", nil, nil},
		{"nonexistent role", "member", nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target, caller := roleFixture(roleTargetID, "user"), roleFixture(roleViewerID, "admin")
			for k, v := range tc.user {
				target[k] = v
			}
			for k, v := range tc.viewer {
				caller[k] = v
			}
			c := graphqlServer(t, func(req mockRequest) string {
				if mockOperationName(req.Query) != "userRoleAccess" {
					t.Errorf("unexpected operation: %s", req.Query)
				}
				return graphqlData(t, map[string]any{"user": target, "viewer": caller})
			})
			if err := setRole(t.Context(), c, roleTargetID, tc.desired); err == nil {
				t.Fatal("unsafe change accepted")
			}
		})
	}
}

func TestUserRoleRequiresConfirmationAndReadback(t *testing.T) {
	for _, tc := range []struct {
		name, payload, user string
		wantReads           int32
	}{
		{"missing success", `{}`, "", 0},
		{"denied", `{"success":false}`, "", 0},
		{"read failed", `{"success":true}`, "", 1},
		{"wrong role", `{"success":true}`, "user", 1},
		{"wrong id", `{"success":true}`, "other", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var writes, reads atomic.Int32
			c := graphqlServer(t, func(req mockRequest) string {
				switch mockOperationName(req.Query) {
				case "userRoleAccess":
					return graphqlData(t, map[string]any{"user": roleFixture(roleTargetID, "user"), "viewer": roleFixture(roleViewerID, "admin")})
				case "userChangeRole":
					writes.Add(1)
					return `{"data":{"userChangeRole":` + tc.payload + `}}`
				case "user":
					reads.Add(1)
					if tc.user == "" {
						return `{"data":{"user":null}}`
					}
					if tc.user == "other" {
						return graphqlData(t, map[string]any{"user": roleFixture("other", "admin")})
					}
					return graphqlData(t, map[string]any{"user": roleFixture(roleTargetID, tc.user)})
				default:
					t.Errorf("unexpected query %s", req.Query)
					return `{}`
				}
			})
			if err := setRole(t.Context(), c, roleTargetID, "admin"); err == nil || writes.Load() != 1 || reads.Load() != tc.wantReads {
				t.Fatalf("error %v, %d writes and %d reads", err, writes.Load(), reads.Load())
			}
		})
	}
}

func TestAccUserRoleAdoption(t *testing.T) {
	var mu sync.Mutex
	var writes []string
	current := "user"
	url := graphqlServerURL(t, func(req mockRequest) string {
		mu.Lock()
		defer mu.Unlock()
		if req.Variables["id"] != roleTargetID {
			t.Errorf("unexpected user ID: %v", req.Variables)
		}
		switch mockOperationName(req.Query) {
		case "userRoleAccess":
			if strings.Count(req.Query, "scimEnabled") != 2 || strings.Count(req.Query, "isMe") != 2 {
				t.Error("missing access checks")
			}
			return graphqlData(t, map[string]any{"user": roleFixture(roleTargetID, current), "viewer": roleFixture(roleViewerID, "owner")})
		case "userChangeRole":
			if !strings.Contains(req.Query, "$role: UserRoleType!") || len(req.Variables) != 2 {
				t.Errorf("unexpected change: %s %v", req.Query, req.Variables)
			}
			current, _ = req.Variables["role"].(string)
			writes = append(writes, current)
			return `{"data":{"userChangeRole":{"success":true}}}`
		case "user":
			return graphqlData(t, map[string]any{"user": roleFixture(roleTargetID, current)})
		default:
			t.Errorf("unexpected operation: %s", req.Query)
			return `{}`
		}
	})
	config := func(role string) string {
		return providerConfig(url) + fmt.Sprintf(`
resource "linear_user_role" "member" {
  user_id = %q
  role = %q
}
`, roleTargetID, role)
	}
	const address = "linear_user_role.member"
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config("user"), Check: resource.TestCheckResourceAttr(address, "id", roleTargetID)},
			{Config: config("user"), ResourceName: address, ImportState: true, ImportStateVerify: true},
			{Config: config("admin"), ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate)}}},
			{Config: config("admin"), ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}},
			{Config: config("owner"), Check: resource.TestCheckResourceAttr(address, "role", "owner")},
			{Config: config("guest"), Check: resource.TestCheckResourceAttr(address, "role", "guest")},
		},
	})
	mu.Lock()
	defer mu.Unlock()
	if strings.Join(writes, ",") != "admin,owner,guest" || current != "guest" {
		t.Fatalf("unexpected writes or destroy side effect: %v, role = %s", writes, current)
	}
}
