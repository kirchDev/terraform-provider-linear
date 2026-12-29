package provider

import "github.com/hashicorp/terraform-plugin-framework/datasource"

var templatesColumns = catalogColumns{
	{"id", "id", columnString | nonNullValue, "UUID of the template."},
	{"name", "name", columnString | nonNullValue, "Template name."},
	{"description", "description", columnString, "Template description."},
	{"type", "type", columnString | nonNullValue, "Entity type this template creates."},
	{"team_id", "team.id", columnString | nonNullValue, "UUID of the owning team, if any."},
	{"pipeline_id", "pipeline.id", columnString | nonNullValue, "UUID of the linked release pipeline."},
	{"inherited_from_id", "inheritedFrom.id", columnString | nonNullValue, "UUID of the source template, if inherited."},
	{"has_form_fields", "hasFormFields", columnBool | nonNullValue, "Whether this template includes form fields."},
	{"sort_order", "sortOrder", columnFloat | nonNullValue, "Position in the template list."},
	{"archived_at", "archivedAt", columnString, "Timestamp when the template was archived, if applicable."},
}

// NewTemplatesDataSource returns the linear_templates data source.
func NewTemplatesDataSource() datasource.DataSource {
	return catalog("templates", "templates", arrayCollection, templatesColumns,
		"Lists all accessible team and workspace templates including archived templates. Use `linear_template` with an ID to read its template body.")
}

// NewTemplatesForIntegrationDataSource returns the linear_templates_for_integration data source.
func NewTemplatesForIntegrationDataSource() datasource.DataSource {
	return catalog("templates_for_integration", "templatesForIntegration", integrationTemplates, templatesColumns,
		"Lists templates enabled for an integration service. Unsupported services return an empty list. Use `linear_integration_templates` to find the binding UUID needed for import.")
}
