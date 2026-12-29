package provider

import "github.com/hashicorp/terraform-plugin-framework/datasource"

// NewEntityExternalLinkDataSource returns the linear_entity_external_link data source.
func NewEntityExternalLinkDataSource() datasource.DataSource {
	return catalog("entity_external_link", "entityExternalLink", byID, catalogColumns{
		{"id", "id", columnString | nonNullValue, "UUID of the external link."},
		{"label", "label", columnString | nonNullValue, "Display label of the link."},
		{"url", "url", columnSensitive | nonNullValue, "Link destination. Marked sensitive because URLs can contain query parameters. The URL is still stored in state."},
		{"project_id", "project.id", columnString | nonNullValue, "UUID of the parent project, if available."},
		{"initiative_id", "initiative.id", columnString | nonNullValue, "UUID of the parent initiative, if available."},
		{"sort_order", "sortOrder", columnFloat | nonNullValue, "Position among the parent’s links and documents."},
		{"archived_at", "archivedAt", columnString, "Archival timestamp, if any."},
	}, "Reads an existing external link by UUID, for example to identify the target of a team or workspace Home pin. The link content remains managed in Linear.")
}
