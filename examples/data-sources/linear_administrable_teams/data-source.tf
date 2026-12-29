data "linear_administrable_teams" "example" {}

output "administrable_team_keys" {
  value = [for team in data.linear_administrable_teams.example.administrable_teams : team.key]
}
