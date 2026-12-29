package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/kirchDev/terraform-provider-linear/internal/client"
)

// NewUserRoleResource manages a single existing human member's workspace role.
func NewUserRoleResource() resource.Resource { return &userRoleResource{} }

type userRoleResource struct{ client *client.Client }

type userRoleModel struct {
	ID     types.String `tfsdk:"id"`
	UserID types.String `tfsdk:"user_id"`
	Role   types.String `tfsdk:"role"`
}

const guestRoleWarning = "Guests lose access to teams outside their guest membership and cannot be team owners. Review team and integration access before applying."

func (r *userRoleResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_user_role"
}

func (r *userRoleResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if c, ok := resourceClient(req, resp); ok {
		r.client = c
	}
}

func (r *userRoleResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages the workspace role of an existing, active Linear member. " +
			"Applying can change access immediately. Import by user UUID to inspect the current role first. " +
			"Destroy only stops management. It leaves the account, its role and all team memberships in place.\n\n" +
			"Changes require an administrator or owner with authority over both roles. " +
			"The provider refuses changes to the caller, apps and members of SCIM-enabled workspaces. " +
			"Linear reports every Free plan member as an admin. Use this resource only where the desired role is supported. " +
			"See [Linear roles](https://linear.app/docs/members-roles) and [SCIM](https://linear.app/docs/scim).\n\n" +
			"**Guest access:** " + guestRoleWarning,
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The member's Linear user UUID.",
				Computed:            true, PlanModifiers: keepString(),
			},
			"user_id": schema.StringAttribute{
				MarkdownDescription: "Lowercase UUID of an existing workspace member. Changing this UUID leaves the previous member's role unchanged.",
				Required:            true, PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators: []validator.String{stringvalidator.RegexMatches(lowercaseUUID, "Provide the lowercase UUID of an existing user.")},
			},
			"role": schema.StringAttribute{
				MarkdownDescription: "Effective workspace role. Use `user` for a member, `admin` for an administrator, `owner` for an Enterprise owner or `guest` for a restricted Business or Enterprise guest.",
				Required:            true,
				Validators:          []validator.String{stringvalidator.OneOf("user", "admin", "owner", "guest")},
			},
		},
	}
}

func (r *userRoleResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	var plan, state userRoleModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if !req.State.Raw.IsNull() {
		resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	}
	if !resp.Diagnostics.HasError() && plan.Role.ValueString() == "guest" &&
		(!state.Role.Equal(plan.Role) || !state.UserID.Equal(plan.UserID)) {
		resp.Diagnostics.AddAttributeWarning(path.Root("role"), "Guest role restricts access", guestRoleWarning)
	}
}

