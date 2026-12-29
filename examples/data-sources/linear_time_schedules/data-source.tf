data "linear_time_schedules" "example" {
  include_archived = false
}

output "time_schedules_names" {
  value = [for entry in data.linear_time_schedules.example.time_schedules : entry.name]
}
