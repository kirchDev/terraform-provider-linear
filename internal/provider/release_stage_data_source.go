package provider

import "github.com/hashicorp/terraform-plugin-framework/datasource"

var releaseStageColumns = catalogColumns{
	{"id", "id", columnString | nonNullValue, "UUID of the release stage."},
	{"name", "name", columnString | nonNullValue, "Name of the stage."},
	{"pipeline_id", "pipeline.id", columnString | nonNullParent | nonNullValue, "UUID of the containing pipeline."},
	{"type", "type", columnString | nonNullValue, "Stage category."},
	{"color", "color", columnString | nonNullValue, "Stage color."},
	{"position", "position", columnFloat | nonNullValue, "Position within the pipeline."},
	{"frozen", "frozen", columnBool | nonNullValue, "Whether releases in this stage are frozen."},
	{"archived_at", "archivedAt", columnString, "Archival timestamp, if any."},
}

// NewReleaseStageDataSource returns the linear_release_stage data source.
func NewReleaseStageDataSource() datasource.DataSource {
	return catalog("release_stage", "releaseStage", byID, releaseStageColumns,
		"Reads a Linear release stage by UUID.")
}

// NewReleaseStagesDataSource returns the linear_release_stages data source.
func NewReleaseStagesDataSource() datasource.DataSource {
	return catalog("release_stages", "releaseStages", pageCollection, releaseStageColumns,
		"Lists visible release stages.")
}
