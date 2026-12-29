data "linear_release_stage" "example" {
  id = "a1b2c3d4-0000-4000-8000-000000000001"
}

output "release_stage_name" {
  value = data.linear_release_stage.example.name
}
