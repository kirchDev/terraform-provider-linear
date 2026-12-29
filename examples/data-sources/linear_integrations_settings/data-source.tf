data "linear_integrations_settings" "example" {
  id = "a1b2c3d4-0000-4000-8000-000000000001"
}

output "integrations_settings_id" {
  value = data.linear_integrations_settings.example.id
}
