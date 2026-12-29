data "linear_customer_status" "example" {
  id = "a1b2c3d4-0000-4000-8000-000000000001"
}

output "customer_status_name" {
  value = data.linear_customer_status.example.name
}
