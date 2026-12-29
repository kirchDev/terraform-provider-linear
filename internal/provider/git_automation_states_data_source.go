package provider

import "github.com/hashicorp/terraform-plugin-framework/datasource"

var gitAutomationStatesColumns = catalogColumns{
	{"id", "id", columnString | nonNullValue, "UUID of the automation rule."},
	{"event", "event", columnString | nonNullValue, "Git event that triggers the rule."},
	{"workflow_state_id", "state.id", columnString | nonNullValue, "UUID of the destination workflow state."},
	{"target_branch_id", "targetBranch.id", columnString | nonNullValue, "UUID of the target branch, if limited by branch."},
	{"branch_pattern", "targetBranch.branchPattern", columnString | nonNullValue, "Pattern on the referenced target branch."},
	{"is_regex", "targetBranch.isRegex", columnBool | nonNullValue, "Whether the branch pattern is a regular expression."},
	{"archived_at", "archivedAt", columnString, "Archival timestamp, if any."},
}

// NewGitAutomationStatesDataSource returns the linear_git_automation_states data source.
func NewGitAutomationStatesDataSource() datasource.DataSource {
	return catalog("git_automation_states", "gitAutomationStates", teamGitRules, gitAutomationStatesColumns,
		"Lists a team's Git automation rules and referenced target branches. A branch without a rule is not exposed here.")
}
