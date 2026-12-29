package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/kirchDev/terraform-provider-linear/internal/client"
)

var homeSectionColumns = catalogColumns{
	{"id", "id", columnString | nonNullValue, "UUID of the section."},
	{"title", "title", columnString | nonNullValue, "Section title."},
	{"sort_order", "sortOrder", columnFloat | nonNullValue, "Position among sections."},
	{"is_default", "isDefault", columnBool | nonNullValue, "Whether this is the server-managed default section."},
}

var homePinColumns = catalogColumns{
	{"id", "id", columnString | nonNullValue, "UUID of the pin."},
	{"section_id", "section.id", columnString | nonNullValue, "Effective section UUID, including automatic placement."},
	{"document_id", "document.id", columnString | nonNullValue, "UUID of a pinned document."},
	{"entity_external_link_id", "entityExternalLink.id", columnString | nonNullValue, "UUID of a pinned external link."},
	{"sort_order", "sortOrder", columnFloat | nonNullValue, "Ordinary pin order."},
	{"show_as_card", "showAsCard", columnBool | nonNullValue, "Whether the document appears as a card."},
	{"card_sort_order", "cardSortOrder", columnFloat, "Explicit position among key document cards."},
}

type homeDataModel struct {
	Sections types.List `tfsdk:"sections"`
	Pins     types.List `tfsdk:"pins"`
}

type teamHomeDataModel struct {
	homeDataModel
	TeamID types.String `tfsdk:"team_id"`
}

// NewTeamHomeDataSource lists a team's Home sections and pins.
func NewTeamHomeDataSource() datasource.DataSource { return homeDataSource(true) }

// NewWorkspaceHomeDataSource lists workspace Home sections and pins.
func NewWorkspaceHomeDataSource() datasource.DataSource { return homeDataSource(false) }

func homeDataSource(team bool) datasource.DataSource {
	scope := "workspace"
	if team {
		scope = "team"
	}
	return &standardDataSource{
		typeName: scope + "_home",
		kind:     scope + " Home",
		schema: func() schema.Schema {
			attrs := map[string]schema.Attribute{
				"sections": schema.ListNestedAttribute{Computed: true, MarkdownDescription: "Visible sections including the default section.", NestedObject: schema.NestedAttributeObject{Attributes: homeSectionColumns.attributes()}},
				"pins":     schema.ListNestedAttribute{Computed: true, MarkdownDescription: "Visible pins, including document cards and links.", NestedObject: schema.NestedAttributeObject{Attributes: homePinColumns.attributes()}},
			}
			if team {
				attrs["team_id"] = schema.StringAttribute{Required: true, MarkdownDescription: "UUID of the team whose Home to read."}
			}
			return schema.Schema{
				MarkdownDescription: "Reads sections and pins on the " + scope + " Home page. Use the returned IDs to reference existing sections and pins. Linear manages the default section.",
				Attributes:          attrs,
			}
		},
		newModel: func() any {
			if team {
				return &teamHomeDataModel{}
			}
			return &homeDataModel{}
		},
		read: func(ctx context.Context, c *client.Client, model any) error {
			if team {
				m := model.(*teamHomeDataModel)
				return m.load(ctx, c, true, m.TeamID.ValueString())
			}
			return model.(*homeDataModel).load(ctx, c, false, "")
		},
	}
}

func (m *homeDataModel) load(ctx context.Context, c *client.Client, team bool, id string) error {
	sections, err := (homeCollection{team: team}).list(ctx, c, id)
	if err != nil {
		return err
	}
	m.Sections, err = homeSectionColumns.list(ctx, sections)
	if err != nil {
		return err
	}
	pins, err := (homeCollection{team: team, pins: true}).list(ctx, c, id)
	if err != nil {
		return err
	}
	m.Pins, err = homePinColumns.list(ctx, pins)
	return err
}
