package provider

import "github.com/hashicorp/terraform-plugin-framework/datasource"

var emojiColumns = catalogColumns{
	{"id", "id", columnString | nonNullValue, "UUID of the custom emoji."},
	{"name", "name", columnString | nonNullValue, "Emoji shortcode."},
	{"source", "source", columnString | nonNullValue, "Origin of the emoji."},
	{"url", "url", columnString | nonNullValue, "Location of the emoji image."},
	{"creator_id", "creator.id", columnString | nonNullValue, "UUID of the creator."},
	{"archived_at", "archivedAt", columnString, "Archival timestamp, if any."},
}

// NewEmojiDataSource returns the linear_emoji data source.
func NewEmojiDataSource() datasource.DataSource {
	return catalog("emoji", "emoji", byID, emojiColumns,
		"Reads a Linear custom emoji by UUID.")
}

// NewEmojisDataSource returns the linear_emojis data source.
func NewEmojisDataSource() datasource.DataSource {
	return catalog("emojis", "emojis", pageCollection, emojiColumns,
		"Lists visible emojis.")
}
