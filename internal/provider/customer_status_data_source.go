package provider

import "github.com/hashicorp/terraform-plugin-framework/datasource"

var customerStatusColumns = catalogColumns{
	{"id", "id", columnString | nonNullValue, "UUID of the customer status."},
	{"name", "name", columnString | nonNullValue, "Name of the status."},
	{"display_name", "displayName", columnString | nonNullValue, "Status label displayed in Linear."},
	{"description", "description", columnString, "Description of the status."},
	{"color", "color", columnString | nonNullValue, "Status color."},
	{"position", "position", columnFloat | nonNullValue, "Position in the customer status list."},
	{"archived_at", "archivedAt", columnString, "Archival timestamp, if any."},
}

// NewCustomerStatusDataSource returns the linear_customer_status data source.
func NewCustomerStatusDataSource() datasource.DataSource {
	return catalog("customer_status", "customerStatus", byID, customerStatusColumns,
		"Reads a Linear customer status by UUID. Requires access to Linear Customers.")
}

// NewCustomerStatusesDataSource returns the linear_customer_statuses data source.
func NewCustomerStatusesDataSource() datasource.DataSource {
	return catalog("customer_statuses", "customerStatuses", pageCollection, customerStatusColumns,
		"Lists visible customer statuses. Requires access to Linear Customers.")
}
