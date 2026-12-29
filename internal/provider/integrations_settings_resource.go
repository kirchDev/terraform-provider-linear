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
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// This is the layer above the integration itself. Connecting Slack is an OAuth
// flow — not idempotent, not declarative, so no resource for it. Which events
// that connection then posts is plain configuration, and that is what this
// manages. Attach it to exactly one of a team, project, initiative or custom
// view; all four anchors are fixed at creation.
var integrationsSettingsEntity = entity{
	name: "integrationsSettings",
	fields: `id contextViewType
		slackProjectCommentCreated slackInitiativeCommentCreated
		slackIssueNewComment slackIssueAddedToTriage slackIssueAddedToView
		slackIssueStatusChangedAll slackIssueStatusChangedDone
		slackIssueSlaBreached slackIssueSlaHighRisk
		slackProjectUpdateCreated slackProjectUpdateCreatedToTeam slackProjectUpdateCreatedToWorkspace
		slackInitiativeUpdateCreated microsoftTeamsProjectUpdateCreated
		team { id } project { id } initiative { id }`,
}

// NewIntegrationsSettingsResource returns a new linear_integrations_settings resource.
func NewIntegrationsSettingsResource() resource.Resource {
	return &integrationsSettingsResource{&standardResource{
		entity:   integrationsSettingsEntity,
		typeName: "integrations_settings",
		kind:     "integrations settings",
		schema:   integrationsSettingsSchema,
		newModel: func() crudModel { return &integrationsSettingsModel{} },
	}}
}

type integrationsSettingsResource struct{ *standardResource }

func (m *integrationsSettingsModel) validate(_ context.Context) diag.Diagnostics {
	var diags diag.Diagnostics
	old, current := m.SlackIssueCreated, m.SlackIssueAddedToView
	if !old.IsNull() && !old.IsUnknown() && !current.IsNull() && !current.IsUnknown() && !old.Equal(current) {
		diags.AddAttributeError(path.Root("slack_issue_created"), "Conflicting Slack notification settings",
			"Linear retired slack_issue_created. Both names now set the same notification. "+
				"Remove slack_issue_created and set slack_issue_added_to_view to the desired value.")
	}
	return diags
}

// Only the create mutation accepts a destination. Already-managed settings
// and imports can keep their original destination without declaring it again.
func (m *integrationsSettingsModel) validateDestination() diag.Diagnostics {
	var diags diag.Diagnostics
	count := 0
	for _, id := range []types.String{m.TeamID, m.ProjectID, m.InitiativeID, m.CustomViewID} {
		if id.IsUnknown() {
			return diags
		}
		if !id.IsNull() {
			if id.ValueString() == "" {
				diags.AddError("Empty integrations settings destination", "Supply a destination UUID or omit the unused attribute.")
				return diags
			}
			count++
		}
	}
	if count != 1 {
		diags.AddError("Invalid integrations settings destination",
			"Creating settings requires exactly one of team_id, project_id, initiative_id or custom_view_id. "+
				"Import the settings UUID to manage existing notifications without creating a destination.")
	} else if m.TeamID.IsNull() && !m.ContextViewType.IsNull() && !m.ContextViewType.IsUnknown() {
		diags.AddAttributeError(path.Root("context_view_type"), "Team view requires a team",
			"Use context_view_type with team_id or omit the view type.")
	}
	return diags
}

// A replacement can reach Create with a non-null prior state during planning.
// Check the resolved configuration here too, before sending any mutation.
func (r *integrationsSettingsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var config integrationsSettingsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(config.validate(ctx)...)
	resp.Diagnostics.Append(config.validateDestination()...)
	if resp.Diagnostics.HasError() {
		return
	}
	existing, err := r.existingSettings(ctx, &config)
	if err != nil {
		resp.Diagnostics.AddError("Unable to identify Linear integration settings",
			err.Error()+". Verify the destination and import the settings UUID to manage a specific record.")
		return
	}
	if existing == nil {
		r.standardResource.Create(ctx, req, resp)
		if resp.Diagnostics.HasError() && (!config.CustomViewID.IsNull() || !config.ContextViewType.IsNull()) {
			resp.Diagnostics.AddWarning("Check for existing Linear integration settings",
				"Linear does not expose a lookup by custom view or context view. If settings already exist for this destination, import their UUID instead.")
		}
		return
	}

	// Adopt only unambiguously matched general settings. Send the configured
	// toggles, not computed defaults or values from a replaced destination.
	changes := changedInput(config.input(ctx, true), existing.input(ctx, true))
	if len(changes) > 0 {
		if err := r.update(ctx, existing.id(), changes); err != nil {
			resp.Diagnostics.AddError("Unable to update existing Linear integration settings", err.Error())
			return
		}
		r.refresh(ctx, existing, false, &resp.State, &resp.Diagnostics)
	} else {
		resp.Diagnostics.Append(resp.State.Set(ctx, existing)...)
	}
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.AddWarning("Adopted existing Linear integration settings",
			"Linear already had general settings for this destination. Only configured notifications are managed. Destroy leaves all notifications in place.")
	}
}

