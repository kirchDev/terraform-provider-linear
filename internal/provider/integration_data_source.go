package provider

import "github.com/hashicorp/terraform-plugin-framework/datasource"

var integrationColumns = catalogColumns{
	{"id", "id", columnString | nonNullValue, "UUID of the integration."},
	{"service", "service", columnString | nonNullValue, "Connected integration service."},
	{"team_id", "team.id", columnString | nonNullValue, "UUID of the associated team, if any."},
	{"organization_id", "organization.id", columnString | nonNullParent | nonNullValue, "UUID of the workspace that owns the connection."},
	{"creator_id", "creator.id", columnString | nonNullParent | nonNullValue, "UUID of the user who connected the service."},
	{"archived_at", "archivedAt", columnString, "Archival timestamp, if any."},
}

// NewIntegrationDataSource returns the linear_integration data source.
func NewIntegrationDataSource() datasource.DataSource {
	return catalog("integration", "integration", byID, integrationColumns,
		"Reads a Linear integration by UUID. More than one connection may use the same service. No OAuth credentials are requested.")
}

// NewIntegrationsDataSource returns the linear_integrations data source.
func NewIntegrationsDataSource() datasource.DataSource {
	return catalog("integrations", "integrations", pageCollection, integrationColumns,
		"Lists visible integrations. More than one connection may use the same service. No OAuth credentials are requested.")
}

// NewArchivedIntegrationsDataSource returns the linear_archived_integrations data source.
func NewArchivedIntegrationsDataSource() datasource.DataSource {
	return catalog("archived_integrations", "archivedIntegrations", arrayCollection, catalogColumns{
		{"id", "id", columnString | nonNullValue, "UUID of the archived integration."},
		{"service", "service", columnString | nonNullValue, "Integration service type."},
		{"archived_at", "archivedAt", columnString | nonNullValue, "Time of archival."},
		{"code_access", "codeAccess", columnBool, "Whether this connection had full code access."},
		{"external_organization_id", "externalOrgId", columnString, "Connected GitHub organization ID."},
		{"organization_login", "orgLogin", columnString, "GitHub organization login."},
	}, "Lists GitHub connections archived within the last 30 days, newest first. Linear omits connections dismissed from the reconnect list.")
}
