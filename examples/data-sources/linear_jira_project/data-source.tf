data "linear_jira_project" "example" {
  id = "a1b2c3d4-0000-4000-8000-000000000001"
}

output "jira_synced_team" {
  value = data.linear_jira_project.example.team_id
}
