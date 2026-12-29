data "linear_initiative_labels" "example" {
  include_archived = false
}

output "initiative_labels_names" {
  value = [for entry in data.linear_initiative_labels.example.initiative_labels : entry.name]
}
