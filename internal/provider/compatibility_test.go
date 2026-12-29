package provider

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/kirchDev/terraform-provider-linear/internal/client"
)

func TestPublicDocumentsHaveNoInternalSelections(t *testing.T) {
	for field := range internalWorkspaceInputs {
		if field == "customersEnabled" || field == "customersConfiguration" || field == "themeSettings" {
			continue // Public for reading only.
		}
		if selects(organizationFields, field) {
			t.Errorf("public organization query includes %s", field)
		}
	}
	for _, field := range []string{"private", "joinByDefault", "slackNewIssue", "slackIssueComments", "slackIssueStatuses", "slackAutoCreateProjectChannel", "inheritSlackAutoCreateProjectChannel"} {
		if selects(teamEntity.fields, field) || selects(teamDataSourceFields, field) {
			t.Errorf("public team query includes %s", field)
		}
	}
	if selects(integrationsSettingsEntity.fields, "slackIssueCreated") || strings.Contains(triageResponsibilityEntity.fields, "assignmentIndex") {
		t.Error("removed or deprecated selections remain")
	}
}

func TestCompatibilityReadUsesPublicFieldsByDefault(t *testing.T) {
	var requests atomic.Int32
	c := graphqlServer(t, func(req mockRequest) string {
		requests.Add(1)
		if strings.Contains(req.Query, "workingDays") || strings.Contains(req.Query, "ipRestrictions") {
			t.Errorf("unexpected legacy selection %s", req.Query)
		}
		return graphqlData(t, map[string]any{"organization": projectedMockFields(req.Query, "organization", map[string]any{"id": "a", "suggestedBranchNameEnabled": true})})
	})
	m := workspaceSettingsModel{WorkingDays: types.ListUnknown(types.Float64Type)}
	var d diag.Diagnostics
	raw, _, err := (&workspaceSettingsResource{client: c}).readOrganization(t.Context(), &m, &d)
	if err != nil || m.decode(t.Context(), raw) != nil || len(d) != 0 || requests.Load() != 1 {
		t.Fatalf("read = %s, %v, %v", raw, err, d)
	}
	if !m.SuggestedBranchNameEnabled.ValueBool() || !m.WorkingDays.IsNull() || !m.GeneratedUpdatesEnabled.IsNull() {
		t.Fatalf("missing fields acquired invented defaults: %+v", m)
	}
}

func TestRejectedLegacySelectionKeepsPreviousValues(t *testing.T) {
	var requests atomic.Int32
	c := graphqlServer(t, func(req mockRequest) string {
		if requests.Add(1) == 1 {
			if !strings.Contains(req.Query, "joinByDefault") || strings.Contains(req.Query, "slackAutoCreateProjectChannel") {
				t.Errorf("unexpected legacy selection: %s", req.Query)
			}
			return `{"errors":[{"message":"Cannot query field joinByDefault","extensions":{"code":"GRAPHQL_VALIDATION_FAILED"}}]}`
		}
		if strings.Contains(req.Query, "joinByDefault") {
			t.Errorf("fallback used internal selection: %s", req.Query)
		}
		return graphqlData(t, map[string]any{"team": projectedMockFields(req.Query, "team", map[string]any{"id": "t", "visibility": "restricted"})})
	})
	m := teamModel{ID: types.StringValue("t"), JoinByDefault: types.BoolValue(true)}
	r := &standardResource{client: c, entity: teamEntity}
	var d diag.Diagnostics
	raw, unavailable, err := r.read(t.Context(), &m, &d)
	if err != nil || m.decode(t.Context(), raw) != nil || len(d) != 1 || d.HasError() || unavailable != "joinByDefault" || requests.Load() != 2 {
		t.Fatalf("read = %s, %v, %v", raw, err, d)
	}
	if !m.JoinByDefault.ValueBool() || m.Visibility.ValueString() != "restricted" || m.Private.ValueBool() {
		t.Fatalf("incorrect fallback state: %+v", m)
	}
	var second diag.Diagnostics
	if _, cached, err := r.read(t.Context(), &m, &second); err != nil || cached != unavailable || requests.Load() != 3 || len(second) != 0 {
		t.Fatalf("repeated compatibility fallback: requests=%d error=%v diagnostics=%v", requests.Load(), err, second)
	}
	if err := m.decode(t.Context(), json.RawMessage(`{"id":"t","joinByDefault":null,"visibility":"private"}`)); err != nil ||
		!m.JoinByDefault.IsNull() || !m.Private.ValueBool() {
		t.Fatalf("explicit null was not applied: %+v, %v", m, err)
	}
}

