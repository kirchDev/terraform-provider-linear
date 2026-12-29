data "linear_custom_views" "shared" {
  shared     = true
  model_name = "Issue"
  team_id    = "a1b2c3d4-0000-4000-8000-000000000001"
}

output "shared_views" {
  value = [for view in data.linear_custom_views.shared.custom_views : view.name]
}
