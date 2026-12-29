package provider

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/kirchDev/terraform-provider-linear/internal/client"
)

// NewTemplateDataSource returns a new linear_template data source.
func NewTemplateDataSource() datasource.DataSource {
	return &standardDataSource{
		typeName: "template",
		kind:     "template",
		schema:   templateDataSourceSchema,
		newModel: func() any { return &templateDataSourceModel{} },
		read: func(ctx context.Context, c *client.Client, model any) error {
			return readTemplate(ctx, c, model.(*templateDataSourceModel))
		},
	}
}

type templateDataSourceAttributes struct {
	templateAttributes
	ArchivedAt    *string `json:"archivedAt"`
	InheritedFrom *ref    `json:"inheritedFrom"`
	Creator       *ref    `json:"creator"`
	HasFormFields bool    `json:"hasFormFields"`
	LastUpdatedBy *ref    `json:"lastUpdatedBy"`
}

type templateDataSourceModel struct {
	IncludeArchived types.Bool           `tfsdk:"include_archived"`
	WithoutTeam     types.Bool           `tfsdk:"without_team"`
	ID              types.String         `tfsdk:"id"`
	TeamID          types.String         `tfsdk:"team_id"`
	Name            types.String         `tfsdk:"name"`
	Description     types.String         `tfsdk:"description"`
	Type            types.String         `tfsdk:"type"`
	Color           types.String         `tfsdk:"color"`
	Icon            types.String         `tfsdk:"icon"`
	SortOrder       types.Float64        `tfsdk:"sort_order"`
	TemplateJSON    jsontypes.Normalized `tfsdk:"template_json"`
	ArchivedAt      types.String         `tfsdk:"archived_at"`
	InheritedFromID types.String         `tfsdk:"inherited_from_id"`
	CreatorID       types.String         `tfsdk:"creator_id"`
	PipelineID      types.String         `tfsdk:"pipeline_id"`
	HasFormFields   types.Bool           `tfsdk:"has_form_fields"`
	LastUpdatedByID types.String         `tfsdk:"last_updated_by_id"`
}

func readTemplate(ctx context.Context, c *client.Client, m *templateDataSourceModel) error {
	const fields = `id name description type color icon sortOrder templateData team { id }
	archivedAt inheritedFrom { id } creator { id } pipeline { id }
	hasFormFields lastUpdatedBy { id }`

	if m.WithoutTeam.ValueBool() && m.TeamID.ValueString() != "" {
		return fmt.Errorf("without_team = true cannot be combined with team_id")
	}
	var raw json.RawMessage
	if m.ID.ValueString() != "" {
		if err := (entity{name: "template", fields: fields}).read(ctx, c, m.ID.ValueString(), &raw); err != nil {
			return err
		}
	} else {
		if m.Name.ValueString() == "" {
			return fmt.Errorf("set a template id or an exact name")
		}
		filter := lookupFilter(m.TeamID, m.Name)
		if m.WithoutTeam.ValueBool() {
			filter["team"] = map[string]any{"null": true}
		}
		if m.Type.ValueString() != "" {
			filter["type"] = map[string]any{"eq": m.Type.ValueString()}
		}
		// The search returns an array. A second result already establishes
		// ambiguity, so neither the server's default nor its cap is relevant.
		doc := "query templateSearch($filter: TemplateFilter!, $includeArchived: Boolean!) { " +
			"templateSearch(filter: $filter, first: 2, includeArchived: $includeArchived) { " + fields + " } }"
		var data map[string]json.RawMessage
		if err := c.Query(ctx, doc, map[string]any{"filter": filter, "includeArchived": m.IncludeArchived.ValueBool()}, &data); err != nil {
			return err
		}
		var results []json.RawMessage
		if err := decodeField(data, "templateSearch", &results); err != nil {
			return err
		}
		switch len(results) {
		case 0:
			return fmt.Errorf("no matching template named %q", m.Name.ValueString())
		case 1:
			raw = results[0]
		default:
			return fmt.Errorf("multiple templates named %q match the filters. Specify the template UUID or narrow the search by team or type", m.Name.ValueString())
		}
	}
	var a templateDataSourceAttributes
	if err := json.Unmarshal(raw, &a); err != nil {
		return err
	}

	if a.ID == "" || (m.ID.ValueString() != "" && a.ID != m.ID.ValueString()) ||
		!matchesLookup(a.Team, a.Name, m.TeamID, m.Name) || (m.WithoutTeam.ValueBool() && a.Team != nil) ||
		(m.Type.ValueString() != "" && a.Type != m.Type.ValueString()) ||
		(m.ID.ValueString() == "" && !m.IncludeArchived.ValueBool() && a.ArchivedAt != nil) {
		return fmt.Errorf("the Linear API returned a different template")
	}
	m.ID = types.StringValue(a.ID)
	m.ArchivedAt = types.StringPointerValue(a.ArchivedAt)
	m.InheritedFromID = refID(a.InheritedFrom)
	m.CreatorID = refID(a.Creator)
	m.PipelineID = refID(a.Pipeline)
	m.HasFormFields = types.BoolValue(a.HasFormFields)
	m.LastUpdatedByID = refID(a.LastUpdatedBy)
	m.Name = types.StringValue(a.Name)
	m.Description = types.StringPointerValue(a.Description)
	m.Type = types.StringValue(a.Type)
	m.Color = types.StringPointerValue(a.Color)
	m.Icon = types.StringPointerValue(a.Icon)
	m.SortOrder = types.Float64Value(a.SortOrder)
	m.TeamID = refID(a.Team)
	body, err := templateObject(a.TemplateData)
	if err != nil {
		return err
	}
	m.TemplateJSON = body
	return nil
}

