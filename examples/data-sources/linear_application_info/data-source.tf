data "linear_application_info" "example" {
  client_id = "example-client-id"
}

output "application_info_name" {
  value = data.linear_application_info.example.name
}
