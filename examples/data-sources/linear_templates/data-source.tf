data "linear_templates" "example" {}

output "templates_names" {
  value = [for entry in data.linear_templates.example.templates : entry.name]
}
