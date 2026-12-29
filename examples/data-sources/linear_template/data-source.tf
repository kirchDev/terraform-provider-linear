# Use data.linear_templates to find template UUIDs.
data "linear_template" "incident" {
  id = "a1b2c3d4-0000-0000-0000-000000000000"
}

output "incident_form" {
  value = data.linear_template.incident.has_form_fields
}

# Narrow a name search to one team and template type.
data "linear_template" "by_name" {
  name    = "Incident report"
  team_id = "a1b2c3d4-0000-4000-8000-000000000001"
  type    = "issue"
}
