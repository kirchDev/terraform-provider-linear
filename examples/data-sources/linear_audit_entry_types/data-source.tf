data "linear_audit_entry_types" "example" {}

output "audit_entry_types_types" {
  value = [for entry in data.linear_audit_entry_types.example.audit_entry_types : entry.type]
}
