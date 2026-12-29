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
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const homePinFields = "id sortOrder cardSortOrder showAsCard document { id } entityExternalLink { id } section { id }"

// NewTeamPinnedResourceResource manages one reference on a team Home.
func NewTeamPinnedResourceResource() resource.Resource {
	return newHomePin(homeCollection{team: true, pins: true})
}

// NewWorkspacePinnedResourceResource manages one reference on the workspace Home.
func NewWorkspacePinnedResourceResource() resource.Resource {
	return newHomePin(homeCollection{pins: true})
}

func newHomePin(h homeCollection) resource.Resource {
	scope, importID := "workspace", "the pin UUID"
	if h.team {
		scope, importID = "team", "`team_id:pin_id`"
	}
	return &homeResource{
		home: h,
		standardResource: &standardResource{
			entity:   h.entity(),
			typeName: scope + "_pinned_resource",
			kind:     scope + " Home pin",
			newModel: func() crudModel {
				if h.team {
					return &teamHomePinModel{}
				}
				return &workspaceHomePinModel{}
			},
			readFn: h.read,
			schema: func() schema.Schema {
				target := func(desc string) schema.StringAttribute {
					return schema.StringAttribute{
						MarkdownDescription: desc + " Changing the target replaces only the pin.",
						Optional:            true, Computed: true, PlanModifiers: keepString(stringplanmodifier.RequiresReplace()),
						Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
					}
				}
				attrs := map[string]schema.Attribute{
					"id": schema.StringAttribute{
						MarkdownDescription: "UUID of the Home pin.", Computed: true, PlanModifiers: keepString(),
					},
					"document_id":             target("UUID of an existing document. Conflicts with `entity_external_link_id`."),
					"entity_external_link_id": target("UUID of an existing external link. Conflicts with `document_id`."),
					"section_id": schema.StringAttribute{
						MarkdownDescription: "UUID of the containing section. A row without an explicit section goes in the top section." + clearWithEmptyString,
						Optional:            true, Computed: true, PlanModifiers: keepString(),
					},
					"effective_section_id": schema.StringAttribute{
						MarkdownDescription: "Actual section UUID reported by Linear, including automatic placement of a row after clearing `section_id`.",
						Computed:            true,
					},
					"sort_order": schema.Float64Attribute{
						MarkdownDescription: "Position among pins in the same section.",
						Optional:            true, Computed: true, PlanModifiers: keepFloat(),
					},
					"show_as_card": schema.BoolAttribute{
						MarkdownDescription: "Display this document as a card. External links can only be rows.",
						Optional:            true, Computed: true, PlanModifiers: keepBool(),
					},
					"card_sort_order": schema.Float64Attribute{
						MarkdownDescription: "Custom order among key document cards. Omitting it resets card order to the ordinary sort order.",
						Optional:            true,
					},
				}
				h.scopeAttribute(attrs)
				return schema.Schema{
					MarkdownDescription: "Pins a document or external link to the " + scope + " Home page. Specify exactly one target. " +
						"Import using " + importID + ". Destroy removes the pin and leaves the document or link in place. " +
						"If the pin disappears, automatic removal from state requires confirmed administration access.",
					Attributes: attrs,
				}
			},
		},
	}
}

// A target switch replaces the pin. Do not copy the other target's computed
// ID from the old pin into the replacement's plan.
func (r *homeResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if !r.home.pins || req.Plan.Raw.IsNull() {
		return
	}
	var document, link types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("document_id"), &document)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("entity_external_link_id"), &link)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if document.IsNull() && !link.IsNull() {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("document_id"), types.StringNull())...)
	}
	if link.IsNull() && !document.IsNull() {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("entity_external_link_id"), types.StringNull())...)
	}
}

type homePinAttributes struct {
	ID            string   `json:"id"`
	Document      *ref     `json:"document"`
	ExternalLink  *ref     `json:"entityExternalLink"`
	Section       *ref     `json:"section"`
	Team          *ref     `json:"team"`
	ShowAsCard    *bool    `json:"showAsCard"`
	SortOrder     *float64 `json:"sortOrder"`
	CardSortOrder *float64 `json:"cardSortOrder"`
}

type homePinModel struct {
	ID                 types.String  `tfsdk:"id"`
	DocumentID         types.String  `tfsdk:"document_id"`
	ExternalLinkID     types.String  `tfsdk:"entity_external_link_id"`
	SectionID          types.String  `tfsdk:"section_id"`
	EffectiveSectionID types.String  `tfsdk:"effective_section_id"`
	ShowAsCard         types.Bool    `tfsdk:"show_as_card"`
	SortOrder          types.Float64 `tfsdk:"sort_order"`
	CardSortOrder      types.Float64 `tfsdk:"card_sort_order"`
}

