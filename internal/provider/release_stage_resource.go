package provider

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var releaseStageEntity = entity{
	name:       "releaseStage",
	fields:     `id name color type position frozen pipeline { id }`,
	deleteVerb: "Archive",
}

// NewReleaseStageResource returns a new linear_release_stage resource.
func NewReleaseStageResource() resource.Resource {
	return &releaseStageResource{&standardResource{
		entity:    releaseStageEntity,
		typeName:  "release_stage",
		kind:      "release stage",
		schema:    releaseStageSchema,
		newModel:  func() crudModel { return &releaseStageModel{} },
		deleteMsg: "Unable to archive Linear release stage",
	}}
}

type releaseStageResource struct{ *standardResource }

// Linear creates default stages alongside a pipeline. The three canonical
// types are unique per pipeline. A duplicate create can return someone else's
// existing stage and only started stages support edits and archival.
func (r *releaseStageResource) existingDefault(ctx context.Context, plan *releaseStageModel) (*releaseStageModel, error) {
	doc := "query releasePipelineStages($id: String!, $after: String) { releasePipeline(id: $id) { id stages(first: 250, after: $after) { nodes { " + releaseStageEntity.fields + " } pageInfo { hasNextPage endCursor } } } }"
	var rows []json.RawMessage
	if err := readConnection(ctx, r.client, doc, map[string]any{"id": plan.PipelineID.ValueString()}, &rows, "releasePipeline", "stages"); err != nil {
		return nil, err
	}
	var existing *releaseStageModel
	for _, raw := range rows {
		var item releaseStageModel
		if err := item.decode(ctx, raw); err != nil {
			return nil, err
		}
		if item.id() == "" || item.Type.ValueString() == "" || !item.PipelineID.Equal(plan.PipelineID) {
			return nil, fmt.Errorf("the Linear API returned an incomplete or unrelated pipeline stage")
		}
		if !item.Type.Equal(plan.Type) {
			continue
		}
		if existing != nil {
			return nil, fmt.Errorf("multiple default stages match the pipeline and type")
		}
		if !item.Name.Equal(plan.Name) || !item.Color.Equal(plan.Color) || !item.Position.Equal(plan.Position) || item.Frozen.ValueBool() {
			return nil, fmt.Errorf("the existing %s stage is managed by Linear. Match its name, color and position from linear_release_stages or use the data source", plan.Type.ValueString())
		}
		existing = &item
	}
	return existing, nil
}

func (r *releaseStageResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan releaseStageModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if plan.Type.ValueString() != "started" {
		current, err := r.existingDefault(ctx, &plan)
		if err != nil {
			resp.Diagnostics.AddError("Unable to verify Linear default release stage", err.Error())
			return
		}
		if current != nil {
			resp.Diagnostics.AddWarning("Using Linear default release stage", "The pipeline already has a matching default stage. Destroy will leave this stage in place.")
			resp.Diagnostics.Append(resp.State.Set(ctx, current)...)
			return
		}
	}
	r.standardResource.Create(ctx, req, resp)
}

func (r *releaseStageResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var before, after releaseStageModel
	resp.Diagnostics.Append(req.State.Get(ctx, &before)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &after)...)
	if resp.Diagnostics.HasError() || before.Type.ValueString() == "started" || !before.Type.Equal(after.Type) || !before.PipelineID.Equal(after.PipelineID) {
		return
	}
	if (!after.Name.IsUnknown() && !before.Name.Equal(after.Name)) || (!after.Color.IsUnknown() && !before.Color.Equal(after.Color)) || (!after.Position.IsUnknown() && !before.Position.Equal(after.Position)) {
		resp.Diagnostics.AddError("Cannot edit a Linear default release stage", "Only started stages can be edited. Keep the existing default values or use the linear_release_stages data source.")
	}
}

func (r *releaseStageResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var stage releaseStageModel
	resp.Diagnostics.Append(req.State.Get(ctx, &stage)...)
	if resp.Diagnostics.HasError() {
		return
	}
	switch stage.Type.ValueString() {
	case "started":
		r.standardResource.Delete(ctx, req, resp)
	case "planned", "completed", "canceled":
		resp.Diagnostics.AddWarning("Keeping the default release stage", "Linear only allows started stages to be archived. This stage stays on the pipeline.")
	default:
		resp.Diagnostics.AddError("Unknown Linear release stage type", "Refresh the stage before removing it from management.")
	}
}

