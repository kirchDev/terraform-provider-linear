package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"

	"github.com/kirchDev/terraform-provider-linear/internal/client"
)

// One resource per git event, not one bundling all five. GitAutomationState
// carries a single `event`, and modelling the five as attributes of one resource
// is what stops `merge` round-tripping in the community provider: the read maps
// five entities onto one object and cannot tell an unset event from a deleted
// one, so a declared `merge` shows up as a permanent diff.
//
// The three mutations are the usual root-level ones, but the read is not: Linear
// has no gitAutomationState(id:) query, and no plural one either. A rule is only
// reachable through the team that owns it — Team.gitAutomationStates — so the
// read goes that way instead, and this entity contributes its selection set to
// the mutations only.
var gitAutomationStateEntity = entity{
	name:   "gitAutomationState",
	fields: `id event archivedAt state { id } targetBranch { id } team { id }`,
}

// NewGitAutomationStateResource returns a new linear_git_automation_state resource.
func NewGitAutomationStateResource() resource.Resource {
	return &standardResource{
		entity:   gitAutomationStateEntity,
		typeName: "git_automation_state",
		kind:     "git automation state",
		schema:   gitAutomationStateSchema,
		newModel: func() crudModel { return &gitAutomationStateModel{} },
		readFn:   readGitAutomationState,
	}
}

// readGitAutomationState finds one rule among its team's, since there is no
// query that asks for it directly.
//
// A refresh knows the team — team_id is required and replace-forcing, so it is
// in state — and reads that one team. An import knows only the rule's UUID, so
// the team has to be found first: every team is asked for its rules until the
// one carrying this id turns up. That is a page of teams plus a query each, on
// import alone, and it is what keeps `terraform import` taking the plain UUID
// the resource's own id is.
func readGitAutomationState(ctx context.Context, c *client.Client, m crudModel) (json.RawMessage, error) {
	state, ok := m.(*gitAutomationStateModel)
	if !ok {
		return nil, fmt.Errorf("git automation state read got a %T", m)
	}

	return findGitAutomation(ctx, c, state.TeamID.ValueString(), state.id(), false)
}

// Both rules and target branches are reachable only through a team. Existing
// UUID imports work by scanning teams once. A branch without a rule is
// indistinguishable from a deleted branch in the public API.
func findGitAutomation(ctx context.Context, c *client.Client, teamID, id string, branch bool) (json.RawMessage, error) {
	if id == "" {
		return nil, fmt.Errorf("a git automation ID is required")
	}
	teams := []ref{{ID: teamID}}
	if teamID == "" {
		teams = nil
		if err := connection(ctx, c, "teams", "", "includeArchived: true", "id", nil, &teams); err != nil {
			return nil, err
		}
	}
	fields := "id event archivedAt state { id } targetBranch { id }"
	if branch {
		fields = "id targetBranch { " + gitAutomationTargetBranchEntity.fields + " }"
	}
	for _, team := range teams {
		nodes, err := gitAutomationRules(ctx, c, team.ID, fields, true)
		if err != nil {
			return nil, err
		}
		// Validate the full result even if the first page contains a match.
		var match json.RawMessage
		for _, node := range nodes {
			candidate, err := gitAutomationCandidate(node, team.ID, branch)
			if err != nil {
				return nil, err
			}
			if candidate == nil {
				continue
			}
			var found ref
			if err := json.Unmarshal(candidate, &found); err != nil || found.ID == "" {
				return nil, fmt.Errorf("missing git automation ID")
			}
			if strings.EqualFold(found.ID, id) {
				match = candidate
			}
		}
		if match != nil {
			return match, nil
		}
	}
	if !branch {
		if teamID == "" {
			return nil, fmt.Errorf("no visible team exposes git automation rule %q. Check the ID and the API key's access before importing", id)
		}
		if err := confirmTeamAdministration(ctx, c, teamID); err != nil {
			return nil, err
		}
		return nil, confirmedAbsence(gitAutomationStateEntity.name)
	}
	if teamID == "" {
		return nil, fmt.Errorf("target branch %q could not be found in any visible team's git automation rules. Link it to a rule before importing it", id)
	}
	return nil, &unobservableError{reason: "Linear only lists target branches linked to a git automation rule. " +
		"No visible rule references this branch. Retaining the last known values until the branch is linked."}
}

// A null relation is valid. An omitted relation cannot establish that a rule
// is unscoped, particularly before a cascading branch delete.
func gitAutomationCandidate(node json.RawMessage, teamID string, branch bool) (json.RawMessage, error) {
	var rule struct {
		Event        string          `json:"event"`
		ArchivedAt   json.RawMessage `json:"archivedAt"`
		State        json.RawMessage `json:"state"`
		TargetBranch json.RawMessage `json:"targetBranch"`
	}
	if err := json.Unmarshal(node, &rule); err != nil || len(rule.TargetBranch) == 0 {
		return nil, fmt.Errorf("the Linear API omitted a rule's target branch selection")
	}
	if !branch {
		var archivedAt *string
		if rule.Event == "" || json.Unmarshal(rule.ArchivedAt, &archivedAt) != nil || !validNullableRef(rule.State) || !validNullableRef(rule.TargetBranch) {
			return nil, fmt.Errorf("the Linear API returned an incomplete git automation rule")
		}
		return node, nil
	}
	if string(rule.TargetBranch) == "null" {
		return nil, nil
	}
	var target struct {
		ID            string  `json:"id"`
		BranchPattern *string `json:"branchPattern"`
		IsRegex       *bool   `json:"isRegex"`
		Team          ref     `json:"team"`
	}
	if err := json.Unmarshal(rule.TargetBranch, &target); err != nil || target.ID == "" || target.BranchPattern == nil ||
		target.IsRegex == nil || !strings.EqualFold(target.Team.ID, teamID) {
		return nil, fmt.Errorf("the Linear API returned an incomplete target branch or an unexpected team")
	}
	return rule.TargetBranch, nil
}