type workspaceHomePinModel struct {
	homePinModel
	WorkspaceID types.String `tfsdk:"workspace_id"`
}

func (m *workspaceHomePinModel) scopeID() string { return m.WorkspaceID.ValueString() }

type teamHomePinModel struct {
	homePinModel
	TeamID types.String `tfsdk:"team_id"`
}

func (m *homePinModel) id() string          { return m.ID.ValueString() }
func (m *teamHomePinModel) scopeID() string { return m.TeamID.ValueString() }

func (m *homePinModel) validate(_ context.Context) diag.Diagnostics {
	var d diag.Diagnostics
	if !m.DocumentID.IsUnknown() && !m.ExternalLinkID.IsUnknown() && m.DocumentID.IsNull() == m.ExternalLinkID.IsNull() {
		d.AddError("Invalid Home pin target", "Set exactly one of document_id or entity_external_link_id.")
	}
	if !m.ExternalLinkID.IsUnknown() && !m.ExternalLinkID.IsNull() && m.ShowAsCard.ValueBool() {
		d.AddAttributeError(path.Root("show_as_card"), "Only documents can be cards", "Set show_as_card to false or pin a document.")
	}
	return d
}

func (m *homePinModel) input(_ context.Context, update bool) map[string]any {
	in := map[string]any{}
	if !update {
		putRef(in, "documentId", m.DocumentID)
		putRef(in, "entityExternalLinkId", m.ExternalLinkID)
	}
	putRef(in, "sectionId", m.SectionID)
	putBool(in, "showAsCard", m.ShowAsCard, false)
	putFloat(in, "sortOrder", m.SortOrder, false)
	putFloat(in, "cardSortOrder", m.CardSortOrder, update)
	return in
}

func (m *teamHomePinModel) input(ctx context.Context, update bool) map[string]any {
	in := m.homePinModel.input(ctx, update)
	if !update {
		in["teamId"] = m.scopeID()
	}
	return in
}

func parseHomePin(raw json.RawMessage) (homePinAttributes, error) {
	var a homePinAttributes
	if err := json.Unmarshal(raw, &a); err != nil {
		return a, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return a, err
	}
	if a.ID == "" || a.ShowAsCard == nil || a.SortOrder == nil || fields["section"] == nil ||
		fields["document"] == nil || fields["entityExternalLink"] == nil || fields["cardSortOrder"] == nil {
		return a, fmt.Errorf("incomplete Linear Home pin response")
	}
	if (a.Document == nil) == (a.ExternalLink == nil) || (a.Document != nil && a.Document.ID == "") ||
		(a.ExternalLink != nil && a.ExternalLink.ID == "") || (a.Section != nil && a.Section.ID == "") {
		return a, fmt.Errorf("incomplete target or section for Linear Home pin %q", a.ID)
	}
	return a, nil
}

func (m *homePinModel) decode(_ context.Context, raw json.RawMessage) error {
	return m.load(raw, "")
}

func (m *teamHomePinModel) decode(_ context.Context, raw json.RawMessage) error {
	return m.load(raw, m.scopeID())
}

func (m *homePinModel) load(raw json.RawMessage, teamID string) error {
	a, err := parseHomePin(raw)
	if err != nil {
		return err
	}
	if teamID != "" && (a.Team == nil || a.Team.ID != teamID) {
		return fmt.Errorf("unexpected team for Home pin %q", a.ID)
	}
	m.ID = types.StringValue(a.ID)
	m.DocumentID = refID(a.Document)
	m.ExternalLinkID = refID(a.ExternalLink)
	effective := refID(a.Section)
	// Linear may resolve a cleared row to its Home's top section. Keep the
	// clear sentinel while that automatic assignment stays unchanged.
	cleared := m.SectionID.Equal(types.StringValue(""))
	automatic := !*a.ShowAsCard && (m.EffectiveSectionID.IsUnknown() || m.EffectiveSectionID.IsNull() || m.EffectiveSectionID.Equal(effective))
	if !cleared || !automatic {
		m.SectionID = keepCleared(m.SectionID, effective)
	}
	m.EffectiveSectionID = effective
	m.ShowAsCard = types.BoolValue(*a.ShowAsCard)
	m.SortOrder = types.Float64Value(*a.SortOrder)
	m.CardSortOrder = types.Float64PointerValue(a.CardSortOrder)
	return nil
}
