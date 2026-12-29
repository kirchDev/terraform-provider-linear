data "linear_email_intake_address" "example" {
  id = "a1b2c3d4-0000-4000-8000-000000000001"
}

output "email_intake_address_type" {
  value = data.linear_email_intake_address.example.type
}
