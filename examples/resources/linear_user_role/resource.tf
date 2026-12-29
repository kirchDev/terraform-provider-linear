# Import the member first to inspect their current access.
resource "linear_user_role" "example" {
  user_id = "a1b2c3d4-0000-4000-8000-000000000000"
  role    = "user"
}
