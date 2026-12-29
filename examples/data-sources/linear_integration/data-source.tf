data "linear_integration" "example" {
  id = "a1b2c3d4-0000-4000-8000-000000000001"
}

output "integration_service" {
  value = data.linear_integration.example.service
}
