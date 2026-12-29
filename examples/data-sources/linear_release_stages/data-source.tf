data "linear_release_stages" "example" {
  include_archived = false
}

output "release_stages_names" {
  value = [for entry in data.linear_release_stages.example.release_stages : entry.name]
}
