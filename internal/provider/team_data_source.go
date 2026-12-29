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

// The selection is deliberately narrower than the resource's: a data source
// exists to reference a team from elsewhere in the configuration, so identity
// and the handful of settings worth branching on are enough.
const teamDataSourceFields = `id name key description icon color visibility timezone retiredAt scimManaged scimGroupName
	cyclesEnabled triageEnabled parent { id }
	archivedAt displayName integrationsSettings { id } triageResponsibility { id }
	defaultIssueState { id } triageIssueState { id } defaultProjectTemplate { id } defaultTemplateForMembers { id }
	defaultTemplateForNonMembers { id } inheritIssueEstimation inheritWorkflowStatuses issueEstimationType
	requirePriorityToLeaveTriage allMembersCanJoin aiDiscussionSummariesEnabled aiThreadSummariesEnabled`

// NewTeamDataSource returns a new linear_team data source.
func NewTeamDataSource() datasource.DataSource {
	return &standardDataSource{
		typeName: "team",
		kind:     "team",
		schema:   teamDataSourceSchema,
		newModel: func() any { return &teamDataSourceModel{} },
		read: func(ctx context.Context, c *client.Client, model any) error {
			return readTeam(ctx, c, model.(*teamDataSourceModel))
		},
	}
}

// NewTeamsDataSource returns a new linear_teams data source.
func NewTeamsDataSource() datasource.DataSource {
	return &standardDataSource{
		typeName: "teams",
		kind:     "teams",
		schema:   teamsDataSourceSchema,
		newModel: func() any { return &teamsDataSourceModel{} },
		read: func(ctx context.Context, c *client.Client, model any) error {
			return readTeams(ctx, c, model.(*teamsDataSourceModel))
		},
	}
}

type teamDataSourceAttributes struct {
	ID                           string  `json:"id"`
	Name                         string  `json:"name"`
	Key                          string  `json:"key"`
	Description                  *string `json:"description"`
	Icon                         *string `json:"icon"`
	Color                        *string `json:"color"`
	Visibility                   string  `json:"visibility"`
	RetiredAt                    *string `json:"retiredAt"`
	SCIMManaged                  bool    `json:"scimManaged"`
	SCIMGroupName                *string `json:"scimGroupName"`
	Timezone                     string  `json:"timezone"`
	CyclesEnabled                bool    `json:"cyclesEnabled"`
	TriageEnabled                bool    `json:"triageEnabled"`
	Parent                       *ref    `json:"parent"`
	ArchivedAt                   *string `json:"archivedAt"`
	DisplayName                  string  `json:"displayName"`
	IntegrationsSettings         *ref    `json:"integrationsSettings"`
	TriageResponsibility         *ref    `json:"triageResponsibility"`
	DefaultIssueState            *ref    `json:"defaultIssueState"`
	TriageIssueState             *ref    `json:"triageIssueState"`
	DefaultProjectTemplate       *ref    `json:"defaultProjectTemplate"`
	DefaultTemplateForMembers    *ref    `json:"defaultTemplateForMembers"`
	DefaultTemplateForNonMembers *ref    `json:"defaultTemplateForNonMembers"`
	InheritIssueEstimation       bool    `json:"inheritIssueEstimation"`
	InheritWorkflowStatuses      bool    `json:"inheritWorkflowStatuses"`
	IssueEstimationType          string  `json:"issueEstimationType"`
	RequirePriorityToLeaveTriage bool    `json:"requirePriorityToLeaveTriage"`
	AllMembersCanJoin            *bool   `json:"allMembersCanJoin"`
	AIDiscussionSummariesEnabled bool    `json:"aiDiscussionSummariesEnabled"`
	AIThreadSummariesEnabled     bool    `json:"aiThreadSummariesEnabled"`
}

