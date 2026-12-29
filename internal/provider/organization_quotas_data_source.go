package provider

import "github.com/hashicorp/terraform-plugin-framework/datasource"

var organizationQuotasColumns = catalogColumns{
	{"id", "id", columnString | nonNullValue, "UUID of the quota."},
	{"key", "key", columnString | nonNullValue, "Machine-readable quota key."},
	{"name", "name", columnString | nonNullValue, "Quota name."},
	{"description", "description", columnString | nonNullValue, "Description of the limited resource."},
	{"limit", "limit", columnFloat | nonNullValue, "Maximum allowed quantity."},
	{"scope", "scope", columnString | nonNullValue, "Whether the limit applies by initiative, project, team or workspace."},
}

// NewOrganizationQuotasDataSource returns the linear_organization_quotas data source.
func NewOrganizationQuotasDataSource() datasource.DataSource {
	return catalog("organization_quotas", "quotas", pageQuotas, organizationQuotasColumns,
		"Lists public resource quotas for the authenticated workspace. These limits are distinct from subscription and API rate limits.")
}
