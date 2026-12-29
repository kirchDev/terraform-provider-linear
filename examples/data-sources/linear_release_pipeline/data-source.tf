data "linear_release_pipeline" "example" {
  id = "a1b2c3d4-0000-4000-8000-000000000001"
}

output "release_pipeline_name" {
  value = data.linear_release_pipeline.example.name
}
