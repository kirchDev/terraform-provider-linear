data "linear_project_statuses" "example" {
  include_archived = false
}

output "project_statuses_names" {
  value = [for entry in data.linear_project_statuses.example.project_statuses : entry.name]
}