// Team, Project and Initiative each expose one general settings object.
// A custom view has no such field, and a team context cannot be selected here.
func (r *integrationsSettingsResource) existingSettings(ctx context.Context, config *integrationsSettingsModel) (*integrationsSettingsModel, error) {
	if !config.CustomViewID.IsNull() || !config.ContextViewType.IsNull() {
		return nil, nil
	}
	parent, id := "team", config.TeamID.ValueString()
	if !config.ProjectID.IsNull() {
		parent, id = "project", config.ProjectID.ValueString()
	} else if !config.InitiativeID.IsNull() {
		parent, id = "initiative", config.InitiativeID.ValueString()
	}
	scope := entity{name: parent, fields: "id integrationsSettings { " + integrationsSettingsEntity.fields + " }"}
	var data struct {
		ID       string          `json:"id"`
		Settings json.RawMessage `json:"integrationsSettings"`
	}
	if err := scope.read(ctx, r.client, id, &data); err != nil {
		return nil, err
	}
	if id == "" || data.ID != id || len(data.Settings) == 0 {
		return nil, fmt.Errorf("the Linear API returned an incomplete or different %s", parent)
	}
	if string(data.Settings) == "null" {
		return nil, nil
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data.Settings, &fields); err != nil {
		return nil, err
	}
	for _, key := range []string{"team", "project", "initiative", "contextViewType"} {
		if _, ok := fields[key]; !ok {
			return nil, fmt.Errorf("the Linear API omitted %s on existing settings", key)
		}
	}
	existing := &integrationsSettingsModel{SlackIssueCreated: config.SlackIssueCreated}
	if err := existing.decode(ctx, data.Settings); err != nil {
		return nil, err
	}
	if existing.id() == "" || !existing.ContextViewType.IsNull() || !existing.TeamID.Equal(config.TeamID) ||
		!existing.ProjectID.Equal(config.ProjectID) || !existing.InitiativeID.Equal(config.InitiativeID) {
		return nil, fmt.Errorf("the settings returned for this %s do not uniquely identify the requested destination", parent)
	}
	return existing, nil
}

// A configuration using the old name drives the canonical attribute as well.
// Updating that configuration must not pin the canonical plan to its old value.
func (r *integrationsSettingsResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	var config integrationsSettingsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var prior integrationsSettingsModel
	if !req.State.Raw.IsNull() {
		resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	}
	if req.State.Raw.IsNull() || config.changesDestination(&prior) {
		resp.Diagnostics.Append(config.validateDestination()...)
	}
	if !config.SlackIssueCreated.IsNull() && config.SlackIssueAddedToView.IsNull() {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("slack_issue_added_to_view"), config.SlackIssueCreated)...)
	}
}

// Check every immutable setting before a replacement can drop the old state.
// Missing Optional+Computed anchors continue to use the imported destination.
func (m *integrationsSettingsModel) changesDestination(prior *integrationsSettingsModel) bool {
	changed := func(next, old types.String) bool {
		return !next.IsNull() && !next.IsUnknown() && !next.Equal(old)
	}
	return changed(m.TeamID, prior.TeamID) || changed(m.ProjectID, prior.ProjectID) ||
		changed(m.InitiativeID, prior.InitiativeID) || changed(m.CustomViewID, prior.CustomViewID) ||
		changed(m.ContextViewType, prior.ContextViewType)
}

// Linear exposes no integrationsSettingsDelete. Deleting the connection
// instead would affect unrelated notification settings and revoke access.
func (r *integrationsSettingsResource) Delete(_ context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	resp.Diagnostics.AddWarning("Linear integration settings left in place",
		"Linear has no delete operation for these settings. Destroy only removes management from state. "+
			"Disable individual notifications before destroying this resource to stop receiving them.")
}

