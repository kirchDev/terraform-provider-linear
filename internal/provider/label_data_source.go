package provider

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/kirchDev/terraform-provider-linear/internal/client"
)

const issueLabelDataSourceFields = `id name color description isGroup groupType retiredBy { id } parent { id } team { id }
	archivedAt inheritedFrom { id } creator { id }`

// One data source covers both label scopes: unlike the resources, a lookup does
// not have to distinguish them — the read tells you which scope you got by
// whether team_id came back set.

// NewLabelDataSource returns a new linear_label data source.
func NewLabelDataSource() datasource.DataSource {
	return &standardDataSource{
		typeName: "label",
		kind:     "label",
		schema:   labelDataSourceSchema,
		newModel: func() any { return &labelDataSourceModel{} },
		read: func(ctx context.Context, c *client.Client, model any) error {
			return readLabel(ctx, c, model.(*labelDataSourceModel))
		},
	}
}

// NewLabelsDataSource returns a new linear_labels data source.
func NewLabelsDataSource() datasource.DataSource {
	return &standardDataSource{
		typeName: "labels",
		kind:     "labels",
		schema:   labelsDataSourceSchema,
		newModel: func() any { return &labelsDataSourceModel{} },
		read: func(ctx context.Context, c *client.Client, model any) error {
			return readLabels(ctx, c, model.(*labelsDataSourceModel))
		},
	}
}

type issueLabelDataSourceAttributes struct {
	issueLabelAttributes
	ArchivedAt    *string `json:"archivedAt"`
	InheritedFrom *ref    `json:"inheritedFrom"`
	Creator       *ref    `json:"creator"`
}

type labelDataSourceModel struct {
	ID              types.String `tfsdk:"id"`
	TeamID          types.String `tfsdk:"team_id"`
	Name            types.String `tfsdk:"name"`
	Color           types.String `tfsdk:"color"`
	Description     types.String `tfsdk:"description"`
	IsGroup         types.Bool   `tfsdk:"is_group"`
	GroupType       types.String `tfsdk:"group_type"`
	RetiredByID     types.String `tfsdk:"retired_by_id"`
	ParentID        types.String `tfsdk:"parent_id"`
	ArchivedAt      types.String `tfsdk:"archived_at"`
	InheritedFromID types.String `tfsdk:"inherited_from_id"`
	CreatorID       types.String `tfsdk:"creator_id"`
}

func (m *labelDataSourceModel) fill(a *issueLabelDataSourceAttributes) {
	m.ID = types.StringValue(a.ID)
	m.ArchivedAt = types.StringPointerValue(a.ArchivedAt)
	m.InheritedFromID = refID(a.InheritedFrom)
	m.CreatorID = refID(a.Creator)
	m.Name = types.StringValue(a.Name)
	m.Color = stringOrNull(a.Color)
	m.Description = types.StringPointerValue(a.Description)
	m.IsGroup = types.BoolValue(a.IsGroup)
	m.GroupType = types.StringPointerValue(a.GroupType)
	m.RetiredByID = refID(a.RetiredBy)
	m.ParentID = refID(a.Parent)
	m.TeamID = refID(a.Team)
}

func readLabel(ctx context.Context, c *client.Client, m *labelDataSourceModel) error {
	if !m.ID.IsNull() && m.ID.ValueString() != "" {
		var raw json.RawMessage
		e := entity{name: "issueLabel", fields: issueLabelDataSourceFields}
		if err := e.read(ctx, c, m.ID.ValueString(), &raw); err != nil {
			return err
		}
		var a issueLabelDataSourceAttributes
		if err := json.Unmarshal(raw, &a); err != nil {
			return err
		}
		if a.ID != m.ID.ValueString() || (!matchesLookup(a.Team, a.Name, m.TeamID, m.Name)) {
			return fmt.Errorf("the Linear API returned a different label")
		}
		m.fill(&a)
		return nil
	}

	if m.Name.IsNull() || m.Name.ValueString() == "" {
		return fmt.Errorf("set either id or name")
	}

	filter := lookupFilter(m.TeamID, m.Name)
	var labels []issueLabelDataSourceAttributes
	err := connection(ctx, c, "issueLabels", "$filter: IssueLabelFilter", "filter: $filter",
		issueLabelDataSourceFields, map[string]any{"filter": filter}, &labels)
	if err != nil {
		return err
	}
	if len(labels) == 0 {
		return fmt.Errorf("no label named %q", m.Name.ValueString())
	}
	if len(labels) > 1 {
		return fmt.Errorf("%d labels are named %q — set team_id to say which one", len(labels), m.Name.ValueString())
	}
	if labels[0].ID == "" || !matchesLookup(labels[0].Team, labels[0].Name, m.TeamID, m.Name) {
		return fmt.Errorf("the Linear API did not return a unique matching label")
	}
	m.fill(&labels[0])
	return nil
}

