data "linear_integration_scopes" "example" {
  integration_id = "a1b2c3d4-0000-4000-8000-000000000001"
  scopes         = ["channels:read", "chat:write"]
}

output "missing_scopes" {
  value = data.linear_integration_scopes.example.missing_scopes
}
