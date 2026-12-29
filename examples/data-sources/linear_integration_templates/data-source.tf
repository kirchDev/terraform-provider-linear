data "linear_integration_templates" "example" {
  include_archived = false
}

output "integration_templates_ids" {
  value = [for entry in data.linear_integration_templates.example.integration_templates : entry.id]
}
