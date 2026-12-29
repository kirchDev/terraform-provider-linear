package provider

import "github.com/hashicorp/terraform-plugin-framework/datasource"

var organizationInviteColumns = catalogColumns{
	{"id", "id", columnString | nonNullValue, "UUID of the workspace invitation."},
	{"email", "email", columnSensitive | nonNullValue, "Email address the invitation was sent to."},
	{"role", "role", columnString | nonNullValue, "Requested workspace role."},
	{"accepted_at", "acceptedAt", columnString, "Acceptance timestamp, when available."},
	{"expires_at", "expiresAt", columnString, "Expiry timestamp, when present."},
	{"external", "external", columnBool | nonNullValue, "Whether the invitation is external."},
	{"inviter_id", "inviter.id", columnString | nonNullParent | nonNullValue, "UUID of the user who sent the invitation."},
	{"invitee_id", "invitee.id", columnString | nonNullValue, "UUID of the invitee, when available."},
	{"created_at", "createdAt", columnString | nonNullValue, "Timestamp when the invitation was created."},
	{"archived_at", "archivedAt", columnString, "Archival timestamp, if any."},
}

// NewOrganizationInviteDataSource returns the linear_organization_invite data source.
func NewOrganizationInviteDataSource() datasource.DataSource {
	return catalog("organization_invite", "organizationInvite", byID, organizationInviteColumns,
		"Reads a Linear workspace invitation by UUID. Reading invitations sends no email. The email is sensitive and remains in state. Linear does not publish the invited team IDs.")
}

// NewOrganizationInvitesDataSource returns the linear_organization_invites data source.
func NewOrganizationInvitesDataSource() datasource.DataSource {
	return catalog("organization_invites", "organizationInvites", pageCollection, organizationInviteColumns,
		"Lists visible workspace invitations. Reading invitations sends no email. The email is sensitive and remains in state. Linear does not publish the invited team IDs.")
}
