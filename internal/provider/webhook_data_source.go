package provider

import "github.com/hashicorp/terraform-plugin-framework/datasource"

var webhookColumns = catalogColumns{
	{"id", "id", columnString | nonNullValue, "UUID of the webhook."},
	{"label", "label", columnString, "Display label."},
	{"resource_types", "resourceTypes", columnStrings | nonNullValue, "Subscribed event streams."},
	{"enabled", "enabled", columnBool | nonNullValue, "Whether event delivery is enabled."},
	{"team_id", "team.id", columnString | nonNullValue, "UUID of the selected team, for a team webhook."},
	{"all_public_teams", "allPublicTeams", columnBool | nonNullValue, "Whether the webhook covers all public teams."},
	{"creator_id", "creator.id", columnString | nonNullValue, "UUID of the user who created the webhook."},
	{"archived_at", "archivedAt", columnString, "Archival timestamp, if any."},
}

// NewWebhookDataSource returns the linear_webhook data source.
func NewWebhookDataSource() datasource.DataSource {
	return catalog("webhook", "webhook", byID, webhookColumns,
		"Reads a Linear webhook by UUID. The signing secret and callback URL are excluded to avoid copying credentials into state.")
}

// NewWebhooksDataSource returns the linear_webhooks data source.
func NewWebhooksDataSource() datasource.DataSource {
	return catalog("webhooks", "webhooks", pageCollection, webhookColumns,
		"Lists visible webhooks. The signing secret and callback URL are excluded to avoid copying credentials into state.")
}
