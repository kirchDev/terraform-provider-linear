package provider

import "github.com/hashicorp/terraform-plugin-framework/datasource"

var emailIntakeAddressColumns = catalogColumns{
	{"id", "id", columnString | nonNullValue, "UUID of the email intake address."},
	{"address", "address", columnSensitive | nonNullValue, "Linear routing identifier."},
	{"email_address", "emailAddress", columnSensitive | nonNullValue, "Full intake email address."},
	{"enabled", "enabled", columnBool | nonNullValue, "Whether the intake accepts requests."},
	{"type", "type", columnString | nonNullValue, "Kind of intake destination."},
	{"team_id", "team.id", columnString | nonNullValue, "UUID of the destination team."},
	{"template_id", "template.id", columnString | nonNullValue, "UUID of the destination template."},
	{"customer_requests_enabled", "customerRequestsEnabled", columnBool | nonNullValue, "Whether customer requests are created."},
	{"reopen_on_reply", "reopenOnReply", columnBool | nonNullValue, "Whether replies reopen issues."},
	{"replies_enabled", "repliesEnabled", columnBool | nonNullValue, "Whether replies are enabled."},
	{"issue_created_auto_reply_enabled", "issueCreatedAutoReplyEnabled", columnBool | nonNullValue, "Whether creation triggers an automatic reply."},
	{"issue_canceled_auto_reply_enabled", "issueCanceledAutoReplyEnabled", columnBool | nonNullValue, "Whether cancellation triggers an automatic reply."},
	{"issue_completed_auto_reply_enabled", "issueCompletedAutoReplyEnabled", columnBool | nonNullValue, "Whether completion triggers an automatic reply."},
	{"use_user_names_in_replies", "useUserNamesInReplies", columnBool | nonNullValue, "Whether replies show user names."},
	{"archived_at", "archivedAt", columnString, "Archival timestamp, if any."},
}

// NewEmailIntakeAddressDataSource returns the linear_email_intake_address data source.
func NewEmailIntakeAddressDataSource() datasource.DataSource {
	return catalog("email_intake_address", "emailIntakeAddress", byID, emailIntakeAddressColumns,
		"Reads a Linear email intake address by UUID. Routing addresses are sensitive and remain in state. Protect access to the state backend.")
}

// NewEmailIntakeAddressesDataSource returns the linear_email_intake_addresses data source.
func NewEmailIntakeAddressesDataSource() datasource.DataSource {
	return catalog("email_intake_addresses", "emailIntakeAddresses", pageCollection, emailIntakeAddressColumns,
		"Lists visible email intake addresses. Routing addresses are sensitive and remain in state. Protect access to the state backend.")
}
