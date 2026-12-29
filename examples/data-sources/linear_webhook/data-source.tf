data "linear_webhook" "example" {
  id = "a1b2c3d4-0000-4000-8000-000000000001"
}

output "webhook_label" {
  value = data.linear_webhook.example.label
}
