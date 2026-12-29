resource "linear_workflow_state" "in_review" {
  team_id  = linear_team.engineering.id
  name     = "In Review"
  color    = "#0f7488"
  type     = "started"
  position = 2
}

# Import this existing state before applying. Linear reserves duplicate and
# triage for its own statuses and cannot create replacements of these types.
resource "linear_workflow_state" "duplicate" {
  team_id = linear_team.engineering.id
  name    = "Duplicate"
  color   = "#95a2b3"
  type    = "duplicate"
}