func TestCompatibilityNeverMasksPermissionErrors(t *testing.T) {
	want := &client.APIError{Errors: []client.GraphQLError{{Message: "not authorized"}}}
	var d diag.Diagnostics
	calls := 0
	_, _, err := readCompatible(client.New("", "mock"), "id", "workingDays", func(string) (json.RawMessage, error) {
		calls++
		return nil, want
	}, &d)
	if !errors.Is(err, want) || calls != 1 || len(d) != 0 {
		t.Fatalf("calls=%d, error=%v, diagnostics=%v", calls, err, d)
	}
}

func TestLinearValidationFailurePreservesLegacyState(t *testing.T) {
	for _, tc := range []struct {
		root, selection, attribute string
		newResource                func() resource.Resource
	}{
		{"team", "joinByDefault", "join_by_default", NewTeamResource},
		{"organization", "generatedUpdatesEnabled", "generated_updates_enabled", NewWorkspaceSettingsResource},
	} {
		for _, status := range []int{http.StatusBadRequest, http.StatusOK} {
			t.Run(tc.root+"/"+http.StatusText(status), func(t *testing.T) {
				var calls atomic.Int32
				url := graphqlServerURLWithStatus(t, func(req mockRequest) (int, string) {
					call := calls.Add(1)
					if !strings.HasPrefix(strings.TrimSpace(req.Query), "query ") ||
						strings.Contains(req.Query, tc.selection) != (call == 1) {
						t.Errorf("unexpected request %d: %s", call, req.Query)
					}
					if call == 1 {
						return status, mockValidationFailure("Cannot query field " + tc.selection)
					}
					live := projectedMockFields(req.Query, tc.root, map[string]any{"id": "a", "name": "Current"})
					return http.StatusOK, graphqlData(t, map[string]any{tc.root: live})
				})
				ctx := t.Context()
				r := tc.newResource()
				var cfg resource.ConfigureResponse
				r.(resource.ResourceWithConfigure).Configure(ctx, resource.ConfigureRequest{ProviderData: client.New(url, "mock")}, &cfg)
				var schema resource.SchemaResponse
				r.Schema(ctx, resource.SchemaRequest{}, &schema)
				if cfg.Diagnostics.HasError() || schema.Diagnostics.HasError() {
					t.Fatal(cfg.Diagnostics, schema.Diagnostics)
				}
				state := tfsdk.State{Schema: schema.Schema, Raw: tftypes.NewValue(schema.Schema.Type().TerraformType(ctx), nil)}
				for key, value := range map[string]any{"id": "a", "name": "Previous", tc.attribute: true} {
					if d := state.SetAttribute(ctx, path.Root(key), value); d.HasError() {
						t.Fatal(d)
					}
				}
				var resp resource.ReadResponse
				resp.Private = emptyPrivate(resp.Private)
				r.Read(ctx, resource.ReadRequest{State: state}, &resp)
				marker, d := resp.Private.GetKey(ctx, unavailableKey)
				if d.HasError() || string(marker) != `"`+tc.selection+`"` {
					t.Fatalf("private selection: %q, diagnostics: %v", marker, d)
				}
				if calls.Load() != 2 || resp.Diagnostics.HasError() || len(resp.Diagnostics) != 1 ||
					!strings.Contains(resp.Diagnostics[0].Detail(), tc.selection) {
					t.Fatalf("calls=%d, diagnostics=%v", calls.Load(), resp.Diagnostics)
				}
				var id, name types.String
				var legacy types.Bool
				for key, out := range map[string]any{"id": &id, "name": &name, tc.attribute: &legacy} {
					if d := resp.State.GetAttribute(ctx, path.Root(key), out); d.HasError() {
						t.Fatal(d)
					}
				}
				if id.ValueString() != "a" || name.ValueString() != "Current" || !legacy.ValueBool() {
					t.Fatalf("unexpected refreshed state: %v", resp.State.Raw)
				}
			})
		}
	}
}

