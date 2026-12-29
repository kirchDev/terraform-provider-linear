package provider

import "github.com/hashicorp/terraform-plugin-framework/datasource"

var projectLabelColumns = catalogColumns{
	{"id", "id", columnString | nonNullValue, "UUID of the project label."},
	{"name", "name", columnString | nonNullValue, "Name of the label."},
	{"description", "description", columnString, "Description of the label."},
	{"color", "color", columnString | nonNullValue, "Label color."},
	{"is_group", "isGroup", columnBool | nonNullValue, "Whether the label groups other labels."},
	{"group_type", "groupType", columnString, "Selection behavior of the label group."},
	{"parent_id", "parent.id", columnString | nonNullValue, "UUID of the parent label group."},
	{"retired_by_id", "retiredBy.id", columnString | nonNullValue, "UUID of the user who retired the label, when present."},
	{"team_id", "team.id", columnString | nonNullValue, "UUID of the owning team."},
	{"inherited_from_id", "inheritedFrom.id", columnString | nonNullValue, "UUID of the source label, if inherited."},
	{"archived_at", "archivedAt", columnString, "Archival timestamp, if any."},
}

// NewProjectLabelDataSource returns the linear_project_label data source.
func NewProjectLabelDataSource() datasource.DataSource {
	return catalog("project_label", "projectLabel", byID, projectLabelColumns,
		"Reads a Linear project label by UUID. Linear reports who retired a label but does not publish its retirement timestamp.")
}

// NewProjectLabelsDataSource returns the linear_project_labels data source.
func NewProjectLabelsDataSource() datasource.DataSource {
	return catalog("project_labels", "projectLabels", pageCollection, projectLabelColumns,
		"Lists visible project labels. Linear reports who retired a label but does not publish its retirement timestamp.")
}