func templateDataSourceSchema() schema.Schema {
	return schema.Schema{
		MarkdownDescription: "Reads a Linear template by UUID, including archived records, or searches for an exact name. " +
			"Name searches exclude archived templates by default and must identify one visible template. " +
			"Use `linear_templates` to list all IDs, including those inherited from another team.",
		Attributes: map[string]schema.Attribute{
			"include_archived":   schema.BoolAttribute{Optional: true, MarkdownDescription: "Include archived templates in a name search. A UUID always addresses an archived template directly."},
			"without_team":       schema.BoolAttribute{Optional: true, MarkdownDescription: "Require a template without a team. This also includes pipeline-scoped release note templates. Omit `team_id` when true."},
			"archived_at":        schema.StringAttribute{MarkdownDescription: "When this record was archived, if applicable.", Computed: true},
			"inherited_from_id":  schema.StringAttribute{MarkdownDescription: "UUID of the source record when this setting was inherited.", Computed: true},
			"creator_id":         schema.StringAttribute{MarkdownDescription: "UUID of the user who created the record.", Computed: true},
			"pipeline_id":        schema.StringAttribute{MarkdownDescription: "UUID of the release pipeline associated with this template.", Computed: true},
			"has_form_fields":    schema.BoolAttribute{MarkdownDescription: "Whether the template includes form fields.", Computed: true},
			"last_updated_by_id": schema.StringAttribute{MarkdownDescription: "UUID of the user who last updated the template.", Computed: true},
			"id": schema.StringAttribute{
				MarkdownDescription: "UUID of the template. Required unless `name` is provided.",
				Optional:            true, Computed: true,
			},
			"team_id": schema.StringAttribute{
				MarkdownDescription: "Owning team UUID. Set it to narrow a name search to a team.",
				Optional:            true, Computed: true,
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Exact name of the template. Required unless `id` is provided.",
				Optional:            true, Computed: true,
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "Description of the template.",
				Computed:            true,
			},
			"type": schema.StringAttribute{
				MarkdownDescription: "Entity the template applies to, e.g. `issue` or `project`. Set it to narrow a name search by type.",
				Optional:            true, Computed: true,
			},
			"color": schema.StringAttribute{
				MarkdownDescription: "Colour of the template icon as a hex string.",
				Computed:            true,
			},
			"icon": schema.StringAttribute{
				MarkdownDescription: "Icon of the template.",
				Computed:            true,
			},
			"sort_order": schema.Float64Attribute{
				MarkdownDescription: "Sort position of the template in the template list.",
				Computed:            true,
			},
			"template_json": schema.StringAttribute{
				MarkdownDescription: "Template configuration decoded to a JSON object.",
				Computed:            true,
				CustomType:          jsontypes.NormalizedType{},
			},
		},
	}
}