type integrationsSettingsAttributes struct {
	ID              string  `json:"id"`
	ContextViewType *string `json:"contextViewType"`

	SlackProjectCommentCreated    *bool `json:"slackProjectCommentCreated"`
	SlackInitiativeCommentCreated *bool `json:"slackInitiativeCommentCreated"`
	SlackIssueNewComment          *bool `json:"slackIssueNewComment"`
	SlackIssueAddedToTriage       *bool `json:"slackIssueAddedToTriage"`
	SlackIssueAddedToView         *bool `json:"slackIssueAddedToView"`
	SlackIssueStatusChangedAll    *bool `json:"slackIssueStatusChangedAll"`
	SlackIssueStatusChangedDone   *bool `json:"slackIssueStatusChangedDone"`
	SlackIssueSlaBreached         *bool `json:"slackIssueSlaBreached"`
	SlackIssueSlaHighRisk         *bool `json:"slackIssueSlaHighRisk"`

	SlackProjectUpdateCreated            *bool `json:"slackProjectUpdateCreated"`
	SlackProjectUpdateCreatedToTeam      *bool `json:"slackProjectUpdateCreatedToTeam"`
	SlackProjectUpdateCreatedToWorkspace *bool `json:"slackProjectUpdateCreatedToWorkspace"`
	SlackInitiativeUpdateCreated         *bool `json:"slackInitiativeUpdateCreated"`
	MicrosoftTeamsProjectUpdateCreated   *bool `json:"microsoftTeamsProjectUpdateCreated"`

	Team       *ref `json:"team"`
	Project    *ref `json:"project"`
	Initiative *ref `json:"initiative"`
}

type integrationsSettingsModel struct {
	ID              types.String `tfsdk:"id"`
	TeamID          types.String `tfsdk:"team_id"`
	ProjectID       types.String `tfsdk:"project_id"`
	InitiativeID    types.String `tfsdk:"initiative_id"`
	CustomViewID    types.String `tfsdk:"custom_view_id"`
	ContextViewType types.String `tfsdk:"context_view_type"`

	SlackProjectCommentCreated    types.Bool `tfsdk:"slack_project_comment_created"`
	SlackInitiativeCommentCreated types.Bool `tfsdk:"slack_initiative_comment_created"`
	SlackIssueCreated             types.Bool `tfsdk:"slack_issue_created"`
	SlackIssueNewComment          types.Bool `tfsdk:"slack_issue_new_comment"`
	SlackIssueAddedToTriage       types.Bool `tfsdk:"slack_issue_added_to_triage"`
	SlackIssueAddedToView         types.Bool `tfsdk:"slack_issue_added_to_view"`
	SlackIssueStatusChangedAll    types.Bool `tfsdk:"slack_issue_status_changed_all"`
	SlackIssueStatusChangedDone   types.Bool `tfsdk:"slack_issue_status_changed_done"`
	SlackIssueSlaBreached         types.Bool `tfsdk:"slack_issue_sla_breached"`
	SlackIssueSlaHighRisk         types.Bool `tfsdk:"slack_issue_sla_high_risk"`

	SlackProjectUpdateCreated            types.Bool `tfsdk:"slack_project_update_created"`
	SlackProjectUpdateCreatedToTeam      types.Bool `tfsdk:"slack_project_update_created_to_team"`
	SlackProjectUpdateCreatedToWorkspace types.Bool `tfsdk:"slack_project_update_created_to_workspace"`
	SlackInitiativeUpdateCreated         types.Bool `tfsdk:"slack_initiative_update_created"`
	MicrosoftTeamsProjectUpdateCreated   types.Bool `tfsdk:"microsoft_teams_project_update_created"`
}

func (m *integrationsSettingsModel) id() string { return m.ID.ValueString() }

