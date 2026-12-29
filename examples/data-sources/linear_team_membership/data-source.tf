data "linear_team_membership" "example" {
  id = "a1b2c3d4-0000-4000-8000-000000000001"
}

output "team_membership_id" {
  value = data.linear_team_membership.example.id
}
