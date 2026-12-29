data "linear_entity_external_link" "example" {
  id = "a1b2c3d4-0000-4000-8000-000000000001"
}

output "home_link_label" {
  value = data.linear_entity_external_link.example.label
}
