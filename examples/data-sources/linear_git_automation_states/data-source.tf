data "linear_git_automation_states" "example" {
  team_id          = "a1b2c3d4-0000-4000-8000-000000000002"
  include_archived = false
}

output "git_automation_states_events" {
  value = [for entry in data.linear_git_automation_states.example.git_automation_states : entry.event]
}
