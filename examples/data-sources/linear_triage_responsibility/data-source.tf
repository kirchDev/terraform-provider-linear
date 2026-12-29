data "linear_triage_responsibility" "example" {
  id = "a1b2c3d4-0000-4000-8000-000000000001"
}

output "triage_responsibility_action" {
  value = data.linear_triage_responsibility.example.action
}
