resource "linear_team_resource_section" "guides" {
  team_id = linear_team.engineering.id

  title      = "Getting started"
  sort_order = 10
}
