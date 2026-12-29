# Adopt the workspace selected by the API key. Destroy leaves it in place.
resource "linear_workspace_settings" "this" {
  name                          = "kirchDev"
  suggested_branch_name_enabled = true
  pull_request_issue_mode       = "suggest"
  fiscal_year_start_month       = 0
  roadmap_enabled               = true

  # Review existing permission settings before applying this policy.
  security_settings_json = jsonencode({
    invitationsRole        = "user"
    teamCreationRole       = "admin"
    labelManagementRole    = "user"
    templateManagementRole = "user"
    personalApiKeysRole    = "admin"
  })
}
