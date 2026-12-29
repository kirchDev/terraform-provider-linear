data "linear_emojis" "example" {
  include_archived = false
}

output "emojis_names" {
  value = [for entry in data.linear_emojis.example.emojis : entry.name]
}
