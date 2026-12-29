data "linear_customer_statuses" "example" {
  include_archived = false
}

output "customer_statuses_names" {
  value = [for entry in data.linear_customer_statuses.example.customer_statuses : entry.name]
}
