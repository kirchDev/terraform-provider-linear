data "linear_organization_quotas" "example" {}

output "organization_quotas_names" {
  value = [for entry in data.linear_organization_quotas.example.organization_quotas : entry.name]
}
