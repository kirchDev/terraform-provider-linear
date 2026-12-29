data "linear_agent_skill" "example" {
  id = "a1b2c3d4-0000-4000-8000-000000000001"
}

output "agent_skill_title" {
  value = data.linear_agent_skill.example.title
}