func TestPrivateCreateNeverRetriesInPublic(t *testing.T) {
	for _, status := range []int{http.StatusBadRequest, http.StatusOK} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			var requests atomic.Int32
			url := graphqlServerURLWithStatus(t, func(req mockRequest) (int, string) {
				requests.Add(1)
				input, _ := req.Variables["input"].(map[string]any)
				if input["private"] != true {
					t.Error("private team creation omitted the privacy flag")
				}
				return status, mockValidationFailure("Field private is not defined by type TeamCreateInput")
			})
			m := teamModel{Name: types.StringValue("Private"), Private: types.BoolValue(true)}
			err := teamEntity.create(t.Context(), client.New(url, "mock"), m.input(t.Context(), false), nil, nil)
			if requests.Load() != 1 || err == nil || !strings.Contains(err.Error(), "import") {
				t.Fatalf("attempts=%d, error=%v", requests.Load(), err)
			}
		})
	}
}

func TestMembershipDoesNotDefaultOwnership(t *testing.T) {
	m := teamMembershipModel{TeamID: types.StringValue("t"), UserID: types.StringValue("u")}
	if _, sent := m.input(t.Context(), false)["owner"]; sent {
		t.Fatal("sent a default owner value")
	}
	if err := m.decode(t.Context(), json.RawMessage(`{"id":"a","owner":true,"team":{"id":"t"},"user":{"id":"u"}}`)); err != nil {
		t.Fatal(err)
	}
	updated := m
	updated.SortOrder = types.Float64Value(7)
	in := changedInput(updated.input(t.Context(), true), m.input(t.Context(), true))
	if len(in) != 1 || in["sortOrder"] != float64(7) {
		t.Fatalf("unexpected owner write: %v", in)
	}
}

func TestTeamRetirementIsAlwaysASeparateRequest(t *testing.T) {
	const when = "2026-01-02T03:04:05Z"
	for _, restore := range []bool{false, true} {
		var n atomic.Int32
		c := graphqlServer(t, func(req mockRequest) string {
			in, _ := req.Variables["input"].(map[string]any)
			value, retirement := in["retiredAt"]
			if len(in) != 1 || retirement != (restore == (n.Add(1) == 1)) {
				t.Errorf("wrong order or mixed update: %v", in)
			}
			if retirement && ((restore && value != nil) || (!restore && value != when)) {
				t.Errorf("incorrect retirement value: %v", value)
			}
			return `{"data":{"teamUpdate":{"success":true,"team":{"id":"t"}}}}`
		})
		in := map[string]any{"name": "new"}
		stamp := when
		if restore {
			stamp = ""
		}
		putRetirement(in, types.StringValue(stamp))
		if err := updateTeam(t.Context(), c, "t", in); err != nil || n.Load() != 2 {
			t.Fatalf("requests=%d, err=%v", n.Load(), err)
		}
	}
	normalized := "2026-01-02T03:04:05.000Z"
	if got := timestampValue(types.StringValue(when), &normalized); got.ValueString() != when {
		t.Fatalf("equivalent timestamp drifted: %v", got)
	}
}

// The framework initializes Private before each RPC. Its concrete type
// belongs to the framework's internal packages.
func emptyPrivate[T any](_ *T) *T { return new(T) }

