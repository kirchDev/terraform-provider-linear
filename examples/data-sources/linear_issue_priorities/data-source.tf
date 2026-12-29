data "linear_issue_priorities" "example" {}

output "issue_priorities_labels" {
  value = [for entry in data.linear_issue_priorities.example.issue_priorities : entry.label]
}
