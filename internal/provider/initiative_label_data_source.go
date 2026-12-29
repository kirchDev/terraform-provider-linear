package provider

import "github.com/hashicorp/terraform-plugin-framework/datasource"

var initiativeLabelColumns = catalogColumns{
	{"id", "id", columnString | nonNullValue, "UUID of the initiative label."},
	{"name", "name", columnString | nonNullValue, "Name of the label."},
	{"description", "description", columnString, "Description of the label."},
	{"color", "color", columnString | nonNullValue, "Label color."},
	{"is_group", "isGroup", columnBool | nonNullValue, "Whether the label groups other labels."},
	{"group_type", "groupType", columnString, "Selection behavior of the label group."},
	{"parent_id", "parent.id", columnString | nonNullValue, "UUID of the parent label group."},
	{"retired_by_id", "retiredBy.id", columnString | nonNullValue, "UUID of the user who retired the label, when present."},
	{"archived_at", "archivedAt", columnString, "Archival timestamp, if any."},
}

// NewInitiativeLabelDataSource returns the linear_initiative_label data source.
func NewInitiativeLabelDataSource() datasource.DataSource {
	return catalog("initiative_label", "initiativeLabel", byID, initiativeLabelColumns,
		"Reads a Linear initiative label by UUID. Linear reports who retired a label but does not publish its retirement timestamp.")
}

// NewInitiativeLabelsDataSource returns the linear_initiative_labels data source.
func NewInitiativeLabelsDataSource() datasource.DataSource {
	return catalog("initiative_labels", "initiativeLabels", pageCollection, initiativeLabelColumns,
		"Lists visible initiative labels. Linear reports who retired a label but does not publish its retirement timestamp.")
}
