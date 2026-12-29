package provider

import "github.com/hashicorp/terraform-plugin-framework/datasource"

var applicationInfoColumns = catalogColumns{
	{"id", "id", columnString | nonNullValue, "Application UUID."},
	{"client_id", "clientId", columnString | nonNullValue, "Public OAuth client ID."},
	{"name", "name", columnString | nonNullValue, "Name of the application."},
	{"description", "description", columnString, "Application description."},
	{"developer", "developer", columnString | nonNullValue, "Application developer."},
	{"developer_url", "developerUrl", columnString | nonNullValue, "Website of the developer."},
	{"image_url", "imageUrl", columnString, "Application branding image."},
}

// NewApplicationInfoDataSource returns the linear_application_info data source.
func NewApplicationInfoDataSource() datasource.DataSource {
	return catalog("application_info", "applicationInfo", byClientID, applicationInfoColumns,
		"Looks up an OAuth application's public metadata by client ID. Private applications are visible only to their owning workspace. This lookup neither installs nor authorizes the application.")
}
