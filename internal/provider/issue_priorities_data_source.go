package provider

import "github.com/hashicorp/terraform-plugin-framework/datasource"

var issuePrioritiesColumns = catalogColumns{
	{"priority", "priority", columnInt | nonNullValue, "Numeric priority value."},
	{"label", "label", columnString | nonNullValue, "Priority label used in Linear."},
}

// NewIssuePrioritiesDataSource returns the linear_issue_priorities data source.
func NewIssuePrioritiesDataSource() datasource.DataSource {
	return catalog("issue_priorities", "issuePriorityValues", arrayCollection, issuePrioritiesColumns,
		"Lists Linear’s issue priority numbers and corresponding labels without reading any issues.")
}
