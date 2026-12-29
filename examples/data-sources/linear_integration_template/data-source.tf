data "linear_integration_template" "example" {
  id = "a1b2c3d4-0000-4000-8000-000000000001"
}

output "integration_template_id" {
  value = data.linear_integration_template.example.id
}
