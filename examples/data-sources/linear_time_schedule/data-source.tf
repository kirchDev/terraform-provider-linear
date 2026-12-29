data "linear_time_schedule" "example" {
  id = "a1b2c3d4-0000-4000-8000-000000000001"
}

output "time_schedule_name" {
  value = data.linear_time_schedule.example.name
}
