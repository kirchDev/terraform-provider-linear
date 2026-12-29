package provider

import "github.com/hashicorp/terraform-plugin-framework/datasource"

var projectStatusColumns = catalogColumns{
	{"id", "id", columnString | nonNullValue, "UUID of the project status."},
	{"name", "name", columnString | nonNullValue, "Name of the status."},
	{"description", "description", columnString, "Description of the status."},
	{"color", "color", columnString | nonNullValue, "Status color."},
	{"type", "type", columnString | nonNullValue, "Lifecycle category of the status."},
	{"indefinite", "indefinite", columnBool | nonNullValue, "Whether this status is indefinite."},
	{"position", "position", columnFloat | nonNullValue, "Position in the project status list."},
	{"archived_at", "archivedAt", columnString, "Archival timestamp, if any."},
}

// NewProjectStatusDataSource returns the linear_project_status data source.
func NewProjectStatusDataSource() datasource.DataSource {
	return catalog("project_status", "projectStatus", byID, projectStatusColumns,
		"Reads a Linear project status by UUID.")
}

// NewProjectStatusesDataSource returns the linear_project_statuses data source.
func NewProjectStatusesDataSource() datasource.DataSource {
	return catalog("project_statuses", "projectStatuses", pageCollection, projectStatusColumns,
		"Lists visible project statuses.")
}
