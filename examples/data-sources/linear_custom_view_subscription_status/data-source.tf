data "linear_custom_view_subscription_status" "example" {
  custom_view_id = "a1b2c3d4-0000-4000-8000-000000000001"
}

output "notify_before_removing_view" {
  value = data.linear_custom_view_subscription_status.example.has_subscribers
}
