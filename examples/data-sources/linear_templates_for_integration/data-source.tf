data "linear_templates_for_integration" "example" {
  integration_type = "slack"
}

output "enabled_template_names" {
  value = [for template in data.linear_templates_for_integration.example.templates_for_integration : template.name]
}
