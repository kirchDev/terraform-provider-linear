data "linear_webhooks" "example" {
  include_archived = false
}

output "webhooks_labels" {
  value = [for entry in data.linear_webhooks.example.webhooks : entry.label]
}
