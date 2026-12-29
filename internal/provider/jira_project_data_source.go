package provider

import "github.com/hashicorp/terraform-plugin-framework/datasource"

// The integration mapping has its own Linear UUID. A Jira key can change,
// and the external ID identifies a project only within the linked Jira site.
var jiraProjectColumns = catalogColumns{
	{"id", "id", columnString | nonNullValue, "Linear UUID of the Jira mapping."},
	{"external_id", "externalId", columnString | nonNullValue, "Jira project ID, unique within the connected site."},
	{"integration_id", "integration.id", columnString | nonNullParent | nonNullValue, "UUID of the Jira integration for the site."},
	{"key", "key", columnString | nonNullValue, "Current project key in Jira."},
	{"name", "name", columnString | nonNullValue, "Current project name in Jira."},
	{"team_id", "team.id", columnString | nonNullValue, "UUID of the Linear team synced with this project, if any."},
	{"linear_team_id", "linearTeam.id", columnString | nonNullValue, "UUID of the synced team or latest import destination when visible."},
	{"is_default", "isDefault", columnBool | nonNullValue, "Whether the team sends new issues to this project by default."},
	{"sync_direction", "syncDirection", columnString, "Direction of the sync, when configured."},
	{"sync_status", "syncStatus", columnString | nonNullValue, "Current state of the Jira sync."},
	{"sync_enabled_at", "syncEnabledAt", columnString, "When sync most recently started."},
	{"import_status", "importStatus", columnString | nonNullValue, "State of the latest Jira import."},
	{"archived_at", "archivedAt", columnString, "Time of archival, if applicable."},
}

// NewJiraProjectDataSource returns the linear_jira_project data source.
func NewJiraProjectDataSource() datasource.DataSource {
	return catalog("jira_project", "jiraProject", byID, jiraProjectColumns,
		"Reads a Jira integration mapping by Linear UUID, including archived records. Use `linear_jira_projects` to find the UUID for a connected site and Jira project ID.")
}

// NewJiraProjectsDataSource returns the linear_jira_projects data source.
func NewJiraProjectsDataSource() datasource.DataSource {
	return catalog("jira_projects", "jiraProjects", pageCollection, jiraProjectColumns,
		"Lists Jira mappings for teams you can administer and imports you can access. An import destination can be visible even when the project does not sync. This lookup never starts a migration or changes the connection.")
}
