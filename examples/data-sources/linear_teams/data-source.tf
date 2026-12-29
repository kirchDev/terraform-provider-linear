data "linear_teams" "all" {
  include_archived = true
}

output "team_keys" {
  value = [for team in data.linear_teams.all.teams : team.key]
}
