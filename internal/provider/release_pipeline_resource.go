package provider

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/kirchDev/terraform-provider-linear/internal/client"
)

var releasePipelineEntity = entity{
	name: "releasePipeline",
	fields: `id name slugId type isProduction includePathPatterns
		autoGenerateReleaseNotesOnCompletion rolloverIssuesOnCompletion
		teams(first: 250) { nodes { id } pageInfo { hasNextPage endCursor } }`,
	deleteVerb: "Archive",
}

// NewReleasePipelineResource returns a new linear_release_pipeline resource.
func NewReleasePipelineResource() resource.Resource {
	return &standardResource{
		entity:     releasePipelineEntity,
		typeName:   "release_pipeline",
		kind:       "release pipeline",
		schema:     releasePipelineSchema,
		completeFn: completePipelineTeams,
		newModel:   func() crudModel { return &releasePipelineModel{} },
		deleteMsg:  "Unable to archive Linear release pipeline",
	}
}

type releasePipelineAttributes struct {
	ID                                   string   `json:"id"`
	Name                                 string   `json:"name"`
	SlugID                               string   `json:"slugId"`
	Type                                 string   `json:"type"`
	IsProduction                         bool     `json:"isProduction"`
	IncludePathPatterns                  []string `json:"includePathPatterns"`
	AutoGenerateReleaseNotesOnCompletion bool     `json:"autoGenerateReleaseNotesOnCompletion"`
	RolloverIssuesOnCompletion           bool     `json:"rolloverIssuesOnCompletion"`
	Teams                                struct {
		PageInfo *pageInfo `json:"pageInfo"`
		Nodes    []ref     `json:"nodes"`
	} `json:"teams"`
}

type releasePipelineModel struct {
	RolloverIssuesOnCompletion           types.Bool   `tfsdk:"rollover_issues_on_completion"`
	ID                                   types.String `tfsdk:"id"`
	Name                                 types.String `tfsdk:"name"`
	SlugID                               types.String `tfsdk:"slug_id"`
	Type                                 types.String `tfsdk:"type"`
	IsProduction                         types.Bool   `tfsdk:"is_production"`
	IncludePathPatterns                  types.List   `tfsdk:"include_path_patterns"`
	AutoGenerateReleaseNotesOnCompletion types.Bool   `tfsdk:"auto_generate_release_notes_on_completion"`
	TeamIDs                              types.Set    `tfsdk:"team_ids"`
}

func (m *releasePipelineModel) id() string { return m.ID.ValueString() }

func (m *releasePipelineModel) decode(ctx context.Context, raw json.RawMessage) error {
	var a releasePipelineAttributes
	if err := json.Unmarshal(raw, &a); err != nil {
		return err
	}
	m.ID = types.StringValue(a.ID)
	m.Name = types.StringValue(a.Name)
	m.SlugID = types.StringValue(a.SlugID)
	m.Type = types.StringValue(a.Type)
	m.IsProduction = types.BoolValue(a.IsProduction)
	m.RolloverIssuesOnCompletion = types.BoolValue(a.RolloverIssuesOnCompletion)
	m.AutoGenerateReleaseNotesOnCompletion = types.BoolValue(a.AutoGenerateReleaseNotesOnCompletion)

	patterns, err := listOfStrings(ctx, a.IncludePathPatterns)
	if err != nil {
		return err
	}
	m.IncludePathPatterns = patterns

	ids := make([]string, 0, len(a.Teams.Nodes))
	for _, t := range a.Teams.Nodes {
		ids = append(ids, t.ID)
	}
	teams, err := setOfStrings(ctx, ids)
	if err != nil {
		return err
	}
	m.TeamIDs = teams
	return nil
}

func (m *releasePipelineModel) input(ctx context.Context, forUpdate bool) map[string]any {
	in := map[string]any{"name": m.Name.ValueString()}
	putString(in, "slugId", m.SlugID, false)
	putString(in, "type", m.Type, false)
	// Linear defaults isProduction to true. Preserve this provider's
	// non-production default only when creating a pipeline. An omitted
	// argument must not demote an imported production pipeline.
	if !forUpdate && (m.IsProduction.IsNull() || m.IsProduction.IsUnknown()) {
		in["isProduction"] = false
	} else {
		putBool(in, "isProduction", m.IsProduction, false)
	}
	putBool(in, "rolloverIssuesOnCompletion", m.RolloverIssuesOnCompletion, false)
	putBool(in, "autoGenerateReleaseNotesOnCompletion", m.AutoGenerateReleaseNotesOnCompletion, false)
	_ = putStringList(ctx, in, "includePathPatterns", m.IncludePathPatterns, false)
	_ = putStringSet(ctx, in, "teamIds", m.TeamIDs, false)
	return in
}

