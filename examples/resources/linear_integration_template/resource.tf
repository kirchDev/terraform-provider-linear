resource "linear_integration_template" "support" {
  integration_id = "a1b2c3d4-0000-4000-8000-000000000001"
  template_id    = linear_template.incident.id

  # For Slack Asks, set foreign_entity_id to a connected intake channel ID.
  # Linking a template to Slack Asks enables triage on its team.
}
