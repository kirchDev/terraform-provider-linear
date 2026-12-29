package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/kirchDev/terraform-provider-linear/internal/client"
)

const userDataSourceFields = `id name displayName email active admin guest owner app isMe disableReason avatarUrl timezone url
	archivedAt title canAccessAnyPublicTeam isAssignable
	isMentionable supportsAgentSessions`

// NewUserDataSource returns a new linear_user data source.
func NewUserDataSource() datasource.DataSource {
	return &standardDataSource{
		typeName: "user",
		kind:     "user",
		schema:   userDataSourceSchema,
		newModel: func() any { return &userDataSourceModel{} },
		read: func(ctx context.Context, c *client.Client, model any) error {
			return readUser(ctx, c, model.(*userDataSourceModel))
		},
	}
}

// NewUsersDataSource returns a new linear_users data source.
func NewUsersDataSource() datasource.DataSource {
	return &standardDataSource{
		typeName: "users",
		kind:     "users",
		schema:   usersDataSourceSchema,
		newModel: func() any { return &usersDataSourceModel{} },
		read: func(ctx context.Context, c *client.Client, model any) error {
			return readUsers(ctx, c, model.(*usersDataSourceModel))
		},
	}
}

type userDataSourceAttributes struct {
	ID                     string  `json:"id"`
	Name                   string  `json:"name"`
	DisplayName            string  `json:"displayName"`
	Email                  string  `json:"email"`
	Active                 bool    `json:"active"`
	Admin                  bool    `json:"admin"`
	Guest                  bool    `json:"guest"`
	Owner                  bool    `json:"owner"`
	App                    bool    `json:"app"`
	IsMe                   bool    `json:"isMe"`
	DisableReason          *string `json:"disableReason"`
	AvatarURL              *string `json:"avatarUrl"`
	Timezone               *string `json:"timezone"`
	URL                    string  `json:"url"`
	ArchivedAt             *string `json:"archivedAt"`
	Title                  *string `json:"title"`
	CanAccessAnyPublicTeam bool    `json:"canAccessAnyPublicTeam"`
	IsAssignable           bool    `json:"isAssignable"`
	IsMentionable          bool    `json:"isMentionable"`
	SupportsAgentSessions  bool    `json:"supportsAgentSessions"`
}

type userDataSourceModel struct {
	ID                     types.String `tfsdk:"id"`
	Email                  types.String `tfsdk:"email"`
	Name                   types.String `tfsdk:"name"`
	DisplayName            types.String `tfsdk:"display_name"`
	Active                 types.Bool   `tfsdk:"active"`
	Admin                  types.Bool   `tfsdk:"admin"`
	Guest                  types.Bool   `tfsdk:"guest"`
	Owner                  types.Bool   `tfsdk:"owner"`
	App                    types.Bool   `tfsdk:"app"`
	IsMe                   types.Bool   `tfsdk:"is_me"`
	DisableReason          types.String `tfsdk:"disable_reason"`
	AvatarURL              types.String `tfsdk:"avatar_url"`
	Timezone               types.String `tfsdk:"timezone"`
	URL                    types.String `tfsdk:"url"`
	ArchivedAt             types.String `tfsdk:"archived_at"`
	Title                  types.String `tfsdk:"title"`
	CanAccessAnyPublicTeam types.Bool   `tfsdk:"can_access_any_public_team"`
	IsAssignable           types.Bool   `tfsdk:"is_assignable"`
	IsMentionable          types.Bool   `tfsdk:"is_mentionable"`
	SupportsAgentSessions  types.Bool   `tfsdk:"supports_agent_sessions"`
}

func (m *userDataSourceModel) fill(a *userDataSourceAttributes) {
	m.ID = types.StringValue(a.ID)
	m.ArchivedAt = types.StringPointerValue(a.ArchivedAt)
	m.Title = types.StringPointerValue(a.Title)
	m.CanAccessAnyPublicTeam = types.BoolValue(a.CanAccessAnyPublicTeam)
	m.IsAssignable = types.BoolValue(a.IsAssignable)
	m.IsMentionable = types.BoolValue(a.IsMentionable)
	m.SupportsAgentSessions = types.BoolValue(a.SupportsAgentSessions)
	m.Name = types.StringValue(a.Name)
	m.DisplayName = types.StringValue(a.DisplayName)
	m.Email = types.StringValue(a.Email)
	m.Active = types.BoolValue(a.Active)
	m.Admin = types.BoolValue(a.Admin)
	m.Guest = types.BoolValue(a.Guest)
	m.Owner = types.BoolValue(a.Owner)
	m.App = types.BoolValue(a.App)
	m.IsMe = types.BoolValue(a.IsMe)
	m.DisableReason = types.StringPointerValue(a.DisableReason)
	m.AvatarURL = types.StringPointerValue(a.AvatarURL)
	m.Timezone = types.StringPointerValue(a.Timezone)
	m.URL = types.StringValue(a.URL)
}

