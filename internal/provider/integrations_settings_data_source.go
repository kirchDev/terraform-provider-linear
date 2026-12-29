package provider

import "github.com/hashicorp/terraform-plugin-framework/datasource"

var integrationsSettingsColumns = catalogColumns{
	{"id", "id", columnString | nonNullValue, "UUID of these notification settings."},
	{"team_id", "team.id", columnString | nonNullValue, "Team destination UUID."},
	{"project_id", "project.id", columnString | nonNullValue, "Project destination UUID."},
	{"initiative_id", "initiative.id", columnString | nonNullValue, "Initiative destination UUID."},
	{"context_view_type", "contextViewType", columnString, "Team context view, when applicable."},
	{"slack_project_comment_created", "slackProjectCommentCreated", columnBool, "Slack top-level project comments."},
	{"slack_initiative_comment_created", "slackInitiativeCommentCreated", columnBool, "Slack top-level initiative comments."},
	{"slack_issue_new_comment", "slackIssueNewComment", columnBool, "Slack issue comments."},
	{"slack_issue_added_to_triage", "slackIssueAddedToTriage", columnBool, "Slack triage intake."},
	{"slack_issue_added_to_view", "slackIssueAddedToView", columnBool, "Slack issues entering a view."},
	{"slack_issue_status_changed_all", "slackIssueStatusChangedAll", columnBool, "Slack notifications for all status changes."},
	{"slack_issue_status_changed_done", "slackIssueStatusChangedDone", columnBool, "Slack notifications for completed or canceled issues."},
	{"slack_issue_sla_breached", "slackIssueSlaBreached", columnBool, "Slack SLA breaches."},
	{"slack_issue_sla_high_risk", "slackIssueSlaHighRisk", columnBool, "Slack high-risk SLAs."},
	{"slack_project_update_created", "slackProjectUpdateCreated", columnBool, "Slack project updates."},
	{"slack_project_update_created_to_team", "slackProjectUpdateCreatedToTeam", columnBool, "Project updates to Slack team channels."},
	{"slack_project_update_created_to_workspace", "slackProjectUpdateCreatedToWorkspace", columnBool, "Project updates to the workspace channel."},
	{"slack_initiative_update_created", "slackInitiativeUpdateCreated", columnBool, "Slack initiative updates."},
	{"microsoft_teams_project_update_created", "microsoftTeamsProjectUpdateCreated", columnBool, "Microsoft Teams project updates."},
	{"archived_at", "archivedAt", columnString, "Archival timestamp, if any."},
}

// NewIntegrationsSettingsDataSource returns the linear_integrations_settings data source.
func NewIntegrationsSettingsDataSource() datasource.DataSource {
	return catalog("integrations_settings", "integrationsSettings", byID, integrationsSettingsColumns,
		"Reads an existing integration notification matrix by UUID. The public response does not identify a custom view destination.")
}
