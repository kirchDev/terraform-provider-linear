package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/kirchDev/terraform-provider-linear/internal/client"
)

// Linear exposes Home sections and pins through four arrays. There is no
// lookup by ID, no connection wrapper and no cursor argument.
type homeCollection struct {
	team bool
	pins bool
}

func (h homeCollection) entity() entity {
	prefix, teamFields := "workspace", ""
	if h.team {
		prefix, teamFields = "team", " team { id }"
	}
	if h.pins {
		return entity{name: prefix + "PinnedResource", fields: homePinFields + teamFields}
	}
	return entity{name: prefix + "ResourceSection", fields: homeSectionFields + teamFields}
}

func (h homeCollection) list(ctx context.Context, c *client.Client, scopeID string) ([]json.RawMessage, error) {
	e := h.entity()
	field := e.name + "s"
	params, args := "", ""
	var vars map[string]any
	if h.team {
		if scopeID == "" {
			return nil, fmt.Errorf("a team ID is required to read %s", field)
		}
		params, args = "($teamId: String!)", "(teamId: $teamId)"
		vars = map[string]any{"teamId": scopeID}
	}
	parent := ""
	if !h.team && scopeID != "" {
		parent = " organization { id }"
	}
	doc := fmt.Sprintf("query %s%s { %s%s { %s }%s }", field, params, field, args, e.fields, parent)
	var data map[string]json.RawMessage
	if err := c.Query(ctx, doc, vars, &data); err != nil {
		return nil, err
	}
	if parent != "" {
		var workspace ref
		if err := decodeField(data, "organization", &workspace); err != nil || workspace.ID != scopeID {
			return nil, fmt.Errorf("cannot verify the workspace for %s. Check that the API key belongs to the original workspace", field)
		}
	}
	var rows []json.RawMessage
	if err := json.Unmarshal(data[field], &rows); err != nil || rows == nil {
		return nil, fmt.Errorf("incomplete Linear %s response", field)
	}
	seen := map[string]bool{}
	for _, raw := range rows {
		var item struct {
			ID   string `json:"id"`
			Team *ref   `json:"team"`
		}
		if err := json.Unmarshal(raw, &item); err != nil || item.ID == "" || seen[strings.ToLower(item.ID)] {
			return nil, fmt.Errorf("invalid or duplicate ID in Linear %s", field)
		}
		if h.team && (item.Team == nil || item.Team.ID != scopeID) {
			return nil, fmt.Errorf("unexpected team for Linear %s %q", field, item.ID)
		}
		if h.pins {
			if _, err := parseHomePin(raw); err != nil {
				return nil, err
			}
		} else {
			var section homeSectionAttributes
			if err := json.Unmarshal(raw, &section); err != nil || section.Title == nil || section.IsDefault == nil || section.SortOrder == nil {
				return nil, fmt.Errorf("incomplete Linear Home section %q", item.ID)
			}
		}
		seen[strings.ToLower(item.ID)] = true
	}
	return rows, nil
}

func (h homeCollection) find(ctx context.Context, c *client.Client, scopeID, id string) (json.RawMessage, error) {
	if scopeID == "" || id == "" {
		return nil, fmt.Errorf("the Home's owner UUID and resource UUID are required")
	}
	rows, err := h.list(ctx, c, scopeID)
	if err != nil {
		return nil, err
	}
	for _, raw := range rows {
		var item ref
		if err := json.Unmarshal(raw, &item); err != nil {
			return nil, err
		}
		if strings.EqualFold(item.ID, id) {
			if !h.pins {
				var section homeSectionAttributes
				if err := json.Unmarshal(raw, &section); err != nil || section.IsDefault == nil {
					return nil, fmt.Errorf("unable to confirm whether home section %q is server-managed", id)
				}
				if *section.IsDefault {
					return nil, fmt.Errorf("home section %q is the server-managed default. Reference it through a Home data source instead of importing or changing it", id)
				}
			}
			return raw, nil
		}
	}
	if err := h.confirmAdministration(ctx, c, scopeID); err != nil {
		return nil, err
	}
	return nil, confirmedAbsence(h.entity().name)
}

func (h homeCollection) confirmAdministration(ctx context.Context, c *client.Client, scopeID string) error {
	if h.team {
		return confirmTeamAdministration(ctx, c, scopeID)
	}
	const doc = `query homeWorkspaceAccess { viewer { id active admin owner organization { id } } }`
	var data struct {
		Viewer struct {
			ID           string `json:"id"`
			Active       *bool  `json:"active"`
			Admin        *bool  `json:"admin"`
			Owner        *bool  `json:"owner"`
			Organization ref    `json:"organization"`
		} `json:"viewer"`
	}
	if err := c.Query(ctx, doc, nil, &data); err != nil {
		return err
	}
	v := data.Viewer
	if v.ID == "" || v.Organization.ID != scopeID || v.Active == nil || !*v.Active ||
		v.Admin == nil || v.Owner == nil || (!*v.Admin && !*v.Owner) {
		return fmt.Errorf("cannot confirm workspace administration access for Home. Check the API key and workspace permissions")
	}
	return nil
}