func (m *integrationsSettingsModel) decode(_ context.Context, raw json.RawMessage) error {
	var a integrationsSettingsAttributes
	if err := json.Unmarshal(raw, &a); err != nil {
		return err
	}
	m.ID = types.StringValue(a.ID)
	m.ContextViewType = types.StringPointerValue(a.ContextViewType)

	m.SlackProjectCommentCreated = types.BoolPointerValue(a.SlackProjectCommentCreated)
	m.SlackInitiativeCommentCreated = types.BoolPointerValue(a.SlackInitiativeCommentCreated)
	if !m.SlackIssueCreated.IsNull() {
		m.SlackIssueCreated = types.BoolPointerValue(a.SlackIssueAddedToView)
	}
	m.SlackIssueNewComment = types.BoolPointerValue(a.SlackIssueNewComment)
	m.SlackIssueAddedToTriage = types.BoolPointerValue(a.SlackIssueAddedToTriage)
	m.SlackIssueAddedToView = types.BoolPointerValue(a.SlackIssueAddedToView)
	m.SlackIssueStatusChangedAll = types.BoolPointerValue(a.SlackIssueStatusChangedAll)
	m.SlackIssueStatusChangedDone = types.BoolPointerValue(a.SlackIssueStatusChangedDone)
	m.SlackIssueSlaBreached = types.BoolPointerValue(a.SlackIssueSlaBreached)
	m.SlackIssueSlaHighRisk = types.BoolPointerValue(a.SlackIssueSlaHighRisk)

	m.SlackProjectUpdateCreated = types.BoolPointerValue(a.SlackProjectUpdateCreated)
	m.SlackProjectUpdateCreatedToTeam = types.BoolPointerValue(a.SlackProjectUpdateCreatedToTeam)
	m.SlackProjectUpdateCreatedToWorkspace = types.BoolPointerValue(a.SlackProjectUpdateCreatedToWorkspace)
	m.SlackInitiativeUpdateCreated = types.BoolPointerValue(a.SlackInitiativeUpdateCreated)
	m.MicrosoftTeamsProjectUpdateCreated = types.BoolPointerValue(a.MicrosoftTeamsProjectUpdateCreated)

	m.TeamID = refID(a.Team)
	m.ProjectID = refID(a.Project)
	m.InitiativeID = refID(a.Initiative)
	// custom_view_id has no read path — IntegrationsSettings does not expose the
	// view it was attached to — so it keeps whatever the configuration declared.
	return nil
}

func (m *integrationsSettingsModel) input(_ context.Context, forUpdate bool) map[string]any {
	in := map[string]any{}
	putBool(in, "slackProjectCommentCreated", m.SlackProjectCommentCreated, false)
	putBool(in, "slackInitiativeCommentCreated", m.SlackInitiativeCommentCreated, false)
	putBool(in, "slackIssueNewComment", m.SlackIssueNewComment, false)
	putBool(in, "slackIssueAddedToTriage", m.SlackIssueAddedToTriage, false)
	// A pre-upgrade state can carry different values for both names. The
	// current field is authoritative even when refresh was disabled. The
	// ModifyPlan hook projects legacy-only configuration onto this field.
	if m.SlackIssueAddedToView.IsNull() || m.SlackIssueAddedToView.IsUnknown() {
		putBool(in, "slackIssueAddedToView", m.SlackIssueCreated, false)
	} else {
		putBool(in, "slackIssueAddedToView", m.SlackIssueAddedToView, false)
	}
	putBool(in, "slackIssueStatusChangedAll", m.SlackIssueStatusChangedAll, false)
	putBool(in, "slackIssueStatusChangedDone", m.SlackIssueStatusChangedDone, false)
	putBool(in, "slackIssueSlaBreached", m.SlackIssueSlaBreached, false)
	putBool(in, "slackIssueSlaHighRisk", m.SlackIssueSlaHighRisk, false)
	putBool(in, "slackProjectUpdateCreated", m.SlackProjectUpdateCreated, false)
	putBool(in, "slackProjectUpdateCreatedToTeam", m.SlackProjectUpdateCreatedToTeam, false)
	putBool(in, "slackProjectUpdateCreatedToWorkspace", m.SlackProjectUpdateCreatedToWorkspace, false)
	putBool(in, "slackInitiativeUpdateCreated", m.SlackInitiativeUpdateCreated, false)
	putBool(in, "microsoftTeamsProjectUpdateCreated", m.MicrosoftTeamsProjectUpdateCreated, false)

	// The anchors and the view type only exist on the create input.
	if !forUpdate {
		putString(in, "teamId", m.TeamID, false)
		putString(in, "projectId", m.ProjectID, false)
		putString(in, "initiativeId", m.InitiativeID, false)
		putString(in, "customViewId", m.CustomViewID, false)
		putString(in, "contextViewType", m.ContextViewType, false)
	}
	return in
}