func gitAutomationRules(ctx context.Context, c *client.Client, teamID, fields string, archived bool) ([]json.RawMessage, error) {
	if teamID == "" {
		return nil, fmt.Errorf("a team ID is required to list git automation rules")
	}
	doc := fmt.Sprintf("query gitAutomationStates($id: String!, $after: String, $includeArchived: Boolean!) {\n"+
		"  team(id: $id) { id\n"+
		"    gitAutomationStates(first: 250, after: $after, includeArchived: $includeArchived) {\n"+
		"      nodes { %s team { id } }\n"+
		"      pageInfo { hasNextPage endCursor }\n"+
		"    }\n  }\n}", fields)

	var nodes []json.RawMessage
	err := readConnection(ctx, c, doc, map[string]any{"id": teamID, "includeArchived": archived}, &nodes, "team", "gitAutomationStates")
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, node := range nodes {
		var rule struct {
			ID   string `json:"id"`
			Team ref    `json:"team"`
		}
		if err := json.Unmarshal(node, &rule); err != nil || rule.ID == "" || seen[strings.ToLower(rule.ID)] || !strings.EqualFold(rule.Team.ID, teamID) {
			return nil, fmt.Errorf("invalid, duplicate or wrong-team git automation rule")
		}
		seen[strings.ToLower(rule.ID)] = true
	}
	return nodes, nil
}

type gitAutomationStateAttributes struct {
	ID           string  `json:"id"`
	Event        string  `json:"event"`
	ArchivedAt   *string `json:"archivedAt"`
	State        *ref    `json:"state"`
	TargetBranch *ref    `json:"targetBranch"`
	Team         *ref    `json:"team"`
}

type gitAutomationStateModel struct {
	ID             types.String `tfsdk:"id"`
	TeamID         types.String `tfsdk:"team_id"`
	Event          types.String `tfsdk:"event"`
	ArchivedAt     types.String `tfsdk:"archived_at"`
	StateID        types.String `tfsdk:"state_id"`
	TargetBranchID types.String `tfsdk:"target_branch_id"`
}

func (m *gitAutomationStateModel) id() string { return m.ID.ValueString() }

func (m *gitAutomationStateModel) decode(_ context.Context, raw json.RawMessage) error {
	var a gitAutomationStateAttributes
	if err := json.Unmarshal(raw, &a); err != nil {
		return err
	}
	m.ID = types.StringValue(a.ID)
	m.Event = types.StringValue(a.Event)
	m.ArchivedAt = types.StringPointerValue(a.ArchivedAt)
	m.StateID = refID(a.State)
	m.TargetBranchID = refID(a.TargetBranch)
	m.TeamID = refID(a.Team)
	return nil
}

func (m *gitAutomationStateModel) input(_ context.Context, forUpdate bool) map[string]any {
	in := map[string]any{"event": m.Event.ValueString()}
	// Both nulls carry meaning here, so they are sent explicitly on update:
	// stateId null means "take no action, overriding the default rule", and
	// targetBranchId null means "apply to every branch".
	putString(in, "stateId", m.StateID, forUpdate)
	putString(in, "targetBranchId", m.TargetBranchID, forUpdate)
	if !forUpdate {
		in["teamId"] = m.TeamID.ValueString()
	}
	return in
}

func gitAutomationStateSchema() schema.Schema {
	return schema.Schema{
		MarkdownDescription: "Manages one git automation rule of a Linear team: when the given git event fires, " +
			"linked issues move to the given workflow state.\n\n" +
			"Each Linear `GitAutomationState` covers exactly one event, so five events means five resources. " +
			"Combined with `linear_git_automation_target_branch` this also expresses per-branch overrides — a rule " +
			"with `target_branch_id` set applies only to pull requests targeting that branch pattern and overrides " +
			"the team's default rule for the same event. Refresh includes archived rules. If the rule is missing, " +
			"the provider must also confirm that the caller can administer this team before recreating the rule.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "UUID of the automation rule.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"team_id": schema.StringAttribute{
				MarkdownDescription: "UUID of the team the rule belongs to. Changing it replaces the rule — " +
					"`gitAutomationStateUpdate` has no `teamId`.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"archived_at": schema.StringAttribute{
				MarkdownDescription: "Archive timestamp reported by Linear, if any. An archived rule retains its UUID in state. Linear exposes no rule restore mutation.",
				Computed:            true, PlanModifiers: keepString(),
			},
			"event": schema.StringAttribute{
				MarkdownDescription: "Git event that triggers the rule — one of `draft` (draft PR opened), " +
					"`start` (branch created), `review` (PR ready for review), `mergeable` (PR approved and " +
					"mergeable) or `merge` (PR merged).",
				Required: true,
				Validators: []validator.String{
					stringvalidator.OneOf("draft", "start", "review", "mergeable", "merge"),
				},
			},
			"state_id": schema.StringAttribute{
				MarkdownDescription: "UUID of the workflow state linked issues move to. Leave unset to make the " +
					"rule take no action — which is how a team overrides an inherited default for this event.",
				Optional: true,
			},
			"target_branch_id": schema.StringAttribute{
				MarkdownDescription: "UUID of a `linear_git_automation_target_branch` this rule is scoped to. " +
					"Unset means the rule applies to pull requests against any branch.",
				Optional: true,
			},
		},
	}
}
