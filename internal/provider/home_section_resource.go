package provider

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const homeSectionFields = "id title sortOrder isDefault"

// NewTeamResourceSectionResource manages a user-defined section of a team Home.
func NewTeamResourceSectionResource() resource.Resource {
	return newHomeSection(homeCollection{team: true})
}

// NewWorkspaceResourceSectionResource manages a user-defined workspace Home section.
func NewWorkspaceResourceSectionResource() resource.Resource {
	return newHomeSection(homeCollection{})
}

func newHomeSection(h homeCollection) resource.Resource {
	scope, importID := "workspace", "the section UUID"
	if h.team {
		scope, importID = "team", "`team_id:section_id`"
	}
	return &homeResource{
		home: h,
		standardResource: &standardResource{
			entity:   h.entity(),
			typeName: scope + "_resource_section",
			kind:     scope + " Home section",
			newModel: func() crudModel {
				if h.team {
					return &teamHomeSectionModel{}
				}
				return &workspaceHomeSectionModel{}
			},
			readFn: h.read,
			schema: func() schema.Schema {
				attrs := map[string]schema.Attribute{
					"id": schema.StringAttribute{
						MarkdownDescription: "UUID of the Home section.", Computed: true, PlanModifiers: keepString(),
					},
					"title": schema.StringAttribute{
						MarkdownDescription: "Section title shown on the Home page.", Required: true,
						Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
					},
					"sort_order": schema.Float64Attribute{
						MarkdownDescription: "Position among sections on this Home page.",
						Optional:            true, Computed: true, PlanModifiers: keepFloat(),
					},
					"is_default": schema.BoolAttribute{
						MarkdownDescription: "Whether Linear owns the default section. Managed sections must be non-default.",
						Computed:            true, PlanModifiers: keepBool(),
					},
				}
				h.scopeAttribute(attrs)
				return schema.Schema{
					MarkdownDescription: "Manages a section on the " + scope + " Home page. Import using " + importID + ". " +
						"Linear owns the default section. It cannot be imported, edited or deleted by this resource. " +
						"Deleting a section or confirming its absence requires administration access. " +
						"Move or remove ordinary pins before deleting their section. The provider checks for pins, " +
						"including pins created outside Terraform, to prevent Linear from removing them. Cards survive section deletion.",
					Attributes: attrs,
				}
			},
		},
	}
}

type homeSectionAttributes struct {
	ID        string   `json:"id"`
	Title     *string  `json:"title"`
	SortOrder *float64 `json:"sortOrder"`
	IsDefault *bool    `json:"isDefault"`
	Team      *ref     `json:"team"`
}

type homeSectionModel struct {
	ID        types.String  `tfsdk:"id"`
	Title     types.String  `tfsdk:"title"`
	SortOrder types.Float64 `tfsdk:"sort_order"`
	IsDefault types.Bool    `tfsdk:"is_default"`
}

type workspaceHomeSectionModel struct {
	homeSectionModel
	WorkspaceID types.String `tfsdk:"workspace_id"`
}

func (m *workspaceHomeSectionModel) scopeID() string { return m.WorkspaceID.ValueString() }

type teamHomeSectionModel struct {
	homeSectionModel
	TeamID types.String `tfsdk:"team_id"`
}

func (m *homeSectionModel) id() string          { return m.ID.ValueString() }
func (m *teamHomeSectionModel) scopeID() string { return m.TeamID.ValueString() }

func (m *homeSectionModel) input(_ context.Context, _ bool) map[string]any {
	in := map[string]any{"title": m.Title.ValueString()}
	putFloat(in, "sortOrder", m.SortOrder, false)
	return in
}

func (m *teamHomeSectionModel) input(ctx context.Context, update bool) map[string]any {
	in := m.homeSectionModel.input(ctx, update)
	if !update {
		in["teamId"] = m.scopeID()
	}
	return in
}

func (m *homeSectionModel) decode(_ context.Context, raw json.RawMessage) error {
	return m.load(raw, "")
}

func (m *teamHomeSectionModel) decode(_ context.Context, raw json.RawMessage) error {
	return m.load(raw, m.scopeID())
}

func (m *homeSectionModel) load(raw json.RawMessage, teamID string) error {
	var a homeSectionAttributes
	if err := json.Unmarshal(raw, &a); err != nil {
		return err
	}
	if a.ID == "" || a.Title == nil || a.SortOrder == nil || a.IsDefault == nil {
		return fmt.Errorf("incomplete Linear Home section response")
	}
	if *a.IsDefault {
		return fmt.Errorf("cannot manage the server-owned default Home section")
	}
	if teamID != "" && (a.Team == nil || a.Team.ID != teamID) {
		return fmt.Errorf("unexpected team for Home section %q", a.ID)
	}
	m.ID = types.StringValue(a.ID)
	m.Title = types.StringPointerValue(a.Title)
	m.SortOrder = types.Float64PointerValue(a.SortOrder)
	m.IsDefault = types.BoolValue(false)
	return nil
}