type releaseStageAttributes struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Color    string  `json:"color"`
	Type     string  `json:"type"`
	Position float64 `json:"position"`
	Frozen   bool    `json:"frozen"`
	Pipeline *ref    `json:"pipeline"`
}

type releaseStageModel struct {
	ID         types.String  `tfsdk:"id"`
	PipelineID types.String  `tfsdk:"pipeline_id"`
	Name       types.String  `tfsdk:"name"`
	Color      types.String  `tfsdk:"color"`
	Type       types.String  `tfsdk:"type"`
	Position   types.Float64 `tfsdk:"position"`
	Frozen     types.Bool    `tfsdk:"frozen"`
}

func (m *releaseStageModel) id() string { return m.ID.ValueString() }

func (m *releaseStageModel) decode(_ context.Context, raw json.RawMessage) error {
	var a releaseStageAttributes
	if err := json.Unmarshal(raw, &a); err != nil {
		return err
	}
	m.ID = types.StringValue(a.ID)
	m.Name = types.StringValue(a.Name)
	m.Color = types.StringValue(a.Color)
	m.Type = types.StringValue(a.Type)
	m.Position = types.Float64Value(a.Position)
	m.Frozen = types.BoolValue(a.Frozen)
	m.PipelineID = refID(a.Pipeline)
	return nil
}

func (m *releaseStageModel) input(_ context.Context, forUpdate bool) map[string]any {
	in := map[string]any{
		"name":     m.Name.ValueString(),
		"color":    m.Color.ValueString(),
		"position": m.Position.ValueFloat64(),
	}
	putBool(in, "frozen", m.Frozen, false)
	// Neither type nor pipelineId exists on ReleaseStageUpdateInput.
	if !forUpdate {
		in["type"] = m.Type.ValueString()
		in["pipelineId"] = m.PipelineID.ValueString()
	}
	return in
}

func (m *releaseStageModel) validate(_ context.Context) diag.Diagnostics {
	var d diag.Diagnostics
	if m.Frozen.ValueBool() && !m.Type.IsUnknown() && m.Type.ValueString() != "started" {
		d.AddAttributeError(path.Root("frozen"), "Invalid frozen release stage", "Only a started stage may be frozen.")
	}
	return d
}

func releaseStageSchema() schema.Schema {
	return schema.Schema{
		MarkdownDescription: "Manages a stage of a Linear release pipeline — one step a release passes through.\n\n" +
			"Continuous pipelines accept only the completed stage. Stages other than started must use their default name and colour. " +
			"Only started stages can be changed, frozen or archived. Destroy archives a started stage when Linear permits it. " +
			"For planned, completed and canceled stages, the provider adopts an existing matching default and leaves it in place on destroy. " +
			"Use `linear_release_stages` to discover the defaults before applying.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "UUID of the stage.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"pipeline_id": schema.StringAttribute{
				MarkdownDescription: "UUID of the `linear_release_pipeline` the stage belongs to. Changing it " +
					"replaces the stage.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Name of the stage, e.g. `Canary`.",
				Required:            true,
			},
			"color": schema.StringAttribute{
				MarkdownDescription: "Colour of the stage indicator as a hex string.",
				Required:            true,
			},
			"type": schema.StringAttribute{
				MarkdownDescription: "Category the stage belongs to — one of `planned`, `started`, `completed`, " +
					"`canceled`. Changing it replaces the stage.",
				Required: true,
				Validators: []validator.String{
					stringvalidator.OneOf("planned", "started", "completed", "canceled"),
				},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"position": schema.Float64Attribute{
				MarkdownDescription: "Sort position of the stage within the pipeline.",
				Required:            true,
			},
			"frozen": schema.BoolAttribute{
				MarkdownDescription: "Whether sync skips this started stage when no version is supplied. An explicit version can still target it. At least one started stage must remain unfrozen.",
				Optional:            true,
				Computed:            true,
				PlanModifiers:       keepBool(),
			},
		},
	}
}
