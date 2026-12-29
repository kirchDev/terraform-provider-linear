data "linear_workspace_home" "example" {}

output "pinned_document_ids" {
  value = [for pin in data.linear_workspace_home.example.pins : pin.document_id if pin.document_id != null]
}