func integrationsSettingsSchema() schema.Schema {
	// The anchors are fixed at creation and Linear reports them back, so they are
	// Optional + Computed: an anchor the configuration omits keeps whatever the
	// resource was created against instead of planning a replace against null.
	replaceString := func(desc string) schema.Attribute {
		return schema.StringAttribute{
			MarkdownDescription: desc,
			Optional:            true,
			Computed:            true,
			PlanModifiers:       keepString(stringplanmodifier.RequiresReplace()),
		}
	}
	// custom_view_id is the one anchor Linear never reports back, so it cannot be
	// Computed — the value Terraform planned is not one that comes back, and the
	// apply would fail on the mismatch.
	writeOnlyReplaceString := func(desc string) schema.Attribute {
		return schema.StringAttribute{
			MarkdownDescription: desc,
			Optional:            true,
			PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplaceIfConfigured()},
		}
	}
	notify := func(desc string) schema.Attribute {
		return schema.BoolAttribute{
			MarkdownDescription: desc, Optional: true, Computed: true, PlanModifiers: keepBool(),
		}
	}

	return schema.Schema{
		MarkdownDescription: "Manages which events a Linear integration posts — the notification matrix behind " +
			"an already-connected Slack or Microsoft Teams integration.\n\n" +
			"Connecting the integration itself is an OAuth flow and not something a provider can manage " +
			"declaratively; this resource configures what an existing connection does. Attach it to exactly one " +
			"of a team, project, initiative or custom view — all four are fixed at creation, since Linear's " +
			"update mutation takes only the toggles. You can omit the destination when managing existing settings.\n\n" +
			"**Destroy leaves settings and connections in Linear.** Disable unwanted notifications first, " +
			"or import the settings by UUID to resume managing them. General team, project and initiative settings are " +
			"adopted automatically when the destination matches exactly. Import existing custom view and team context settings before applying.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "UUID of the integrations settings.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"team_id":       replaceString("UUID of the team these settings belong to."),
			"project_id":    replaceString("UUID of the project these settings belong to."),
			"initiative_id": replaceString("UUID of the initiative these settings belong to."),
			"custom_view_id": writeOnlyReplaceString("UUID of the `linear_custom_view` these settings belong to. " +
				"**Write-only**: Linear does not report which view the settings belong to, so drift in this " +
				"attribute cannot be detected."),
			"context_view_type": schema.StringAttribute{
				MarkdownDescription: "Team view to configure. Requires `team_id`. Omit for general team settings. " +
					"One of `activeCycle`, `activeIssues`, `backlog`, `triage`, or `upcomingCycle`.",
				Optional: true, Computed: true, PlanModifiers: keepString(stringplanmodifier.RequiresReplace()),
				Validators: []validator.String{
					stringvalidator.OneOf("activeCycle", "activeIssues", "backlog", "triage", "upcomingCycle"),
				},
			},
			"slack_project_comment_created":    notify("Post a top-level project comment to Slack."),
			"slack_initiative_comment_created": notify("Post a top-level initiative comment to Slack."),
			"slack_issue_created": schema.BoolAttribute{
				MarkdownDescription: "**Write-only** legacy alias for `slack_issue_added_to_view`. Linear now reports issues entering a team or view.",
				Optional:            true,
				DeprecationMessage:  "Use slack_issue_added_to_view. During migration both names may be set to the same value.",
			},
			"slack_issue_new_comment":        notify("Post to Slack when an issue gets a comment."),
			"slack_issue_added_to_triage":    notify("Post to Slack when an issue lands in triage."),
			"slack_issue_added_to_view":      notify("Post to Slack when an issue enters the attached view."),
			"slack_issue_status_changed_all": notify("Post to Slack on every issue status change."),
			"slack_issue_status_changed_done": notify("Post to Slack when an issue is completed. Redundant when " +
				"`slack_issue_status_changed_all` is on."),
			"slack_issue_sla_breached":  notify("Post to Slack when an issue breaches its SLA."),
			"slack_issue_sla_high_risk": notify("Post to Slack when an issue is at risk of breaching its SLA."),

			"slack_project_update_created":              notify("Post to Slack when a project update is written."),
			"slack_project_update_created_to_team":      notify("Post project updates to the team's Slack channel."),
			"slack_project_update_created_to_workspace": notify("Post project updates to the workspace Slack channel."),
			"slack_initiative_update_created":           notify("Post to Slack when an initiative update is written."),
			"microsoft_teams_project_update_created":    notify("Post to Microsoft Teams when a project update is written."),
		},
	}
}
