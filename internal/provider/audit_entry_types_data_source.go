package provider

import "github.com/hashicorp/terraform-plugin-framework/datasource"

var auditEntryTypesColumns = catalogColumns{
	{"type", "type", columnString | nonNullValue, "Audit action identifier."},
	{"description", "description", columnString | nonNullValue, "Description of the action."},
}

// NewAuditEntryTypesDataSource returns the linear_audit_entry_types data source.
func NewAuditEntryTypesDataSource() datasource.DataSource {
	return catalog("audit_entry_types", "auditEntryTypes", arrayCollection, auditEntryTypesColumns,
		"Lists supported audit action identifiers. Requires permission to view the workspace audit log. No audit events are read.")
}
