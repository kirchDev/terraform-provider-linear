data "linear_team_home" "example" {
  team_id = "a1b2c3d4-0000-4000-8000-000000000001"
}

output "default_section_id" {
  value = one([for section in data.linear_team_home.example.sections : section.id if section.is_default])
}
