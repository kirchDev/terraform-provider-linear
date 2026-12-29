data "linear_triage_responsibilities" "example" {
  include_archived = false
}

output "triage_responsibilities_actions" {
  value = [for entry in data.linear_triage_responsibilities.example.triage_responsibilities : entry.action]
}
