data "linear_view_preferences" "example" {
  custom_view_id = "a1b2c3d4-0000-4000-8000-000000000001"
}

output "saved_display_settings" {
  value = data.linear_view_preferences.example.preferences_json
}
