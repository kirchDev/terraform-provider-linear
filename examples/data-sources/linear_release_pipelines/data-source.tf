data "linear_release_pipelines" "example" {
  include_archived = false
}

output "release_pipelines_names" {
  value = [for entry in data.linear_release_pipelines.example.release_pipelines : entry.name]
}
