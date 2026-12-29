resource "linear_team_pinned_resource" "guides" {
  team_id = linear_team.engineering.id

  document_id  = "a1b2c3d4-0000-4000-8000-000000000001"
  section_id   = linear_team_resource_section.guides.id
  show_as_card = false
  sort_order   = 10
}
