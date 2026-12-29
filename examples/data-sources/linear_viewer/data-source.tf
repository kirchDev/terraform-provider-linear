data "linear_viewer" "example" {}

output "authenticated_user_id" {
  value = data.linear_viewer.example.id
}
