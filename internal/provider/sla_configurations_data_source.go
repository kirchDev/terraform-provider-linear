package provider

import "github.com/hashicorp/terraform-plugin-framework/datasource"

var slaConfigurationsColumns = catalogColumns{
	{"id", "id", columnString | nonNullValue, "Identifier of the SLA rule."},
	{"name", "name", columnString | nonNullValue, "Name of the rule."},
	{"conditions_json", "conditions", columnJSON | nonNullValue, "Workflow conditions as a JSON object."},
	{"removes_sla", "removesSla", columnBool | nonNullValue, "Whether the rule removes an SLA."},
	{"sla", "sla", columnFloat, "Duration in milliseconds for calendar days or number of business days. Null for removal rules."},
	{"sla_type", "slaType", columnString, "How the duration is counted."},
	{"start_mode", "startMode", columnString, "When the SLA clock starts."},
}

// NewSLAConfigurationsDataSource returns the linear_sla_configurations data source.
func NewSLAConfigurationsDataSource() datasource.DataSource {
	return catalog("sla_configurations", "slaConfigurations", teamSLARules, slaConfigurationsColumns,
		"Lists enabled workspace, ancestor and team SLA rules that may apply, in rule order. Issue-specific conditions still need evaluation. Requires team settings access.")
}
