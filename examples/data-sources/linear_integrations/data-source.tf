data "linear_integrations" "example" {
  include_archived = false
}

output "integrations_services" {
  value = [for entry in data.linear_integrations.example.integrations : entry.service]
}
