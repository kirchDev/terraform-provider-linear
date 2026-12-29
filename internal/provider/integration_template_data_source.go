package provider

import "github.com/hashicorp/terraform-plugin-framework/datasource"

var integrationTemplateColumns = catalogColumns{
	{"id", "id", columnString | nonNullValue, "UUID of the integration template assignment."},
	{"integration_id", "integration.id", columnString | nonNullParent | nonNullValue, "UUID of the existing integration."},
	{"template_id", "template.id", columnString | nonNullParent | nonNullValue, "UUID of the assigned template."},
	{"foreign_entity_id", "foreignEntityId", columnString, "External destination identifier, where applicable."},
	{"archived_at", "archivedAt", columnString, "Archival timestamp, if any."},
}

// NewIntegrationTemplateDataSource returns the linear_integration_template data source.
func NewIntegrationTemplateDataSource() datasource.DataSource {
	return catalog("integration_template", "integrationTemplate", byID, integrationTemplateColumns,
		"Reads a Linear integration template assignment by UUID. The assignment ID is the import ID for `linear_integration_template`.")
}

// NewIntegrationTemplatesDataSource returns the linear_integration_templates data source.
func NewIntegrationTemplatesDataSource() datasource.DataSource {
	return catalog("integration_templates", "integrationTemplates", pageCollection, integrationTemplateColumns,
		"Lists visible integration template assignments. The assignment ID is the import ID for `linear_integration_template`.")
}