func TestUnavailableTeamSettingsLeaveStateWithoutAWrite(t *testing.T) {
	ctx := t.Context()
	r := NewTeamResource().(*teamResource)
	r.client = client.New("", "mock")
	state := teamModel{
		ID: types.StringValue("t"), Name: types.StringValue("Platform"),
		JoinByDefault: types.BoolValue(true), SlackAutoCreateProjectChannel: types.BoolValue(true),
	}
	config := teamModel{Name: state.Name, SlackAutoCreateProjectChannel: state.SlackAutoCreateProjectChannel}
	schema := r.schema()
	stored, configured := tfsdk.State{Schema: schema}, tfsdk.State{Schema: schema}
	if d := stored.Set(ctx, &state); d.HasError() {
		t.Fatal(d)
	}
	if d := configured.Set(ctx, &config); d.HasError() {
		t.Fatal(d)
	}
	req := resource.ModifyPlanRequest{State: stored, Config: tfsdk.Config{Schema: schema, Raw: configured.Raw}, Plan: tfsdk.Plan{Schema: schema, Raw: stored.Raw}}
	// A rejection for another resource or a different selection cannot
	// establish that this resource's stored fields are unreadable.
	r.client.RejectSelection(teamEntity.fields + " " + compatibilityFields(state.legacyValues()))
	for _, marker := range []string{"", `"joinByDefault"`, `{"name":"joinByDefault"}`} {
		req.Private = emptyPrivate(req.Private)
		if d := req.Private.SetKey(ctx, unavailableKey, []byte(marker)); d.HasError() {
			t.Fatal(d)
		}
		resp := resource.ModifyPlanResponse{Plan: req.Plan}
		r.ModifyPlan(ctx, req, &resp)
		if resp.Diagnostics.HasError() || !resp.Plan.Raw.Equal(stored.Raw) {
			t.Fatalf("changed plan without matching evidence %s: %v", marker, resp.Diagnostics)
		}
	}

	r.client = client.New("", "mock")
	resp := resource.ModifyPlanResponse{Plan: req.Plan}
	req.Private = emptyPrivate(req.Private)
	unavailableFields(compatibilityFields(state.legacyValues())).save(ctx, req.Private, &resp.Diagnostics)
	r.ModifyPlan(ctx, req, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatal(resp.Diagnostics)
	}
	var result teamModel
	if d := resp.Plan.Get(ctx, &result); d.HasError() {
		t.Fatal(d)
	}
	if !result.JoinByDefault.IsNull() || !result.SlackAutoCreateProjectChannel.ValueBool() {
		t.Fatal("failed to distinguish omitted and configured legacy settings")
	}
	if changes := changedInput(result.input(ctx, true), state.input(ctx, true)); len(changes) != 0 {
		t.Fatalf("dropping unavailable settings attempted a write: %v", changes)
	}

	// An unresolved expression is still configured.
	if d := configured.SetAttribute(ctx, path.Root("join_by_default"), types.BoolUnknown()); d.HasError() {
		t.Fatal(d)
	}
	req.Config.Raw = configured.Raw
	resp = resource.ModifyPlanResponse{Plan: req.Plan}
	r.ModifyPlan(ctx, req, &resp)
	if resp.Diagnostics.HasError() || !resp.Plan.Raw.Equal(stored.Raw) {
		t.Fatal("dropped a setting with unknown configuration", resp.Diagnostics)
	}
}

