package provider

import "github.com/hashicorp/terraform-plugin-framework/datasource"

var teamMembershipColumns = catalogColumns{
	{"id", "id", columnString | nonNullValue, "UUID of the team membership."},
	{"team_id", "team.id", columnString | nonNullParent | nonNullValue, "Team UUID."},
	{"user_id", "user.id", columnString | nonNullParent | nonNullValue, "Member UUID."},
	{"owner", "owner", columnBool | nonNullValue, "Whether the member is a team owner."},
	{"sort_order", "sortOrder", columnFloat | nonNullValue, "Sort position of the team membership."},
	{"archived_at", "archivedAt", columnString, "Archival timestamp, if any."},
}

// NewTeamMembershipDataSource returns the linear_team_membership data source.
func NewTeamMembershipDataSource() datasource.DataSource {
	return catalog("team_membership", "teamMembership", byID, teamMembershipColumns,
		"Reads a Linear team membership by UUID. Ownership is a team permission and is independent of workspace roles.")
}

// NewTeamMembershipsDataSource returns the linear_team_memberships data source.
func NewTeamMembershipsDataSource() datasource.DataSource {
	return catalog("team_memberships", "teamMemberships", pageCollection, teamMembershipColumns,
		"Lists visible team memberships. Ownership is a team permission and is independent of workspace roles.")
}
