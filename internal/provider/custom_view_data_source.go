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

const customViewDataSourceFields = `id name description icon color shared modelName
	filterData projectFilterData initiativeFilterData feedItemFilterData
	team { id } owner { id }
	archivedAt creator { id } slugId filterTimezone
	organizationViewPreferences { id }`

// NewCustomViewDataSource returns a new linear_custom_view data source.
func NewCustomViewDataSource() datasource.DataSource {
	return &standardDataSource{
		typeName: "custom_view",
		kind:     "custom view",
		schema:   customViewDataSourceSchema,
		newModel: func() any { return &customViewDataSourceModel{} },
		read: func(ctx context.Context, c *client.Client, model any) error {
			return readCustomView(ctx, c, model.(*customViewDataSourceModel))
		},
	}
}

// NewCustomViewsDataSource returns a new linear_custom_views data source.
func NewCustomViewsDataSource() datasource.DataSource {
	return &standardDataSource{
		typeName: "custom_views",
		kind:     "custom views",
		schema:   customViewsDataSourceSchema,
		newModel: func() any { return &customViewsDataSourceModel{} },
		read: func(ctx context.Context, c *client.Client, model any) error {
			return readCustomViews(ctx, c, model.(*customViewsDataSourceModel))
		},
	}
}

type customViewDataSourceAttributes struct {
	customViewAttributes
	ArchivedAt                  *string `json:"archivedAt"`
	Creator                     *ref    `json:"creator"`
	SlugID                      string  `json:"slugId"`
	FilterTimezone              *string `json:"filterTimezone"`
	OrganizationViewPreferences *ref    `json:"organizationViewPreferences"`
}