func readUser(ctx context.Context, c *client.Client, m *userDataSourceModel) error {
	if !m.ID.IsNull() && m.ID.ValueString() != "" {
		var raw json.RawMessage
		if err := (entity{name: "user", fields: userDataSourceFields}).read(ctx, c, m.ID.ValueString(), &raw); err != nil {
			return err
		}
		var a userDataSourceAttributes
		if err := json.Unmarshal(raw, &a); err != nil {
			return err
		}
		if a.ID == "" || a.ID != m.ID.ValueString() {
			return fmt.Errorf("the Linear API returned a different user")
		}
		m.fill(&a)
		return nil
	}

	if m.Email.IsNull() || m.Email.ValueString() == "" {
		return fmt.Errorf("set either id or email")
	}

	var users []userDataSourceAttributes
	// Include suspended accounts for exact email lookups just as for IDs.
	err := connection(ctx, c, "users", "$filter: UserFilter", "filter: $filter, includeDisabled: true", userDataSourceFields,
		map[string]any{"filter": map[string]any{"email": map[string]any{"eq": m.Email.ValueString()}}}, &users)
	if err != nil {
		return err
	}
	if len(users) == 0 {
		return fmt.Errorf("no user with the requested email")
	}
	if len(users) != 1 || users[0].ID == "" || !strings.EqualFold(users[0].Email, m.Email.ValueString()) {
		return fmt.Errorf("the email lookup did not identify a unique user. Specify the user UUID")
	}
	m.fill(&users[0])
	return nil
}

type usersDataSourceModel struct {
	IncludeArchived types.Bool            `tfsdk:"include_archived"`
	IncludeDisabled types.Bool            `tfsdk:"include_disabled"`
	Users           []userDataSourceModel `tfsdk:"users"`
}

func readUsers(ctx context.Context, c *client.Client, m *usersDataSourceModel) error {
	// Linear excludes disabled users before it evaluates the filter.
	vars := map[string]any{"includeDisabled": m.IncludeDisabled.ValueBool(), "includeArchived": m.IncludeArchived.ValueBool()}
	params, args := "$includeDisabled: Boolean!, $includeArchived: Boolean!", "includeDisabled: $includeDisabled, includeArchived: $includeArchived"
	if !m.IncludeDisabled.ValueBool() {
		params += ", $filter: UserFilter"
		args += ", filter: $filter"
		vars["filter"] = map[string]any{"active": map[string]any{"eq": true}}
	}

	var users []userDataSourceAttributes
	if err := connection(ctx, c, "users", params, args, userDataSourceFields, vars, &users); err != nil {
		return err
	}
	m.Users = make([]userDataSourceModel, 0, len(users))
	for i := range users {
		var one userDataSourceModel
		one.fill(&users[i])
		m.Users = append(m.Users, one)
	}
	return nil
}

