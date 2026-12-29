package provider

import "github.com/hashicorp/terraform-plugin-framework/datasource"

var timeScheduleColumns = catalogColumns{
	{"id", "id", columnString | nonNullValue, "UUID of the time schedule."},
	{"name", "name", columnString | nonNullValue, "Name of the schedule."},
	{"external_id", "externalId", columnString, "Identifier in the upstream scheduling system."},
	{"integration_id", "integration.id", columnString | nonNullValue, "UUID of the supplying integration."},
	{"organization_id", "organization.id", columnString | nonNullParent | nonNullValue, "UUID of the workspace."},
	{"updated_at", "updatedAt", columnString | nonNullValue, "Last update timestamp."},
	{"archived_at", "archivedAt", columnString, "Archival timestamp, if any."},
}

// NewTimeScheduleDataSource returns the linear_time_schedule data source.
func NewTimeScheduleDataSource() datasource.DataSource {
	return catalog("time_schedule", "timeSchedule", byID, timeScheduleColumns,
		"Reads a Linear time schedule by UUID. Use the schedule UUID to configure a triage responsibility. Shift entries and personal email addresses are omitted.")
}

// NewTimeSchedulesDataSource returns the linear_time_schedules data source.
func NewTimeSchedulesDataSource() datasource.DataSource {
	return catalog("time_schedules", "timeSchedules", pageCollection, timeScheduleColumns,
		"Lists visible time schedules. Use the schedule UUID to configure a triage responsibility. Shift entries and personal email addresses are omitted.")
}
