package provider

import "github.com/hashicorp/terraform-plugin-framework/datasource"

var loopsColumns = catalogColumns{
	{"id", "id", columnString | nonNullValue, "UUID of the loop."},
	{"name", "name", columnString | nonNullValue, "Loop name."},
	{"slug_id", "slugId", columnString | nonNullValue, "URL slug of the loop."},
	{"description", "description", columnString, "Description of the automation."},
	{"type", "type", columnString | nonNullValue, "Workflow category."},
	{"enabled", "enabled", columnBool | nonNullValue, "Whether the automation is enabled."},
	{"trigger_type", "triggerType", columnString | nonNullValue, "Event category that starts the loop."},
	{"activation_mode", "activationMode", columnString, "Activation mode of the workflow."},
	{"team_id", "team.id", columnString | nonNullValue, "UUID of the owning team, if any."},
	{"owner_id", "owner.id", columnString | nonNullValue, "UUID of the owner, when available."},
	{"apply_to_sub_teams", "applyToSubTeams", columnBool | nonNullValue, "Whether the automation applies to sub-teams."},
	{"run_once", "runOnce", columnBool | nonNullValue, "Whether the automation runs only once."},
	{"edit_access", "editAccess", columnString, "Who may edit the loop."},
	{"archived_at", "archivedAt", columnString, "Archival timestamp, if any."},
}

// NewLoopsDataSource returns the linear_loops data source.
func NewLoopsDataSource() datasource.DataSource {
	return catalog("loops", "loops", pageLoops, loopsColumns,
		"Lists visible workspace and team automations, including disabled loops. Execution history and action payloads are omitted. Linear publishes no loop configuration mutations.")
}