// Older states could contain both the retired toggle and the different
// value of its replacement. A plan with -refresh=false must compare the new
// configuration to the stored canonical value, as a refreshed plan would.
func TestLegacySlackAliasUsesCanonicalState(t *testing.T) {
	ctx := t.Context()
	r := NewIntegrationsSettingsResource().(*integrationsSettingsResource)
	schema := r.schema()
	stored := func(m integrationsSettingsModel) tfsdk.State {
		t.Helper()
		state := tfsdk.State{Schema: schema}
		if d := state.Set(ctx, &m); d.HasError() {
			t.Fatal(d)
		}
		return state
	}
	for _, refresh := range []bool{false, true} {
		prior := integrationsSettingsModel{
			ID: types.StringValue("s"), TeamID: types.StringValue("t"),
			SlackIssueCreated: types.BoolValue(true), SlackIssueAddedToView: types.BoolValue(false),
		}
		if refresh {
			err := prior.decode(ctx, []byte(`{"id":"s","team":{"id":"t"},"slackIssueAddedToView":false}`))
			if err != nil {
				t.Fatal(err)
			}
		}
		for _, test := range []struct {
			name         string
			old, current types.Bool
			write        bool
		}{
			{"canonical", types.BoolNull(), types.BoolValue(false), false},
			{"legacy", types.BoolValue(true), types.BoolNull(), true},
			{"same", types.BoolValue(false), types.BoolValue(false), false},
			{"omitted", types.BoolNull(), types.BoolNull(), false},
		} {
			t.Run(test.name, func(t *testing.T) {
				config := integrationsSettingsModel{SlackIssueCreated: test.old, SlackIssueAddedToView: test.current}
				plan := prior
				plan.SlackIssueCreated = test.old
				if !test.current.IsNull() {
					plan.SlackIssueAddedToView = test.current
				}
				req := resource.ModifyPlanRequest{State: stored(prior),
					Config: tfsdk.Config{Schema: schema, Raw: stored(config).Raw},
					Plan:   tfsdk.Plan{Schema: schema, Raw: stored(plan).Raw}}
				resp := resource.ModifyPlanResponse{Plan: req.Plan}
				r.ModifyPlan(ctx, req, &resp)
				if resp.Diagnostics.HasError() || len(resp.RequiresReplace) > 0 {
					t.Fatal("migration rejected or replaced existing destination", resp.Diagnostics)
				}
				var result integrationsSettingsModel
				if d := resp.Plan.Get(ctx, &result); d.HasError() {
					t.Fatal(d)
				}
				if !result.TeamID.Equal(prior.TeamID) {
					t.Fatal("lost existing destination")
				}
				changes := changedInput(result.input(ctx, true), prior.input(ctx, true))
				if test.write {
					if len(changes) != 1 || changes["slackIssueAddedToView"] != true {
						t.Fatalf("expected exactly one canonical change, got %v", changes)
					}
				} else if len(changes) != 0 {
					t.Fatalf("unexpected migration write: %v", changes)
				}
			})
		}
	}
}

func TestCompatibilityFallbackRequiresExplicitSchemaRejection(t *testing.T) {
	const rejection = `"code":"GRAPHQL_VALIDATION_FAILED","type":"graphql error"`
	for _, body := range []string{
		`{"errors":[{"message":"Cannot query field x"}]}`,
		`{"errors":[{"extensions":{"type":"graphql error"}}]}`,
		`{"errors":[{"extensions":{"type":"graphql error","code":"GRAPHQL_PARSE_FAILED"}}]}`,
		`{"errors":[{"extensions":{"type":"graphql error","code":"FORBIDDEN"}}]}`,
		`{"errors":[{"path":["team"],"extensions":{` + rejection + `}}]}`,
		`{"data":{"team":null},"errors":[{"extensions":{` + rejection + `}}]}`,
		`{"errors":[{"extensions":{` + rejection + `}},{"extensions":{"type":"authentication error"}}]}`,
		`{"errors":[{"extensions":{` + rejection + `,"http":{"status":403}}}]}`,
		`{"errors":[{"extensions":{` + rejection + `,"statusCode":401,"http":{"status":400}}}]}`,
		`{"errors":[{"extensions":{` + rejection + `,"http":"invalid"}}]}`,
		`{"errors":[{"message":"Cannot query field x","extensions":{"type":"EntityNotFoundError"}}]}`,
		`{"errors":[{"extensions":{"code":"GRAPHQL_VALIDATION_FAILED","type":"forbidden"}}]}`,
		`{"errors":[{"extensions":{"code":"GRAPHQL_VALIDATION_FAILED","statusCode":403}}]}`,
		`{"errors":[{"path":["team"],"extensions":{"code":"GRAPHQL_VALIDATION_FAILED"}}]}`,
		`{"data":{"team":{"id":"a"}},"errors":[{"extensions":{"code":"GRAPHQL_VALIDATION_FAILED"}}]}`,
	} {
		var calls atomic.Int32
		c := graphqlServer(t, func(mockRequest) string { calls.Add(1); return body })
		r := NewTeamResource().(*teamResource)
		r.client = c
		m := teamModel{ID: types.StringValue("a"), JoinByDefault: types.BoolValue(true)}
		var d diag.Diagnostics
		if _, _, err := r.read(t.Context(), &m, &d); err == nil || calls.Load() != 1 || len(d) != 0 {
			t.Errorf("unexpected fallback for %s: %v, %d calls, %v", body, err, calls.Load(), d)
		}
	}
}

