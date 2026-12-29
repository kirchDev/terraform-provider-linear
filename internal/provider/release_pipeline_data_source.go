package provider

import "github.com/hashicorp/terraform-plugin-framework/datasource"

var releasePipelineColumns = catalogColumns{
	{"id", "id", columnString | nonNullValue, "UUID of the release pipeline."},
	{"name", "name", columnString | nonNullValue, "Name of the pipeline."},
	{"slug_id", "slugId", columnString | nonNullValue, "Pipeline URL slug."},
	{"type", "type", columnString | nonNullValue, "Release pipeline type."},
	{"is_production", "isProduction", columnBool | nonNullValue, "Whether this is a production pipeline."},
	{"include_path_patterns", "includePathPatterns", columnStrings | nonNullValue, "Repository paths this pipeline tracks."},
	{"rollover_issues_on_completion", "rolloverIssuesOnCompletion", columnBool | nonNullValue, "Whether unfinished issues roll over on completion."},
	{"auto_generate_release_notes_on_completion", "autoGenerateReleaseNotesOnCompletion", columnBool | nonNullValue, "Whether completion generates release notes."},
	{"release_note_template_id", "releaseNoteTemplate.id", columnString | nonNullValue, "UUID of the release note template."},
	{"url", "url", columnString | nonNullValue, "Linear URL of the pipeline."},
	{"archived_at", "archivedAt", columnString, "Archival timestamp, if any."},
}

// NewReleasePipelineDataSource returns the linear_release_pipeline data source.
func NewReleasePipelineDataSource() datasource.DataSource {
	return catalog("release_pipeline", "releasePipeline", byID, releasePipelineColumns,
		"Reads a Linear release pipeline by UUID.")
}

// NewReleasePipelinesDataSource returns the linear_release_pipelines data source.
func NewReleasePipelinesDataSource() datasource.DataSource {
	return catalog("release_pipelines", "releasePipelines", pageCollection, releasePipelineColumns,
		"Lists visible release pipelines.")
}