func homeWorkspaceID(ctx context.Context, c *client.Client) (string, error) {
	var data struct {
		Organization ref `json:"organization"`
	}
	if err := c.Query(ctx, "query organization { organization { id } }", nil, &data); err != nil {
		return "", err
	}
	if data.Organization.ID == "" {
		return "", fmt.Errorf("the Linear API did not return a workspace ID")
	}
	return data.Organization.ID, nil
}

func (h homeCollection) read(ctx context.Context, c *client.Client, m crudModel) (json.RawMessage, error) {
	scoped, ok := m.(interface{ scopeID() string })
	if !ok {
		return nil, fmt.Errorf("missing Home scope on %T", m)
	}
	return h.find(ctx, c, scoped.scopeID(), m.id())
}

func (h homeCollection) scopeAttribute(attrs map[string]schema.Attribute) {
	if !h.team {
		attrs["workspace_id"] = schema.StringAttribute{
			MarkdownDescription: "UUID of the owning workspace. Refresh checks this ID before reconciling Home settings.",
			Computed:            true, PlanModifiers: keepString(),
		}
	} else {
		attrs["team_id"] = schema.StringAttribute{
			MarkdownDescription: "UUID of the team that owns this Home. Changing it replaces the resource.",
			Required:            true,
			PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
		}
	}
}

// Team imports carry both IDs so no workspace-wide team scan or wrong-team
// adoption is needed. The resource ID in state remains the section or pin UUID.
type homeResource struct {
	*standardResource
	home homeCollection
}

func (r *homeResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !r.home.team {
		id, err := homeWorkspaceID(ctx, r.client)
		if err != nil {
			resp.Diagnostics.AddError("Cannot verify Linear Home workspace", err.Error())
			return
		}
		resp.Diagnostics.Append(req.Plan.SetAttribute(ctx, path.Root("workspace_id"), types.StringValue(id))...)
		if resp.Diagnostics.HasError() {
			return
		}
	}
	r.standardResource.Create(ctx, req, resp)
}

func (r *homeResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !r.home.team {
		id, err := homeWorkspaceID(ctx, r.client)
		if err != nil {
			resp.Diagnostics.AddError("Cannot verify Linear Home workspace", err.Error())
			return
		}
		r.standardResource.ImportState(ctx, req, resp)
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("workspace_id"), types.StringValue(id))...)
		return
	}
	team, id, ok := strings.Cut(req.ID, ":")
	if !ok || team == "" || id == "" || strings.Contains(id, ":") ||
		strings.TrimSpace(team) != team || strings.TrimSpace(id) != id {
		resp.Diagnostics.AddError("Invalid team Home import ID", "Use team_id:resource_id with both UUIDs separated by a single colon.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("team_id"), types.StringValue(team))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), types.StringValue(id))...)
}

func (r *homeResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	// Guard the owner and server-managed default even for a saved plan.
	m := r.newModel()
	resp.Diagnostics.Append(req.State.Get(ctx, m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if _, err := r.home.read(ctx, r.client, m); err != nil {
		resp.Diagnostics.AddError("Cannot update Linear Home", err.Error())
		return
	}
	r.standardResource.Update(ctx, req, resp)
}

func (r *homeResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	m := r.newModel()
	resp.Diagnostics.Append(req.State.Get(ctx, m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, err := r.home.read(ctx, r.client, m)
	if errors.Is(err, errConfirmedAbsent) {
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Cannot verify Linear Home", err.Error())
		return
	}
	if !r.home.pins {
		scopeID := m.(interface{ scopeID() string }).scopeID()
		if err := r.home.confirmAdministration(ctx, r.client, scopeID); err != nil {
			resp.Diagnostics.AddError("Cannot verify Linear Home administration", err.Error())
			return
		}
		if err := r.home.checkSectionPins(ctx, r.client, scopeID, m.id()); err != nil {
			resp.Diagnostics.AddError("Cannot delete Linear Home section", err.Error())
			return
		}
	}
	r.standardResource.Delete(ctx, req, resp)
}

// Section deletion cascades to ordinary pins. Cards survive. Verify the
// complete list immediately before deletion, including unmanaged pins.
func (h homeCollection) checkSectionPins(ctx context.Context, c *client.Client, scopeID, id string) error {
	h.pins = true
	rows, err := h.list(ctx, c, scopeID)
	if err != nil {
		return err
	}
	for _, raw := range rows {
		pin, err := parseHomePin(raw)
		if err != nil {
			return err
		}
		if !*pin.ShowAsCard && pin.Section != nil && pin.Section.ID == id {
			return fmt.Errorf("home section %q still contains pin %q. Move or remove its ordinary pins before deleting the section. Linear would remove them automatically", id, pin.ID)
		}
	}
	return nil
}