func (r *userRoleResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !lowercaseUUID.MatchString(req.ID) {
		resp.Diagnostics.AddError("Invalid user role import ID", "Import by the lowercase UUID of an existing Linear user.")
		return
	}
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func (r *userRoleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	resp.State = req.State
	var state userRoleModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	current, err := readRole(ctx, r.client, state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Unable to read Linear user role", err.Error())
		return
	}
	state.UserID = state.ID
	state.Role = types.StringValue(current)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *userRoleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	r.apply(ctx, req.Plan, &resp.State, &resp.Diagnostics)
}

func (r *userRoleResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	r.apply(ctx, req.Plan, &resp.State, &resp.Diagnostics)
}

func (r *userRoleResource) apply(ctx context.Context, plan tfsdk.Plan, state *tfsdk.State, diags *diag.Diagnostics) {
	var m userRoleModel
	diags.Append(plan.Get(ctx, &m)...)
	if diags.HasError() {
		return
	}
	if err := setRole(ctx, r.client, m.UserID.ValueString(), m.Role.ValueString()); err != nil {
		diags.AddError("Unable to manage Linear user role", err.Error())
		return
	}
	m.ID = m.UserID
	diags.Append(state.Set(ctx, &m)...)
}

func (r *userRoleResource) Delete(_ context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	resp.Diagnostics.AddWarning("Linear user role left in place",
		"Destroy stops management. It does not reset the role, suspend the member or revoke access.")
}

// Missing flags must not be interpreted as false, especially for SCIM, owner
// and app. Keep the read selection small so a role check needs no personal data.
type roleUser struct {
	ID           string `json:"id"`
	Active       *bool  `json:"active"`
	Admin        *bool  `json:"admin"`
	App          *bool  `json:"app"`
	Guest        *bool  `json:"guest"`
	IsMe         *bool  `json:"isMe"`
	Owner        *bool  `json:"owner"`
	Organization struct {
		ID          string `json:"id"`
		SCIMEnabled *bool  `json:"scimEnabled"`
	} `json:"organization"`
}

func (u roleUser) role() (string, error) {
	if u.ID == "" || u.Admin == nil || u.App == nil || u.Owner == nil || u.Guest == nil {
		return "", fmt.Errorf("the Linear API did not return a complete user role")
	}
	switch {
	case *u.App:
		return "", fmt.Errorf("application accounts cannot be managed as workspace members")
	case *u.Owner && *u.Admin || *u.Guest && (*u.Owner || *u.Admin):
		return "", fmt.Errorf("the Linear API reported conflicting role flags for this member")
	case *u.Owner:
		return "owner", nil
	case *u.Admin:
		return "admin", nil
	case *u.Guest:
		return "guest", nil
	default:
		return "user", nil
	}
}

func readRole(ctx context.Context, c *client.Client, id string) (string, error) {
	var user roleUser
	e := entity{name: "user", fields: "id admin app guest owner"}
	if err := e.read(ctx, c, id, &user); err != nil {
		return "", err
	}
	if user.ID != id {
		return "", fmt.Errorf("the Linear API returned a different user")
	}
	return user.role()
}

const checkRoleQuery = `query userRoleAccess($id: String!) {
	user(id: $id) { id active admin app guest isMe owner organization { id scimEnabled } }
	viewer { id active admin app guest isMe owner organization { id scimEnabled } }
}`

const changeRoleMutation = `mutation userChangeRole($id: String!, $role: UserRoleType!) {
	userChangeRole(id: $id, role: $role) { success }
}`

type roleAccess struct {
	User   roleUser `json:"user"`
	Viewer roleUser `json:"viewer"`
}

// Check permissions immediately before every change, including adoption.
// Linear remains authoritative for plan limits and changes after this read.
func (a roleAccess) check(id, desired string) (string, error) {
	current, err := a.User.role()
	if err != nil {
		return "", err
	}
	caller, err := a.Viewer.role()
	if err != nil {
		return "", err
	}
	if a.User.ID != id || a.User.ID == a.Viewer.ID || a.User.IsMe == nil || *a.User.IsMe || a.Viewer.IsMe == nil || !*a.Viewer.IsMe {
		return "", fmt.Errorf("a verified caller and a different target user are required")
	}
	if a.User.Active == nil || !*a.User.Active || a.Viewer.Active == nil || !*a.Viewer.Active {
		return "", fmt.Errorf("both the caller and target user must be active")
	}
	target, viewer := a.User.Organization, a.Viewer.Organization
	if target.ID == "" || target.ID != viewer.ID || target.SCIMEnabled == nil || viewer.SCIMEnabled == nil {
		return "", fmt.Errorf("unable to verify the workspace and its SCIM settings")
	}
	if *target.SCIMEnabled || *viewer.SCIMEnabled {
		return "", fmt.Errorf("manage roles through the identity provider in a SCIM-enabled workspace")
	}
	if caller != "owner" && (caller != "admin" || current == "owner" || desired == "owner") {
		return "", fmt.Errorf("the caller must be an administrator or owner with authority over the current and requested roles")
	}
	return current, nil
}

func setRole(ctx context.Context, c *client.Client, id, desired string) error {
	if !lowercaseUUID.MatchString(id) || (desired != "admin" && desired != "owner" && desired != "user" && desired != "guest") {
		return fmt.Errorf("a user UUID and a supported human role are required")
	}
	var access roleAccess
	if err := c.Query(ctx, checkRoleQuery, map[string]any{"id": id}, &access); err != nil {
		return err
	}
	current, err := access.check(id, desired)
	if err != nil || desired == current {
		return err
	}
	if _, err := mutationPayload(ctx, c, changeRoleMutation, map[string]any{"id": id, "role": desired}, "userChangeRole"); err != nil {
		return err
	}
	actual, err := readRole(ctx, c, id)
	if err != nil {
		return fmt.Errorf("the Linear API confirmed the role change but the subsequent read failed: %w", err)
	}
	if actual != desired {
		return fmt.Errorf("the Linear API confirmed the role change but the reported role still differs. Check workspace plan limits and verify the member's role in Linear")
	}
	return nil
}
