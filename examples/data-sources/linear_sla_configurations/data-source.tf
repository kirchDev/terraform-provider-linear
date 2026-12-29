data "linear_sla_configurations" "example" {
  team_id = "a1b2c3d4-0000-4000-8000-000000000002"
}

output "sla_configurations_names" {
  value = [for entry in data.linear_sla_configurations.example.sla_configurations : entry.name]
}
