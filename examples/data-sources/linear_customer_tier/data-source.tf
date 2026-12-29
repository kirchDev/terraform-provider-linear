data "linear_customer_tier" "example" {
  id = "a1b2c3d4-0000-4000-8000-000000000001"
}

output "customer_tier_name" {
  value = data.linear_customer_tier.example.name
}
