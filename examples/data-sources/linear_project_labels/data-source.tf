data "linear_project_labels" "example" {
  include_archived = false
}

output "project_labels_names" {
  value = [for entry in data.linear_project_labels.example.project_labels : entry.name]
}
