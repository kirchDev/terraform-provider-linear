data "linear_agent_skills" "example" {
  include_archived = false
}

output "agent_skills_titles" {
  value = [for entry in data.linear_agent_skills.example.agent_skills : entry.title]
}
