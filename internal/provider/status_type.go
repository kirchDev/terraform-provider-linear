package provider

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// The API returns some types that a create or update mutation cannot assign.
// A configuration matching an imported type is valid until a replacement or a
// type change would send it to the API. changedInput omits an unchanged type.
type assignableStatusType struct {
	types      []string
	teamScoped bool
}

func (m assignableStatusType) Description(context.Context) string {
	return "New statuses can use " + strings.Join(m.types, ", ") + ". Other types can only be kept on existing statuses."
}

func (m assignableStatusType) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m assignableStatusType) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.PlanValue.IsNull() || req.PlanValue.IsUnknown() || slices.Contains(m.types, req.PlanValue.ValueString()) {
		return
	}
	existing := req.PlanValue.Equal(req.StateValue)
	if existing && m.teamScoped {
		var team, before types.String
		resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("team_id"), &before)...)
		resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("team_id"), &team)...)
		if team.IsUnknown() || resp.Diagnostics.HasError() {
			return
		}
		existing = before.Equal(team)
	}
	if !existing {
		resp.Diagnostics.AddAttributeError(req.Path, "Unassignable Linear status type",
			fmt.Sprintf("Linear cannot assign %q. %s", req.PlanValue.ValueString(), m.Description(ctx)))
	}
}
