data "linear_team_memberships" "example" {
  include_archived = false
}

output "team_memberships_ids" {
  value = [for entry in data.linear_team_memberships.example.team_memberships : entry.id]
}
