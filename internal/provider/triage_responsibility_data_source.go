package provider

import "github.com/hashicorp/terraform-plugin-framework/datasource"

var triageResponsibilityColumns = catalogColumns{
	{"id", "id", columnString | nonNullValue, "UUID of the triage responsibility."},
	{"team_id", "team.id", columnString | nonNullParent | nonNullValue, "UUID of the responsible team."},
	{"action", "action", columnString | nonNullValue, "Action taken for incoming issues."},
	{"time_schedule_id", "timeSchedule.id", columnString | nonNullValue, "UUID of the linked on-call schedule."},
	{"manual_user_ids", "manualSelection.userIds", columnStrings | nonNullValue, "Manually selected user UUIDs, if applicable."},
	{"current_user_id", "currentUser.id", columnString | nonNullValue, "UUID of the current responder."},
	{"archived_at", "archivedAt", columnString, "Archival timestamp, if any."},
}

// NewTriageResponsibilityDataSource returns the linear_triage_responsibility data source.
func NewTriageResponsibilityDataSource() datasource.DataSource {
	return catalog("triage_responsibility", "triageResponsibility", byID, triageResponsibilityColumns,
		"Reads a Linear triage responsibility by UUID.")
}

// NewTriageResponsibilitiesDataSource returns the linear_triage_responsibilities data source.
func NewTriageResponsibilitiesDataSource() datasource.DataSource {
	return catalog("triage_responsibilities", "triageResponsibilities", pageCollection, triageResponsibilityColumns,
		"Lists visible triage responsibilities.")
}