type teamDataSourceModel struct {
	ID                             types.String `tfsdk:"id"`
	Key                            types.String `tfsdk:"key"`
	Name                           types.String `tfsdk:"name"`
	Description                    types.String `tfsdk:"description"`
	Icon                           types.String `tfsdk:"icon"`
	Color                          types.String `tfsdk:"color"`
	Private                        types.Bool   `tfsdk:"private"`
	Visibility                     types.String `tfsdk:"visibility"`
	RetiredAt                      types.String `tfsdk:"retired_at"`
	SCIMManaged                    types.Bool   `tfsdk:"scim_managed"`
	SCIMGroupName                  types.String `tfsdk:"scim_group_name"`
	Timezone                       types.String `tfsdk:"timezone"`
	CyclesEnabled                  types.Bool   `tfsdk:"cycles_enabled"`
	TriageEnabled                  types.Bool   `tfsdk:"triage_enabled"`
	ParentID                       types.String `tfsdk:"parent_id"`
	ArchivedAt                     types.String `tfsdk:"archived_at"`
	DisplayName                    types.String `tfsdk:"display_name"`
	IntegrationsSettingsID         types.String `tfsdk:"integrations_settings_id"`
	TriageResponsibilityID         types.String `tfsdk:"triage_responsibility_id"`
	DefaultIssueStateID            types.String `tfsdk:"default_issue_state_id"`
	TriageIssueStateID             types.String `tfsdk:"triage_issue_state_id"`
	DefaultProjectTemplateID       types.String `tfsdk:"default_project_template_id"`
	DefaultTemplateForMembersID    types.String `tfsdk:"default_template_for_members_id"`
	DefaultTemplateForNonMembersID types.String `tfsdk:"default_template_for_non_members_id"`
	InheritIssueEstimation         types.Bool   `tfsdk:"inherit_issue_estimation"`
	InheritWorkflowStatuses        types.Bool   `tfsdk:"inherit_workflow_statuses"`
	IssueEstimationType            types.String `tfsdk:"issue_estimation_type"`
	RequirePriorityToLeaveTriage   types.Bool   `tfsdk:"require_priority_to_leave_triage"`
	AllMembersCanJoin              types.Bool   `tfsdk:"all_members_can_join"`
	AIDiscussionSummariesEnabled   types.Bool   `tfsdk:"ai_discussion_summaries_enabled"`
	AIThreadSummariesEnabled       types.Bool   `tfsdk:"ai_thread_summaries_enabled"`
}

func (m *teamDataSourceModel) fill(a *teamDataSourceAttributes) {
	m.ID = types.StringValue(a.ID)
	m.ArchivedAt = types.StringPointerValue(a.ArchivedAt)
	m.DisplayName = types.StringValue(a.DisplayName)
	m.IntegrationsSettingsID = refID(a.IntegrationsSettings)
	m.TriageResponsibilityID = refID(a.TriageResponsibility)
	m.DefaultIssueStateID = refID(a.DefaultIssueState)
	m.TriageIssueStateID = refID(a.TriageIssueState)
	m.DefaultProjectTemplateID = refID(a.DefaultProjectTemplate)
	m.DefaultTemplateForMembersID = refID(a.DefaultTemplateForMembers)
	m.DefaultTemplateForNonMembersID = refID(a.DefaultTemplateForNonMembers)
	m.InheritIssueEstimation = types.BoolValue(a.InheritIssueEstimation)
	m.InheritWorkflowStatuses = types.BoolValue(a.InheritWorkflowStatuses)
	m.IssueEstimationType = types.StringValue(a.IssueEstimationType)
	m.RequirePriorityToLeaveTriage = types.BoolValue(a.RequirePriorityToLeaveTriage)
	m.AllMembersCanJoin = types.BoolPointerValue(a.AllMembersCanJoin)
	m.AIDiscussionSummariesEnabled = types.BoolValue(a.AIDiscussionSummariesEnabled)
	m.AIThreadSummariesEnabled = types.BoolValue(a.AIThreadSummariesEnabled)
	m.Name = types.StringValue(a.Name)
	m.Key = types.StringValue(a.Key)
	m.Description = types.StringPointerValue(a.Description)
	m.Icon = types.StringPointerValue(a.Icon)
	m.Color = types.StringPointerValue(a.Color)
	m.Visibility = stringOrNull(a.Visibility)
	m.Private = types.BoolValue(a.Visibility == "private")
	m.RetiredAt = types.StringPointerValue(a.RetiredAt)
	m.SCIMManaged = types.BoolValue(a.SCIMManaged)
	m.SCIMGroupName = types.StringPointerValue(a.SCIMGroupName)
	m.Timezone = types.StringValue(a.Timezone)
	m.CyclesEnabled = types.BoolValue(a.CyclesEnabled)
	m.TriageEnabled = types.BoolValue(a.TriageEnabled)
	m.ParentID = refID(a.Parent)
}

