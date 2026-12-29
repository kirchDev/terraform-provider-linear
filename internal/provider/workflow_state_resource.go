package provider

import (
	"context"
	"encoding/json"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Linear soft-deletes workflow states: there is no workflowStateDelete, only
// workflowStateArchive.
var workflowStateEntity = entity{
	name:       "workflowState",
	fields:     `id name color description type position team { id } inheritedFrom { id }`,
	deleteVerb: "Archive",
}

// NewWorkflowStateResource returns a new linear_workflow_state resource.
func NewWorkflowStateResource() resource.Resource {
	return &workflowStateResource{&standardResource{
		entity:    workflowStateEntity,
		typeName:  "workflow_state",
		kind:      "workflow state",
		schema:    workflowStateSchema,
		newModel:  func() crudModel { return &workflowStateModel{} },
		deleteMsg: "Unable to archive Linear workflow state",
	}}
}

type workflowStateResource struct{ *standardResource }

func (m *workflowStateModel) readOnly() bool {
	return m.Type.ValueString() == "triage" || m.Type.ValueString() == "duplicate" || m.InheritedFromID.ValueString() != ""
}

// These statuses are valid imports. Both workflowStateUpdate and
// workflowStateArchive explicitly exclude reserved and inherited states.
func (r *workflowStateResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var before, after workflowStateModel
	resp.Diagnostics.Append(req.State.Get(ctx, &before)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &after)...)
	if resp.Diagnostics.HasError() || !before.readOnly() || !before.Type.Equal(after.Type) || !before.TeamID.Equal(after.TeamID) {
		return
	}
	if (!after.Name.IsUnknown() && !before.Name.Equal(after.Name)) || (!after.Color.IsUnknown() && !before.Color.Equal(after.Color)) ||
		(!after.Description.IsUnknown() && !before.Description.Equal(after.Description)) || (!after.Position.IsUnknown() && !before.Position.Equal(after.Position)) {
		resp.Diagnostics.AddError("Cannot edit a protected Linear workflow state", "Linear only allows changes to ordinary statuses on their source team. Keep the existing values or use the linear_workflow_state data source.")
	}
}

func (r *workflowStateResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state workflowStateModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if state.readOnly() {
		resp.Diagnostics.AddWarning("Keeping the protected workflow state", "Linear prevents archiving reserved and inherited statuses. This state stays on the team.")
		return
	}
	r.standardResource.Delete(ctx, req, resp)
}

type workflowStateAttributes struct {
	InheritedFrom *ref    `json:"inheritedFrom"`
	ID            string  `json:"id"`
	Name          string  `json:"name"`
	Color         string  `json:"color"`
	Description   *string `json:"description"`
	Type          string  `json:"type"`
	Position      float64 `json:"position"`
	Team          *ref    `json:"team"`
}

type workflowStateModel struct {
	InheritedFromID types.String  `tfsdk:"inherited_from_id"`
	ID              types.String  `tfsdk:"id"`
	TeamID          types.String  `tfsdk:"team_id"`
	Name            types.String  `tfsdk:"name"`
	Color           types.String  `tfsdk:"color"`
	Description     types.String  `tfsdk:"description"`
	Type            types.String  `tfsdk:"type"`
	Position        types.Float64 `tfsdk:"position"`
}

func (m *workflowStateModel) id() string { return m.ID.ValueString() }

func (m *workflowStateModel) decode(_ context.Context, raw json.RawMessage) error {
	var a workflowStateAttributes
	if err := json.Unmarshal(raw, &a); err != nil {
		return err
	}
	m.ID = types.StringValue(a.ID)
	m.InheritedFromID = refID(a.InheritedFrom)
	m.Name = types.StringValue(a.Name)
	m.Color = types.StringValue(a.Color)
	m.Description = types.StringPointerValue(a.Description)
	m.Type = types.StringValue(a.Type)
	m.Position = types.Float64Value(a.Position)
	m.TeamID = refID(a.Team)
	return nil
}

func (m *workflowStateModel) input(_ context.Context, forUpdate bool) map[string]any {
	in := map[string]any{
		"name":  m.Name.ValueString(),
		"color": m.Color.ValueString(),
	}
	putString(in, "description", m.Description, false)
	putFloat(in, "position", m.Position, false)
	// Neither type nor teamId exists on WorkflowStateUpdateInput — both are
	// RequiresReplace in the schema for exactly that reason.
	if !forUpdate {
		in["type"] = m.Type.ValueString()
		in["teamId"] = m.TeamID.ValueString()
	}
	return in
}

func workflowStateSchema() schema.Schema {
	return schema.Schema{
		MarkdownDescription: "Manages a workflow state (issue status) of a Linear team.\n\n" +
			"Destroy archives an ordinary unused status. Move any active issues first. Linear also requires another state of the same type. " +
			"Imported reserved and inherited statuses are read-only. Destroy only removes them from Terraform state.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "UUID of the workflow state.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"inherited_from_id": schema.StringAttribute{
				MarkdownDescription: "UUID of the source workflow state when inherited from a parent team.",
				Computed:            true, PlanModifiers: keepString(),
			},
			"team_id": schema.StringAttribute{
				MarkdownDescription: "UUID of the team the state belongs to. Changing it replaces the state — " +
					"`workflowStateUpdate` has no `teamId`.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Name of the state, e.g. `In Review`.",
				Required:            true,
			},
			"color": schema.StringAttribute{
				MarkdownDescription: "Colour of the state as a hex string, e.g. `#f2c94c`.",
				Required:            true,
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "Description of the state.",
				Optional:            true,
				Computed:            true,
				PlanModifiers:       keepString(),
			},
			"type": schema.StringAttribute{
				MarkdownDescription: "Choose `backlog`, `unstarted`, `started`, `completed` or `canceled`. Changing the type replaces the state. Linear reserves `triage` and `duplicate`. Keep existing imports unchanged or read those states through a data source.",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					assignableStatusType{types: []string{"backlog", "unstarted", "started", "completed", "canceled"}, teamScoped: true},
					stringplanmodifier.RequiresReplace(),
				},
			},
			"position": schema.Float64Attribute{
				MarkdownDescription: "Sort position of the state within its category. Linear assigns one when unset.",
				Optional:            true,
				Computed:            true,
				PlanModifiers:       keepFloat(),
			},
		},
	}
}
