data "linear_customer_tiers" "example" {
  include_archived = false
}

output "customer_tiers_names" {
  value = [for entry in data.linear_customer_tiers.example.customer_tiers : entry.name]
}
