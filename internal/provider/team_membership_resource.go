package provider

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var teamMembershipEntity = entity{
	name:          "teamMembership",
	fields:        `id owner sortOrder team { id } user { id }`,
	deleteOptions: "alsoLeaveParentTeams: false",
}

// NewTeamMembershipResource returns a new linear_team_membership resource.
func NewTeamMembershipResource() resource.Resource {
	return &standardResource{
		entity:   teamMembershipEntity,
		typeName: "team_membership",
		kind:     "team membership",
		schema:   teamMembershipSchema,
		newModel: func() crudModel { return &teamMembershipModel{} },
	}
}

type teamMembershipAttributes struct {
	ID        string  `json:"id"`
	Owner     bool    `json:"owner"`
	SortOrder float64 `json:"sortOrder"`
	Team      *ref    `json:"team"`
	User      *ref    `json:"user"`
}

type teamMembershipModel struct {
	ID        types.String  `tfsdk:"id"`
	TeamID    types.String  `tfsdk:"team_id"`
	UserID    types.String  `tfsdk:"user_id"`
	Owner     types.Bool    `tfsdk:"owner"`
	SortOrder types.Float64 `tfsdk:"sort_order"`
}

func (m *teamMembershipModel) id() string { return m.ID.ValueString() }

func (m *teamMembershipModel) decode(_ context.Context, raw json.RawMessage) error {
	var a teamMembershipAttributes
	if err := json.Unmarshal(raw, &a); err != nil {
		return err
	}
	if a.Team == nil || a.Team.ID == "" || a.User == nil || a.User.ID == "" {
		return fmt.Errorf("the Linear API omitted the team or user identity from a membership")
	}
	if (m.TeamID.ValueString() != "" && m.TeamID.ValueString() != a.Team.ID) || (m.UserID.ValueString() != "" && m.UserID.ValueString() != a.User.ID) {
		return fmt.Errorf("the Linear API returned a membership for another team or user")
	}
	m.ID = types.StringValue(a.ID)
	m.Owner = types.BoolValue(a.Owner)
	m.SortOrder = types.Float64Value(a.SortOrder)
	m.TeamID = refID(a.Team)
	m.UserID = refID(a.User)
	return nil
}

func (m *teamMembershipModel) input(_ context.Context, forUpdate bool) map[string]any {
	in := map[string]any{}
	// Owner is readable but absent from the public input types since SDK 102.
	// Keep explicit legacy writes without sending a default false.
	if forUpdate || m.Owner.ValueBool() {
		putBool(in, "owner", m.Owner, false)
	}
	putFloat(in, "sortOrder", m.SortOrder, false)
	// Neither teamId nor userId exists on TeamMembershipUpdateInput — moving a
	// membership means deleting one and creating another.
	if !forUpdate {
		in["teamId"] = m.TeamID.ValueString()
		in["userId"] = m.UserID.ValueString()
	}
	return in
}

func teamMembershipSchema() schema.Schema {
	return schema.Schema{
		MarkdownDescription: "Manages the membership of a user in a Linear team, including its sidebar position. Ownership is reported by Linear.\n\n" +
			"Adding a regular member can also add them to ancestor teams. Import existing memberships by membership UUID. " +
			"Destroy removes only the managed membership. The user stays active and keeps memberships in parent teams. " +
			"Linear prevents leaving the final active team and requires SCIM-managed memberships to be changed at the identity provider.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "UUID of the membership.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"team_id": schema.StringAttribute{
				MarkdownDescription: "UUID of the team. Changing it replaces the membership.",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"user_id": schema.StringAttribute{
				MarkdownDescription: "UUID of the user. Changing it replaces the membership.",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"owner": schema.BoolAttribute{
				MarkdownDescription: "Whether the user owns the team — team owners may change its settings.",
				Optional:            true,
				Computed:            true,
				PlanModifiers:       keepBool(),
				DeprecationMessage:  "Linear exposes ownership for reading but no longer publishes this input. Omit owner and manage ownership in Linear if the API rejects it.",
			},
			"sort_order": schema.Float64Attribute{
				MarkdownDescription: "Sort position of the team in the user's sidebar.",
				Optional:            true,
				Computed:            true,
				PlanModifiers:       keepFloat(),
			},
		},
	}
}