func readTeam(ctx context.Context, c *client.Client, m *teamDataSourceModel) error {
	// By id when given, otherwise by key — the identifier prefix humans use.
	if !m.ID.IsNull() && m.ID.ValueString() != "" {
		var raw json.RawMessage
		if err := (entity{name: "team", fields: teamDataSourceFields}).read(ctx, c, m.ID.ValueString(), &raw); err != nil {
			return err
		}
		var a teamDataSourceAttributes
		if err := json.Unmarshal(raw, &a); err != nil {
			return err
		}
		if a.ID != m.ID.ValueString() || (m.Key.ValueString() != "" && a.Key != m.Key.ValueString()) {
			return fmt.Errorf("the Linear API returned a different team")
		}
		m.fill(&a)
		return nil
	}

	if m.Key.IsNull() || m.Key.ValueString() == "" {
		return fmt.Errorf("set either id or key")
	}

	var teams []teamDataSourceAttributes
	err := connection(ctx, c, "teams", "$filter: TeamFilter", "filter: $filter", teamDataSourceFields,
		map[string]any{"filter": map[string]any{"key": map[string]any{"eq": m.Key.ValueString()}}}, &teams)
	if err != nil {
		return err
	}
	if len(teams) == 0 {
		return fmt.Errorf("no team with key %q", m.Key.ValueString())
	}
	if len(teams) != 1 || teams[0].ID == "" || teams[0].Key != m.Key.ValueString() {
		return fmt.Errorf("the Linear API did not return a unique matching team")
	}
	m.fill(&teams[0])
	return nil
}

type teamsDataSourceModel struct {
	IncludeArchived types.Bool            `tfsdk:"include_archived"`
	Teams           []teamDataSourceModel `tfsdk:"teams"`
}

func readTeams(ctx context.Context, c *client.Client, m *teamsDataSourceModel) error {
	var teams []teamDataSourceAttributes
	if err := filteredConnection(ctx, c, "teams", teamDataSourceFields, "TeamFilter", nil, m.IncludeArchived.ValueBool(), &teams); err != nil {
		return err
	}
	m.Teams = make([]teamDataSourceModel, 0, len(teams))
	for i := range teams {
		var one teamDataSourceModel
		one.fill(&teams[i])
		m.Teams = append(m.Teams, one)
	}
	return nil
}

