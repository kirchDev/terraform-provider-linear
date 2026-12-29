data "linear_loops" "example" {
  include_archived = false
}

output "loops_names" {
  value = [for entry in data.linear_loops.example.loops : entry.name]
}
