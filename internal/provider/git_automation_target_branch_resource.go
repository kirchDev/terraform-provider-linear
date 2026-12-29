package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/kirchDev/terraform-provider-linear/internal/client"
)

// A target branch is its own entity rather than a field on the automation rule,
// which is what lets a team have several branch patterns, each with its own set
// of per-event rules.
var gitAutomationTargetBranchEntity = entity{
	payloadField: "targetBranch",
	name:         "gitAutomationTargetBranch",
	fields:       `id branchPattern isRegex team { id }`,
}

// NewGitAutomationTargetBranchResource returns a new
// linear_git_automation_target_branch resource.
func NewGitAutomationTargetBranchResource() resource.Resource {
	return &gitAutomationTargetBranchResource{&standardResource{
		entity:   gitAutomationTargetBranchEntity,
		typeName: "git_automation_target_branch",
		kind:     "git automation target branch",
		schema:   gitAutomationTargetBranchSchema,
		readFn: func(ctx context.Context, c *client.Client, m crudModel) (json.RawMessage, error) {
			branch := m.(*gitAutomationTargetBranchModel)
			return findGitAutomation(ctx, c, branch.TeamID.ValueString(), branch.id(), true)
		},
		newModel: func() crudModel { return &gitAutomationTargetBranchModel{} },
	}}
}

type gitAutomationTargetBranchResource struct{ *standardResource }

// Linear deletes all associated rules with a branch. Explicit dependencies
// remove managed rules first. Never cascade a delete to an unrelated rule.
func (r *gitAutomationTargetBranchResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var branch gitAutomationTargetBranchModel
	resp.Diagnostics.Append(req.State.Get(ctx, &branch)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.removeBranch(ctx, branch.TeamID.ValueString(), branch.id()); err != nil {
		resp.Diagnostics.AddError("Unable to delete Linear Git target branch", err.Error())
	}
}

func (r *gitAutomationTargetBranchResource) removeBranch(ctx context.Context, teamID, id string) error {
	if teamID == "" || id == "" {
		return fmt.Errorf("a target branch and team UUID are required to check referencing rules")
	}
	_, err := findGitAutomation(ctx, r.client, teamID, id, true)
	var unlinked *unobservableError
	switch {
	case err == nil:
		return fmt.Errorf("a Git automation rule still references this branch. Removing the branch would delete the rule. Remove or redirect the rule in a separate apply first")
	case errors.As(err, &unlinked):
		if err := confirmTeamAdministration(ctx, r.client, teamID); err != nil {
			return err
		}
		return r.entity.remove(ctx, r.client, id)
	default:
		return fmt.Errorf("unable to check for referencing rules: %w", err)
	}
}

type gitAutomationTargetBranchAttributes struct {
	ID            string `json:"id"`
	BranchPattern string `json:"branchPattern"`
	IsRegex       bool   `json:"isRegex"`
	Team          *ref   `json:"team"`
}

type gitAutomationTargetBranchModel struct {
	ID            types.String `tfsdk:"id"`
	TeamID        types.String `tfsdk:"team_id"`
	BranchPattern types.String `tfsdk:"branch_pattern"`
	IsRegex       types.Bool   `tfsdk:"is_regex"`
}

func (m *gitAutomationTargetBranchModel) id() string { return m.ID.ValueString() }

func (m *gitAutomationTargetBranchModel) decode(_ context.Context, raw json.RawMessage) error {
	var a gitAutomationTargetBranchAttributes
	if err := json.Unmarshal(raw, &a); err != nil {
		return err
	}
	m.ID = types.StringValue(a.ID)
	m.BranchPattern = types.StringValue(a.BranchPattern)
	m.IsRegex = types.BoolValue(a.IsRegex)
	m.TeamID = refID(a.Team)
	return nil
}

func (m *gitAutomationTargetBranchModel) input(_ context.Context, forUpdate bool) map[string]any {
	in := map[string]any{"branchPattern": m.BranchPattern.ValueString()}
	putBool(in, "isRegex", m.IsRegex, false)
	if !forUpdate {
		in["teamId"] = m.TeamID.ValueString()
	}
	return in
}

func gitAutomationTargetBranchSchema() schema.Schema {
	return schema.Schema{
		MarkdownDescription: "Manages a target branch pattern for a Linear team's git automation. Reference it " +
			"from `linear_git_automation_state.target_branch_id` to scope automation rules to pull requests " +
			"against branches matching this pattern. Linear only exposes a branch through its rules. " +
			"Link a rule before importing by UUID. When no rule references a branch, refresh warns and " +
			"retains its last known values. Drift detection resumes once a rule references the branch. " +
			"Linear deletes linked rules with a branch. Destroy requires confirmed team administration access and stops if any rule, including an archived one, still references the branch.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "UUID of the target branch definition.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"team_id": schema.StringAttribute{
				MarkdownDescription: "UUID of the team the pattern belongs to. Changing it replaces the resource — " +
					"`gitAutomationTargetBranchUpdate` has no `teamId`.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"branch_pattern": schema.StringAttribute{
				MarkdownDescription: "Branch name to match, e.g. `main`. Unique within the team. Treated as a " +
					"regular expression when `is_regex` is true.",
				Required: true,
			},
			"is_regex": schema.BoolAttribute{
				MarkdownDescription: "Whether `branch_pattern` is a regular expression rather than an exact " +
					"branch name. Linear uses RE2 and allows a partial match.",
				Optional:      true,
				Computed:      true,
				PlanModifiers: keepBool(),
			},
		},
	}
}