func TestFailedLegacyRefreshPreservesPrivateState(t *testing.T) {
	ctx := t.Context()
	for _, previous := range []string{"", `"slackAutoCreateProjectChannel"`} {
		for _, failPublic := range []bool{false, true} {
			r := NewTeamResource().(*teamResource)
			url := graphqlServerURLWithStatus(t, func(req mockRequest) (int, string) {
				if failPublic && strings.Contains(req.Query, "joinByDefault") {
					return http.StatusBadRequest, mockValidationFailure("Cannot query field joinByDefault")
				}
				return http.StatusForbidden, `{"errors":[{"extensions":{"code":"FORBIDDEN"}}]}`
			})
			r.client = client.New(url, "mock")
			req := resource.ReadRequest{State: tfsdk.State{Schema: r.schema()}}
			req.Private = emptyPrivate(req.Private)
			if d := req.Private.SetKey(ctx, unavailableKey, []byte(previous)); d.HasError() {
				t.Fatal(d)
			}
			m := teamModel{ID: types.StringValue("t"), JoinByDefault: types.BoolValue(true)}
			if d := req.State.Set(ctx, &m); d.HasError() {
				t.Fatal(d)
			}
			resp := resource.ReadResponse{Private: req.Private}
			r.Read(ctx, req, &resp)
			marker, d := resp.Private.GetKey(ctx, unavailableKey)
			if !resp.Diagnostics.HasError() || d.HasError() || string(marker) != previous || !resp.State.Raw.Equal(req.State.Raw) {
				t.Fatalf("failed refresh must keep state and selection %q, got %q with %v", previous, marker, resp.Diagnostics)
			}
		}
	}
}

func TestValidationCodeCannotOverrideHTTPPermissions(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			var calls atomic.Int32
			url := graphqlServerURLWithStatus(t, func(mockRequest) (int, string) {
				calls.Add(1)
				return status, mockValidationFailure("Cannot query field joinByDefault")
			})
			r := NewTeamResource().(*teamResource)
			r.client = client.New(url, "mock")
			m := teamModel{ID: types.StringValue("a"), JoinByDefault: types.BoolValue(true)}
			var d diag.Diagnostics
			_, _, err := r.read(t.Context(), &m, &d)
			var api *client.APIError
			if !errors.As(err, &api) || api.StatusCode != status || calls.Load() != 1 || len(d) != 0 {
				t.Fatalf("error=%v, calls=%d, diagnostics=%v", err, calls.Load(), d)
			}
		})
	}
}

