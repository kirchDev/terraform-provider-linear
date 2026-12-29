package provider

import "github.com/hashicorp/terraform-plugin-framework/datasource"

var customerTierColumns = catalogColumns{
	{"id", "id", columnString | nonNullValue, "UUID of the customer tier."},
	{"name", "name", columnString | nonNullValue, "Name of the tier."},
	{"display_name", "displayName", columnString | nonNullValue, "Tier label displayed in Linear."},
	{"description", "description", columnString, "Description of the tier."},
	{"color", "color", columnString | nonNullValue, "Tier color."},
	{"position", "position", columnFloat | nonNullValue, "Position in the customer tier list."},
	{"archived_at", "archivedAt", columnString, "Archival timestamp, if any."},
}

// NewCustomerTierDataSource returns the linear_customer_tier data source.
func NewCustomerTierDataSource() datasource.DataSource {
	return catalog("customer_tier", "customerTier", byID, customerTierColumns,
		"Reads a Linear customer tier by UUID. Requires access to Linear Customers.")
}

// NewCustomerTiersDataSource returns the linear_customer_tiers data source.
func NewCustomerTiersDataSource() datasource.DataSource {
	return catalog("customer_tiers", "customerTiers", pageCollection, customerTierColumns,
		"Lists visible customer tiers. Requires access to Linear Customers.")
}