func userDataSourceAttributeSchema(computedOnly bool) map[string]schema.Attribute {
	idAttr := schema.StringAttribute{MarkdownDescription: "UUID of the user.", Computed: true}
	emailAttr := schema.StringAttribute{MarkdownDescription: "Email address of the user.", Computed: true}
	if !computedOnly {
		idAttr.Optional = true
		idAttr.MarkdownDescription = "UUID of the user. Set either this or `email`."
		emailAttr.Optional = true
		emailAttr.MarkdownDescription = "Email address of the user. Set either this or `id`."
	}
	emailAttr.MarkdownDescription += " This address is visible in plans and state. Mark outputs that contain email addresses as `sensitive` and restrict access to state."

	return map[string]schema.Attribute{
		"archived_at":                schema.StringAttribute{MarkdownDescription: "When this record was archived, if applicable.", Computed: true},
		"title":                      schema.StringAttribute{MarkdownDescription: "Job title, when available.", Computed: true},
		"can_access_any_public_team": schema.BoolAttribute{MarkdownDescription: "Whether this user has access to all public teams.", Computed: true},
		"is_assignable":              schema.BoolAttribute{MarkdownDescription: "Whether this user can be assigned issues.", Computed: true},
		"is_mentionable":             schema.BoolAttribute{MarkdownDescription: "Whether this user can be mentioned.", Computed: true},
		"supports_agent_sessions":    schema.BoolAttribute{MarkdownDescription: "Whether this user supports agent sessions.", Computed: true},
		"id":                         idAttr,
		"email":                      emailAttr,
		"name": schema.StringAttribute{
			MarkdownDescription: "Full name of the user.",
			Computed:            true,
		},
		"display_name": schema.StringAttribute{
			MarkdownDescription: "Short name Linear shows the user under.",
			Computed:            true,
		},
		"active": schema.BoolAttribute{
			MarkdownDescription: "Whether the account is active rather than deactivated.",
			Computed:            true,
		},
		"admin": schema.BoolAttribute{
			MarkdownDescription: "Whether the user is a workspace admin.",
			Computed:            true,
		},
		"guest": schema.BoolAttribute{
			MarkdownDescription: "Whether the user is a guest, seeing only the teams they were invited to.",
			Computed:            true,
		},
		"owner": schema.BoolAttribute{
			MarkdownDescription: "Whether the user owns the workspace.",
			Computed:            true,
		},
		"app": schema.BoolAttribute{
			MarkdownDescription: "Whether this account represents an application.",
			Computed:            true,
		},
		"is_me": schema.BoolAttribute{
			MarkdownDescription: "Whether this is the user authenticated by the provider.",
			Computed:            true,
		},
		"disable_reason": schema.StringAttribute{
			MarkdownDescription: "Reason an account is disabled, if reported by Linear. Inactivity can have several causes.",
			Computed:            true,
		},
		"avatar_url": schema.StringAttribute{
			MarkdownDescription: "URL of the user's avatar.",
			Computed:            true,
		},
		"timezone": schema.StringAttribute{
			MarkdownDescription: "Timezone the user works in.",
			Computed:            true,
		},
		"url": schema.StringAttribute{
			MarkdownDescription: "URL of the user's Linear profile.",
			Computed:            true,
		},
	}
}

func userDataSourceSchema() schema.Schema {
	return schema.Schema{
		MarkdownDescription: "Looks up a Linear user by UUID or email, including disabled accounts. Check `active` before using a result. This is the usual way to resolve the `user_id` a " +
			"`linear_team_membership` or `linear_triage_responsibility` needs.",
		Attributes: userDataSourceAttributeSchema(false),
	}
}

func usersDataSourceSchema() schema.Schema {
	return schema.Schema{
		MarkdownDescription: "Lists the users of the Linear workspace.",
		Attributes: map[string]schema.Attribute{
			"include_archived": includeArchivedAttribute(),
			"include_disabled": schema.BoolAttribute{
				MarkdownDescription: "Whether to include deactivated accounts. Defaults to `false`.",
				Optional:            true,
			},
			"users": schema.ListNestedAttribute{
				MarkdownDescription: "The users, as Linear returns them.",
				Computed:            true,
				NestedObject:        schema.NestedAttributeObject{Attributes: userDataSourceAttributeSchema(true)},
			},
		},
	}
}

// NewViewerDataSource returns the linear_viewer data source.
func NewViewerDataSource() datasource.DataSource {
	return &standardDataSource{
		typeName: "viewer",
		kind:     "authenticated account",
		schema: func() schema.Schema {
			return schema.Schema{
				MarkdownDescription: "Reads the account making requests for this provider configuration. Use the returned UUID to distinguish the caller from managed users.",
				Attributes:          userDataSourceAttributeSchema(true),
			}
		},
		newModel: func() any { return &userDataSourceModel{} },
		read: func(ctx context.Context, c *client.Client, model any) error {
			const doc = "query viewer { viewer { " + userDataSourceFields + " } }"
			var data map[string]json.RawMessage
			if err := c.Query(ctx, doc, nil, &data); err != nil {
				return err
			}
			var user userDataSourceAttributes
			if err := decodeField(data, "viewer", &user); err != nil {
				return err
			}
			if user.ID == "" || !user.IsMe {
				return fmt.Errorf("the Linear API did not identify the authenticated user")
			}
			model.(*userDataSourceModel).fill(&user)
			return nil
		},
	}
}