func TestCleanupReadSelectionRequiresMatchingEvidence(t *testing.T) {
	ctx := t.Context()
	before := teamModel{
		JoinByDefault:                        types.BoolValue(true),
		InheritSlackAutoCreateProjectChannel: types.BoolValue(false),
		SlackAutoCreateProjectChannel:        types.BoolValue(true),
	}
	plan := before
	plan.SlackAutoCreateProjectChannel = types.BoolNull()
	plan.JoinByDefault = types.BoolValue(false)
	unchanged := plan
	unchanged.JoinByDefault = before.JoinByDefault
	unknown := before
	unknown.SlackAutoCreateProjectChannel = types.BoolUnknown()

	for _, tc := range []struct {
		name, marker string
		plan         teamModel
		want         string
		deferRead    bool
	}{
		{"missing marker", "", plan, legacyFields(&plan), false},
		{"different selection", "joinByDefault", plan, legacyFields(&plan), false},
		{"no removal", legacyFields(&before), before, legacyFields(&before), false},
		{"unknown value", legacyFields(&before), unknown, legacyFields(&unknown), false},
		{"cleanup only", legacyFields(&before), unchanged, "", true},
		{"also changing join policy", legacyFields(&before), plan, "joinByDefault", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var req resource.UpdateRequest
			req.Private = emptyPrivate(req.Private)
			var diags diag.Diagnostics
			unavailableFields(tc.marker).save(ctx, req.Private, &diags)
			got := updateLegacyFields(ctx, req.Private, &before, &tc.plan, &diags)
			if got != tc.want || diags.HasError() || len(diags) > 1 || (len(diags) == 1) != tc.deferRead {
				t.Fatalf("read selection %q, want %q, diagnostics: %v", got, tc.want, diags)
			}
			if tc.deferRead && (!strings.Contains(diags[0].Detail(), "inheritSlackAutoCreateProjectChannel") ||
				(got != "" && strings.Contains(diags[0].Detail(), got))) {
				t.Fatal("warning must identify only unverified settings", diags)
			}
		})
	}
}

func TestCleanupStillVerifiesPublicRead(t *testing.T) {
	ctx := t.Context()
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{"permission", http.StatusForbidden, `{"errors":[{"extensions":{"code":"FORBIDDEN"}}]}`},
		{"partial", http.StatusOK, `{"data":{"team":{"id":"a","name":"Team"}}}`},
		{"validation", http.StatusBadRequest, mockValidationFailure("Cannot query a public field")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			url := graphqlServerURLWithStatus(t, func(req mockRequest) (int, string) {
				calls.Add(1)
				if !strings.HasPrefix(req.Query, "query ") || strings.Contains(req.Query, "joinByDefault") ||
					strings.Contains(req.Query, "slackAutoCreateProjectChannel") {
					t.Errorf("unexpected cleanup request: %s", req.Query)
				}
				return tc.status, tc.body
			})
			r := NewTeamResource().(*teamResource)
			r.client = client.New(url, "mock")
			prior := teamModel{
				ID: types.StringValue("a"), Name: types.StringValue("Team"),
				JoinByDefault: types.BoolValue(true), SlackAutoCreateProjectChannel: types.BoolValue(true),
			}
			plan := prior
			plan.SlackAutoCreateProjectChannel = types.BoolNull()
			req := resource.UpdateRequest{State: tfsdk.State{Schema: r.schema()}, Plan: tfsdk.Plan{Schema: r.schema()}}
			req.Private = emptyPrivate(req.Private)
			var diags diag.Diagnostics
			diags.Append(req.State.Set(ctx, &prior)...)
			diags.Append(req.Plan.Set(ctx, &plan)...)
			unavailableFields(legacyFields(&prior)).save(ctx, req.Private, &diags)
			if diags.HasError() {
				t.Fatal(diags)
			}
			resp := resource.UpdateResponse{State: req.State, Private: req.Private}
			r.Update(ctx, req, &resp)
			if calls.Load() != 1 || !resp.Diagnostics.HasError() || !resp.State.Raw.Equal(req.State.Raw) ||
				rejectedFields(ctx, resp.Private, &diags) != legacyFields(&prior) || diags.HasError() {
				t.Fatalf("cleanup masked a failed read or changed state: %v", resp.Diagnostics)
			}
		})
	}
}
