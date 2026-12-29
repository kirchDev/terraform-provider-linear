data "linear_jira_projects" "example" {
  include_archived = false
}

output "jira_default_mappings" {
  value = [
    for mapping in data.linear_jira_projects.example.jira_projects : mapping.id
    if mapping.is_default
  ]
}
