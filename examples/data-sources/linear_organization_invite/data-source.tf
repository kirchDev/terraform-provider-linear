data "linear_organization_invite" "example" {
  id = "a1b2c3d4-0000-4000-8000-000000000001"
}

output "organization_invite_role" {
  value = data.linear_organization_invite.example.role
}
