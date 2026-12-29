data "linear_project_label" "example" {
  id = "a1b2c3d4-0000-4000-8000-000000000001"
}

output "project_label_name" {
  value = data.linear_project_label.example.name
}
