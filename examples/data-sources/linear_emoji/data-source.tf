data "linear_emoji" "example" {
  id = "a1b2c3d4-0000-4000-8000-000000000001"
}

output "emoji_name" {
  value = data.linear_emoji.example.name
}