type labelsDataSourceModel struct {
	IncludeArchived types.Bool             `tfsdk:"include_archived"`
	TeamID          types.String           `tfsdk:"team_id"`
	Labels          []labelDataSourceModel `tfsdk:"labels"`
}

func readLabels(ctx context.Context, c *client.Client, m *labelsDataSourceModel) error {
	var labels []issueLabelDataSourceAttributes
	if err := filteredConnection(ctx, c, "issueLabels", issueLabelDataSourceFields, "IssueLabelFilter", lookupFilter(m.TeamID, types.StringNull()), m.IncludeArchived.ValueBool(), &labels); err != nil {
		return err
	}
	m.Labels = make([]labelDataSourceModel, 0, len(labels))
	for i := range labels {
		var one labelDataSourceModel
		one.fill(&labels[i])
		m.Labels = append(m.Labels, one)
	}
	return nil
}

func labelDataSourceAttributeSchema(computedOnly bool) map[string]schema.Attribute {
	attrs := map[string]schema.Attribute{
		"archived_at":       schema.StringAttribute{MarkdownDescription: "When this record was archived, if applicable.", Computed: true},
		"inherited_from_id": schema.StringAttribute{MarkdownDescription: "UUID of the source record when this setting was inherited.", Computed: true},
		"creator_id":        schema.StringAttribute{MarkdownDescription: "UUID of the user who created the record.", Computed: true},
		"id": schema.StringAttribute{
			MarkdownDescription: "UUID of the label.",
			Computed:            true,
		},
		"team_id": schema.StringAttribute{
			MarkdownDescription: "UUID of the team the label is scoped to, null for a workspace label.",
			Computed:            true,
		},
		"name": schema.StringAttribute{
			MarkdownDescription: "Name of the label.",
			Computed:            true,
		},
		"color": schema.StringAttribute{
			MarkdownDescription: "Colour of the label as a hex string.",
			Computed:            true,
		},
		"description": schema.StringAttribute{
			MarkdownDescription: "Description of the label.",
			Computed:            true,
		},
		"retired_by_id": schema.StringAttribute{
			MarkdownDescription: "UUID of the member who retired this label, when reported.",
			Computed:            true,
		},
		"is_group": schema.BoolAttribute{
			MarkdownDescription: "Whether the label is a group other labels nest under.",
			Computed:            true,
		},
		"group_type": schema.StringAttribute{
			MarkdownDescription: "Selection mode of a label group, `singleSelect` or `multiSelect`. Null for a " +
				"regular label, and for a group created before Linear had the setting.",
			Computed: true,
		},
		"parent_id": schema.StringAttribute{
			MarkdownDescription: "UUID of the parent label group.",
			Computed:            true,
		},
	}
	if !computedOnly {
		attrs["id"] = schema.StringAttribute{
			MarkdownDescription: "UUID of the label. Set either this or `name`.",
			Optional:            true,
			Computed:            true,
		}
		attrs["name"] = schema.StringAttribute{
			MarkdownDescription: "Name of the label. Set either this or `id`.",
			Optional:            true,
			Computed:            true,
		}
		attrs["team_id"] = schema.StringAttribute{
			MarkdownDescription: "UUID of the team, narrowing a lookup by `name` to that team's labels. Needed " +
				"when a workspace label and a team label share a name.",
			Optional: true,
			Computed: true,
		}
	}
	return attrs
}

func labelDataSourceSchema() schema.Schema {
	return schema.Schema{
		MarkdownDescription: "Looks up an issue label by UUID or name. Covers both workspace and team labels — " +
			"which one you got is visible from whether `team_id` came back set.",
		Attributes: labelDataSourceAttributeSchema(false),
	}
}

func labelsDataSourceSchema() schema.Schema {
	return schema.Schema{
		MarkdownDescription: "Lists issue labels, either of one team or of the whole workspace.",
		Attributes: map[string]schema.Attribute{
			"include_archived": includeArchivedAttribute(),
			"team_id": schema.StringAttribute{
				MarkdownDescription: "UUID of the team to list labels for. Leave unset to list every label in " +
					"the workspace.",
				Optional: true,
			},
			"labels": schema.ListNestedAttribute{
				MarkdownDescription: "The labels, as Linear returns them.",
				Computed:            true,
				NestedObject:        schema.NestedAttributeObject{Attributes: labelDataSourceAttributeSchema(true)},
			},
		},
	}
}