func teamDataSourceAttributeSchema(computedOnly bool) map[string]schema.Attribute {
	idAttr := schema.StringAttribute{
		MarkdownDescription: "UUID of the team.",
		Computed:            true,
	}
	keyAttr := schema.StringAttribute{
		MarkdownDescription: "Team key — the issue identifier prefix, e.g. `ENG`.",
		Computed:            true,
	}
	if !computedOnly {
		idAttr.Optional = true
		idAttr.MarkdownDescription = "UUID of the team. Set either this or `key`."
		keyAttr.Optional = true
		keyAttr.MarkdownDescription = "Team key — the issue identifier prefix, e.g. `ENG`. Set either this or `id`."
	}

	return map[string]schema.Attribute{
		"archived_at":                         schema.StringAttribute{MarkdownDescription: "When this record was archived, if applicable.", Computed: true},
		"display_name":                        schema.StringAttribute{MarkdownDescription: "Name including any parent team context.", Computed: true},
		"integrations_settings_id":            schema.StringAttribute{MarkdownDescription: "UUID of the team integration settings, if present.", Computed: true},
		"triage_responsibility_id":            schema.StringAttribute{MarkdownDescription: "UUID of the team triage responsibility, if configured.", Computed: true},
		"default_issue_state_id":              schema.StringAttribute{MarkdownDescription: "UUID of the default workflow state for new issues.", Computed: true},
		"triage_issue_state_id":               schema.StringAttribute{MarkdownDescription: "UUID of the workflow state for incoming triage issues.", Computed: true},
		"default_project_template_id":         schema.StringAttribute{MarkdownDescription: "UUID of the default project template.", Computed: true},
		"default_template_for_members_id":     schema.StringAttribute{MarkdownDescription: "UUID of the default issue template for members.", Computed: true},
		"default_template_for_non_members_id": schema.StringAttribute{MarkdownDescription: "UUID of the default issue template for non-members.", Computed: true},
		"inherit_issue_estimation":            schema.BoolAttribute{MarkdownDescription: "Whether the team inherits its parent’s estimation settings.", Computed: true},
		"inherit_workflow_statuses":           schema.BoolAttribute{MarkdownDescription: "Whether the team inherits its parent’s workflow states.", Computed: true},
		"issue_estimation_type":               schema.StringAttribute{MarkdownDescription: "The team’s estimation scale.", Computed: true},
		"require_priority_to_leave_triage":    schema.BoolAttribute{MarkdownDescription: "Whether leaving triage requires an issue priority.", Computed: true},
		"all_members_can_join":                schema.BoolAttribute{MarkdownDescription: "Whether any workspace member can join the team.", Computed: true},
		"ai_discussion_summaries_enabled":     schema.BoolAttribute{MarkdownDescription: "Whether AI summaries for discussions are enabled.", Computed: true},
		"ai_thread_summaries_enabled":         schema.BoolAttribute{MarkdownDescription: "Whether AI summaries for comment threads are enabled.", Computed: true},
		"id":                                  idAttr,
		"key":                                 keyAttr,
		"name": schema.StringAttribute{
			MarkdownDescription: "Name of the team.",
			Computed:            true,
		},
		"description": schema.StringAttribute{
			MarkdownDescription: "Description of the team.",
			Computed:            true,
		},
		"icon": schema.StringAttribute{
			MarkdownDescription: "Icon of the team.",
			Computed:            true,
		},
		"color": schema.StringAttribute{
			MarkdownDescription: "Colour of the team as a hex string.",
			Computed:            true,
		},
		"visibility": schema.StringAttribute{
			MarkdownDescription: "Effective team visibility, `public`, `private` or `restricted`.",
			Computed:            true,
		},
		"retired_at": schema.StringAttribute{
			MarkdownDescription: "When the team was retired, or null for an active team.",
			Computed:            true,
		},
		"scim_managed": schema.BoolAttribute{
			MarkdownDescription: "Whether SCIM manages team membership.",
			Computed:            true,
		},
		"scim_group_name": schema.StringAttribute{
			MarkdownDescription: "SCIM group name for this team.",
			Computed:            true,
		},
		"private": schema.BoolAttribute{
			MarkdownDescription: "Whether `visibility` is `private`. Restricted teams return false.",
			Computed:            true,
		},
		"timezone": schema.StringAttribute{
			MarkdownDescription: "Timezone the team's cycles and SLAs are computed in.",
			Computed:            true,
		},
		"cycles_enabled": schema.BoolAttribute{
			MarkdownDescription: "Whether Linear generates cycles for the team.",
			Computed:            true,
		},
		"triage_enabled": schema.BoolAttribute{
			MarkdownDescription: "Whether the team has a triage inbox.",
			Computed:            true,
		},
		"parent_id": schema.StringAttribute{
			MarkdownDescription: "UUID of the parent team, if the team nests under one.",
			Computed:            true,
		},
	}
}

func teamDataSourceSchema() schema.Schema {
	return schema.Schema{
		MarkdownDescription: "Looks up a Linear team by UUID or by team key — useful for referencing a team this " +
			"configuration does not manage.",
		Attributes: teamDataSourceAttributeSchema(false),
	}
}

func teamsDataSourceSchema() schema.Schema {
	return schema.Schema{
		MarkdownDescription: "Lists teams whose issues the caller can access. Use `linear_administrable_teams` to check settings access separately.",
		Attributes: map[string]schema.Attribute{
			"include_archived": includeArchivedAttribute(),
			"teams": schema.ListNestedAttribute{
				MarkdownDescription: "The teams, as Linear returns them.",
				Computed:            true,
				NestedObject:        schema.NestedAttributeObject{Attributes: teamDataSourceAttributeSchema(true)},
			},
		},
	}
}

// NewAdministrableTeamsDataSource returns the linear_administrable_teams data source.
func NewAdministrableTeamsDataSource() datasource.DataSource {
	return catalog("administrable_teams", "administrableTeams", pageCollection, catalogColumns{
		{"id", "id", columnString | nonNullValue, "UUID of the team."},
		{"name", "name", columnString | nonNullValue, "Team name."},
		{"display_name", "displayName", columnString | nonNullValue, "Team name as displayed by Linear."},
		{"key", "key", columnString | nonNullValue, "Team key used for issue identifiers."},
		{"visibility", "visibility", columnString | nonNullValue, "Effective team visibility."},
		{"parent_id", "parent.id", columnString | nonNullValue, "UUID of the parent team, when available."},
		{"retired_at", "retiredAt", columnString, "Time when the team was retired, if applicable."},
		{"archived_at", "archivedAt", columnString, "Time when the team was archived, if applicable."},
	}, "Lists teams whose settings the authenticated account can administer, including teams whose issues it cannot access. Use `linear_teams` for teams selected by issue access.")
}