type customViewDataSourceModel struct {
	ID          types.String `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	Description types.String `tfsdk:"description"`
	Icon        types.String `tfsdk:"icon"`
	Color       types.String `tfsdk:"color"`
	Shared      types.Bool   `tfsdk:"shared"`
	ModelName   types.String `tfsdk:"model_name"`
	TeamID      types.String `tfsdk:"team_id"`
	OwnerID     types.String `tfsdk:"owner_id"`

	FilterJSON                    jsontypes.Normalized `tfsdk:"filter_json"`
	ProjectFilterJSON             jsontypes.Normalized `tfsdk:"project_filter_json"`
	InitiativeFilterJSON          jsontypes.Normalized `tfsdk:"initiative_filter_json"`
	FeedItemFilterJSON            jsontypes.Normalized `tfsdk:"feed_item_filter_json"`
	ArchivedAt                    types.String         `tfsdk:"archived_at"`
	CreatorID                     types.String         `tfsdk:"creator_id"`
	SlugID                        types.String         `tfsdk:"slug_id"`
	FilterTimezone                types.String         `tfsdk:"filter_timezone"`
	OrganizationViewPreferencesID types.String         `tfsdk:"organization_view_preferences_id"`
}

func (m *customViewDataSourceModel) fill(a *customViewDataSourceAttributes) {
	m.ID = types.StringValue(a.ID)
	m.ArchivedAt = types.StringPointerValue(a.ArchivedAt)
	m.CreatorID = refID(a.Creator)
	m.SlugID = types.StringValue(a.SlugID)
	m.FilterTimezone = types.StringPointerValue(a.FilterTimezone)
	m.OrganizationViewPreferencesID = refID(a.OrganizationViewPreferences)
	m.Name = types.StringValue(a.Name)
	m.Description = types.StringPointerValue(a.Description)
	m.Icon = types.StringPointerValue(a.Icon)
	m.Color = types.StringPointerValue(a.Color)
	m.Shared = types.BoolValue(a.Shared)
	m.ModelName = types.StringValue(a.ModelName)
	m.TeamID = refID(a.Team)
	m.OwnerID = refID(a.Owner)
	m.FilterJSON = jsonAttr(a.FilterData)
	m.ProjectFilterJSON = jsonAttr(a.ProjectFilterData)
	m.InitiativeFilterJSON = jsonAttr(a.InitiativeFilterData)
	m.FeedItemFilterJSON = jsonAttr(a.FeedItemFilterData)
}

func readCustomView(ctx context.Context, c *client.Client, m *customViewDataSourceModel) error {
	if !m.ID.IsNull() && m.ID.ValueString() != "" {
		var raw json.RawMessage
		e := entity{name: "customView", fields: customViewDataSourceFields}
		if err := e.read(ctx, c, m.ID.ValueString(), &raw); err != nil {
			return err
		}
		var a customViewDataSourceAttributes
		if err := json.Unmarshal(raw, &a); err != nil {
			return err
		}
		if a.ID != m.ID.ValueString() || !matchesLookup(a.Team, a.Name, m.TeamID, m.Name) {
			return fmt.Errorf("the Linear API returned a different custom view")
		}
		m.fill(&a)
		return nil
	}

	if m.Name.IsNull() || m.Name.ValueString() == "" {
		return fmt.Errorf("set either id or name")
	}

	var matches []customViewDataSourceAttributes
	if err := connection(ctx, c, "customViews", "$filter: CustomViewFilter", "filter: $filter",
		customViewDataSourceFields, map[string]any{"filter": lookupFilter(m.TeamID, m.Name)}, &matches); err != nil {
		return err
	}
	switch len(matches) {
	case 0:
		return fmt.Errorf("no custom view named %q", m.Name.ValueString())
	case 1:
		if matches[0].ID == "" || !matchesLookup(matches[0].Team, matches[0].Name, m.TeamID, m.Name) {
			return fmt.Errorf("the Linear API returned a different custom view")
		}
		m.fill(&matches[0])
		return nil
	default:
		return fmt.Errorf("%d custom views are named %q — narrow the lookup with team_id or use id", len(matches), m.Name.ValueString())
	}
}

type customViewsDataSourceModel struct {
	TeamID          types.String                `tfsdk:"team_id"`
	ModelName       types.String                `tfsdk:"model_name"`
	Shared          types.Bool                  `tfsdk:"shared"`
	IncludeArchived types.Bool                  `tfsdk:"include_archived"`
	Views           []customViewDataSourceModel `tfsdk:"custom_views"`
}

func readCustomViews(ctx context.Context, c *client.Client, m *customViewsDataSourceModel) error {
	var views []customViewDataSourceAttributes
	filter := lookupFilter(m.TeamID, types.StringNull())
	if m.ModelName.ValueString() != "" {
		filter["modelName"] = map[string]any{"eq": m.ModelName.ValueString()}
	}
	if !m.Shared.IsNull() {
		filter["shared"] = map[string]any{"eq": m.Shared.ValueBool()}
	}
	if err := filteredConnection(ctx, c, "customViews", customViewDataSourceFields, "CustomViewFilter", filter, m.IncludeArchived.ValueBool(), &views); err != nil {
		return err
	}
	m.Views = make([]customViewDataSourceModel, 0, len(views))
	for i := range views {
		var one customViewDataSourceModel
		one.fill(&views[i])
		m.Views = append(m.Views, one)
	}
	return nil
}

func customViewDataSourceAttributeSchema(computedOnly bool) map[string]schema.Attribute {
	jsonAttr := func(desc string) schema.Attribute {
		return schema.StringAttribute{
			MarkdownDescription: desc,
			Computed:            true,
			CustomType:          jsontypes.NormalizedType{},
		}
	}

	attrs := map[string]schema.Attribute{
		"archived_at":                      schema.StringAttribute{MarkdownDescription: "When this record was archived, if applicable.", Computed: true},
		"creator_id":                       schema.StringAttribute{MarkdownDescription: "UUID of the user who created the record.", Computed: true},
		"slug_id":                          schema.StringAttribute{MarkdownDescription: "Short identifier used in Linear URLs.", Computed: true},
		"filter_timezone":                  schema.StringAttribute{MarkdownDescription: "Timezone used to evaluate date filters.", Computed: true},
		"organization_view_preferences_id": schema.StringAttribute{MarkdownDescription: "UUID of the shared view preferences, if set.", Computed: true},
		"id": schema.StringAttribute{
			MarkdownDescription: "UUID of the view.",
			Computed:            true,
		},
		"name": schema.StringAttribute{
			MarkdownDescription: "Name of the view.",
			Computed:            true,
		},
		"description": schema.StringAttribute{
			MarkdownDescription: "Description of the view.",
			Computed:            true,
		},
		"icon": schema.StringAttribute{
			MarkdownDescription: "Icon of the view.",
			Computed:            true,
		},
		"color": schema.StringAttribute{
			MarkdownDescription: "Colour of the view icon as a hex string.",
			Computed:            true,
		},
		"shared": schema.BoolAttribute{
			MarkdownDescription: "Whether the view is visible to the whole workspace.",
			Computed:            true,
		},
		"model_name": schema.StringAttribute{
			MarkdownDescription: "What the view lists — `Issue`, `Project`, `Initiative` or `FeedItem`.",
			Computed:            true,
		},
		"team_id": schema.StringAttribute{
			MarkdownDescription: "UUID of the team the view is scoped to, null for a workspace-wide view.",
			Computed:            true,
		},
		"owner_id": schema.StringAttribute{
			MarkdownDescription: "UUID of the user who owns the view.",
			Computed:            true,
		},
		"filter_json":            jsonAttr("Issue filter as Linear stores it, normalised."),
		"project_filter_json":    jsonAttr("Project filter as Linear stores it, normalised."),
		"initiative_filter_json": jsonAttr("Initiative filter as Linear stores it, normalised."),
		"feed_item_filter_json":  jsonAttr("Feed item filter as Linear stores it, normalised."),
	}

	if !computedOnly {
		attrs["team_id"] = schema.StringAttribute{
			MarkdownDescription: "UUID of the team that owns the view. Set this to narrow a lookup by `name`.",
			Optional:            true, Computed: true,
		}
		attrs["id"] = schema.StringAttribute{
			MarkdownDescription: "UUID of the view. Set either this or `name`.",
			Optional:            true,
			Computed:            true,
		}
		attrs["name"] = schema.StringAttribute{
			MarkdownDescription: "Name of the view. Set either this or `id`. Ambiguous when several views share " +
				"a name. Narrow the lookup with `team_id` or use `id`.",
			Optional: true,
			Computed: true,
		}
	}
	return attrs
}

func customViewDataSourceSchema() schema.Schema {
	return schema.Schema{
		MarkdownDescription: "Looks up a Linear custom view by UUID or name.\n\n" +
			"Reading the filter of an existing view is the quickest way to work out what to put in a " +
			"`linear_custom_view` resource's `filter_json`.",
		Attributes: customViewDataSourceAttributeSchema(false),
	}
}

func customViewsDataSourceSchema() schema.Schema {
	return schema.Schema{
		MarkdownDescription: "Lists accessible personal and shared custom views. Linear excludes views scoped to a specific project or initiative. Use `linear_custom_view` by UUID for these.",
		Attributes: map[string]schema.Attribute{
			"include_archived": includeArchivedAttribute(),
			"team_id":          schema.StringAttribute{Optional: true, MarkdownDescription: "Only return views owned by this team."},
			"model_name":       schema.StringAttribute{Optional: true, MarkdownDescription: "Only return views for this model, e.g. `Issue` or `Project`."},
			"shared":           schema.BoolAttribute{Optional: true, MarkdownDescription: "Only return shared views when true, or unshared views when false."},
			"custom_views": schema.ListNestedAttribute{
				MarkdownDescription: "The views, as Linear returns them.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: customViewDataSourceAttributeSchema(true),
				},
			},
		},
	}
}

type viewSubscriptionStatus struct {
	CustomViewID   types.String `tfsdk:"custom_view_id"`
	HasSubscribers types.Bool   `tfsdk:"has_subscribers"`
}

// NewCustomViewSubscriptionStatusDataSource returns the linear_custom_view_subscription_status data source.
func NewCustomViewSubscriptionStatusDataSource() datasource.DataSource {
	return &standardDataSource{
		typeName: "custom_view_subscription_status",
		kind:     "custom view subscription status",
		schema: func() schema.Schema {
			return schema.Schema{
				MarkdownDescription: "Checks for active notification subscribers other than the authenticated user. Useful before replacing or deleting a shared view. No subscriber identities are requested.",
				Attributes: map[string]schema.Attribute{
					"custom_view_id":  schema.StringAttribute{Required: true, MarkdownDescription: "UUID of the custom view."},
					"has_subscribers": schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether other users subscribe to this view."},
				},
			}
		},
		newModel: func() any { return &viewSubscriptionStatus{} },
		read: func(ctx context.Context, c *client.Client, model any) error {
			m := model.(*viewSubscriptionStatus)
			if m.CustomViewID.ValueString() == "" {
				return fmt.Errorf("provide a custom view UUID")
			}
			var payload struct {
				HasSubscribers *bool `json:"hasSubscribers"`
			}
			if err := (entity{name: "customViewHasSubscribers", fields: "hasSubscribers"}).read(ctx, c, m.CustomViewID.ValueString(), &payload); err != nil {
				return err
			}
			if payload.HasSubscribers == nil {
				return fmt.Errorf("the Linear API omitted the subscription status")
			}
			m.HasSubscribers = types.BoolPointerValue(payload.HasSubscribers)
			return nil
		},
	}
}
