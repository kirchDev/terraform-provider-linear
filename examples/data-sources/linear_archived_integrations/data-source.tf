data "linear_archived_integrations" "example" {}

output "recently_archived_integrations" {
  value = [for connection in data.linear_archived_integrations.example.archived_integrations : connection.id]
}