func releasePipelineSchema() schema.Schema {
	return schema.Schema{
		MarkdownDescription: "Manages a Linear release pipeline — how a set of teams ships, and which paths in " +
			"the repository count towards a release.\n\n" +
			"Destroying the resource archives the pipeline.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "UUID of the pipeline.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Name of the pipeline.",
				Required:            true,
			},
			// No keepString() here, deliberately: the slug is derived from the
			// name, so on a rename it really is not knowable until Linear has
			// answered. See plan.go and derivedFromAnotherAttribute.
			"slug_id": schema.StringAttribute{
				MarkdownDescription: "URL slug of the pipeline. Linear derives one from the name when unset.",
				Optional:            true,
				Computed:            true,
			},
			"type": schema.StringAttribute{
				MarkdownDescription: "How the pipeline releases — `continuous` ships on merge, `scheduled` ships " +
					"on a cadence.",
				Optional: true,
				Computed: true,
				Validators: []validator.String{
					stringvalidator.OneOf("continuous", "scheduled"),
				},
				PlanModifiers: keepString(),
			},
			"is_production": schema.BoolAttribute{
				MarkdownDescription: "Whether this pipeline ships to production. Defaults to `false` on creation. Omit to keep the current value on imported pipelines.",
				Optional:            true,
				Computed:            true,
				PlanModifiers:       keepBool(),
			},
			"include_path_patterns": schema.ListAttribute{
				MarkdownDescription: "Repository path patterns a change has to touch to belong to this pipeline, " +
					"e.g. `[\"apps/web/**\"]`. An empty list includes everything.",
				Optional:      true,
				Computed:      true,
				ElementType:   types.StringType,
				PlanModifiers: keepList(),
			},
			"rollover_issues_on_completion": schema.BoolAttribute{
				MarkdownDescription: "Move open issues to the next release when a scheduled release completes.",
				Optional:            true, Computed: true, PlanModifiers: keepBool(),
			},
			"auto_generate_release_notes_on_completion": schema.BoolAttribute{
				MarkdownDescription: "Whether Linear writes release notes itself when a release completes.",
				Optional:            true,
				Computed:            true,
				PlanModifiers:       keepBool(),
			},
			"team_ids": schema.SetAttribute{
				MarkdownDescription: "UUIDs of the teams shipping through this pipeline.",
				Optional:            true,
				Computed:            true,
				ElementType:         types.StringType,
				PlanModifiers:       keepSet(),
			},
		},
	}
}

// The membership set is replaced as a whole. A partial set could discard team
// assignments when a later update compares against the truncated state.
func completePipelineTeams(ctx context.Context, c *client.Client, raw json.RawMessage) (json.RawMessage, error) {
	var pipeline releasePipelineAttributes
	if err := json.Unmarshal(raw, &pipeline); err != nil {
		return nil, err
	}
	const doc = `query releasePipeline($id: String!, $after: String!) {
		releasePipeline(id: $id) {
			id teams(first: 250, after: $after) { nodes { id } pageInfo { hasNextPage endCursor } }
		}
	}`
	page := pipeline
	seen := map[string]bool{}
	for {
		if page.ID == "" || page.ID != pipeline.ID || page.Teams.PageInfo == nil || page.Teams.Nodes == nil {
			return nil, fmt.Errorf("the Linear API returned an incomplete release pipeline team list")
		}
		for _, team := range page.Teams.Nodes {
			if team.ID == "" {
				return nil, fmt.Errorf("the Linear API returned a release pipeline team without an ID")
			}
		}
		cursor, err := page.Teams.PageInfo.next(seen)
		if err != nil {
			return nil, err
		}
		if cursor == nil {
			break
		}
		var data struct {
			Pipeline releasePipelineAttributes `json:"releasePipeline"`
		}
		if err := c.Query(ctx, doc, map[string]any{"id": pipeline.ID, "after": *cursor}, &data); err != nil {
			return nil, err
		}
		page = data.Pipeline
		pipeline.Teams.Nodes = append(pipeline.Teams.Nodes, page.Teams.Nodes...)
		pipeline.Teams.PageInfo = page.Teams.PageInfo
	}
	if len(seen) == 0 {
		return raw, nil
	}
	return json.Marshal(pipeline)
}
