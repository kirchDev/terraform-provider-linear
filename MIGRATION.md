# Upgrading existing workspaces

Existing Terraform addresses, resource IDs, import formats and state versions remain valid. Review the first plan with refresh enabled. Back up state in a protected location and review all proposed replacements before applying. The [coverage guide](API_COVERAGE.md) maps public and compatibility-only fields to the Linear API.

## Slack notifications

[Linear deprecated `slackIssueCreated`](https://github.com/linear/linear/blob/aacef3137086c3c57fd854227919e997e58f62dc/packages/sdk/src/schema.graphql#L13385-L13393) and directs clients to `slackIssueAddedToView`. That setting covers an issue entering a team or view. Its meaning is broader than issue creation.

Use **`slack_issue_added_to_view`** going forward. Check the actual setting in Linear or read `data.linear_integrations_settings.current.slack_issue_added_to_view` by settings UUID. The old provider could store different values for both names. To preserve the effective setting, keep the value returned for `slack_issue_added_to_view`.

```hcl
# Before the upgrade, these could be independent values.
resource "linear_integrations_settings" "engineering" {
  team_id                   = linear_team.engineering.id
  slack_issue_created       = true
  slack_issue_added_to_view = false
}
```

```hcl
# After checking that notifications on entry are disabled in Linear.
resource "linear_integrations_settings" "engineering" {
  team_id                   = linear_team.engineering.id
  slack_issue_added_to_view = false
}
```

- If both names have equal values, the configuration continues to work with a deprecation warning. Remove the old name when convenient.
- If the values differ, validation stops before a write. Remove the alias and set the canonical value deliberately. Keeping only `slack_issue_created = true` now enables notifications on entry. That can change behavior if the old flag was ignored.
- An old computed `slack_issue_created` value may disappear from state once. Removing the alias alone does not reset a remote notification. The provider sends only `slackIssueAddedToView` for this event.

### Destinations, adoption and destroy

[Creating settings](https://github.com/linear/linear/blob/aacef3137086c3c57fd854227919e997e58f62dc/packages/sdk/src/schema.graphql#L21443-L21466) requires exactly one of `team_id`, `project_id`, `initiative_id` or `custom_view_id`. A `context_view_type` needs a team. These rules also apply when changing the destination requires a replacement. A plan for a new record with zero or multiple destinations fails before applying.

A managed or imported record can keep its existing destination without declaring it again. Changing only a notification does not require the destination. For a general team, project or initiative, a first apply adopts existing settings only when the parent, destination and context match unambiguously. It updates only explicitly configured notifications. Linear has no direct lookup by custom view or team context. Import those existing settings by their **settings UUID** before applying. Linear does not return the custom view ID on the settings object. Leave that optional argument out after import.

```hcl
resource "linear_integrations_settings" "engineering" {
  slack_project_comment_created = true
}
```

```bash
tofu import linear_integrations_settings.engineering a1b2c3d4-0000-4000-8000-000000000001
tofu plan
```

Destroy releases management. It leaves the connection and notification settings intact. Disable unwanted notifications in a separate apply before removing the resource or changing destinations. Reapplying against the same general destination can adopt the retained settings.

## Teams and workspace settings

[SDK 102](https://github.com/linear/linear/blob/aacef3137086c3c57fd854227919e997e58f62dc/packages/sdk/CHANGELOG.md) stopped publishing many internal fields. Their availability depends on the endpoint. Existing names remain accepted so installations that still support them can continue to use them.

- Ordinary reads use public fields. When state contains legacy values, the provider also requests those fields. If GraphQL validation rejects the selection and a public read succeeds, the provider warns that it cannot check drift. Private state records the entire rejected legacy selection. Some of those fields may still be readable on their own. A successful read of that selection clears the record. Permission errors and incomplete responses still stop the refresh.
- Removing an unavailable argument from configuration can produce an in-place update that drops its value from state without resetting it in Linear. Explicit settings remain managed. Saved plans carry the same evidence into apply, even when the provider restarts. With `-refresh=false`, only a matching rejection from a previously saved state can trigger this cleanup. Without that evidence the old values stay in state. Run a normal refresh to check current support.
- After removing a legacy argument, run another plan with refresh enabled. Cleanup checks public fields and requests any changed legacy settings. It warns when it keeps other legacy values from the plan without verifying them. The next refresh checks the smaller selection and may reveal drift. Review the proposed repair before applying it.
- A rejected mutation is never repeated with fewer arguments. For settings that Linear stops accepting, move management to Linear and remove the unsupported argument. Confirm the plan before applying.
- `linear_team.visibility` distinguishes `public`, `restricted` and `private`. The existing `private` boolean identifies only a private team. Leave it unset to preserve the live visibility. The public create input no longer includes `private`. A requested private creation uses the legacy flag once. If rejected, create the private team in Linear and import its UUID. No public team is created as a fallback.
- `linear_team_membership.owner` remains readable. Its input is deprecated and ownership no longer defaults to `false`. Manage team ownership in Linear when writes are unavailable. A workspace role is independent of team ownership.
- `retired_at` on a team is a timestamp. An empty string explicitly restores the team. Retirement and restoration are separate mutations. Label retirement timestamps are write-only. Retiring a label group also affects its children. Review those effects before applying.

## Views, webhooks and imports

- `linear_custom_view.project_id` and `initiative_id` are create-only in the public API. Changing or removing one replaces the saved view, including its UUID. Review downstream references and display preferences first. Linear does not report these scalar anchors on import. Adding one to an imported view can therefore propose replacement.
- `linear_view_preferences` reads managed keys during refresh. Before a full display replacement it uses GraphQL introspection and reads current overrides, preserving keys outside the prior and desired configuration. Removing a previously managed key clears that override. A missing or incomplete schema stops the write. Destroy preserves unrelated display overrides. When the complete record is removed, unreadable insight defaults may also be lost. Avoid concurrent edits in Linear while applying.
- `linear_webhook` preserves the enabled state and effective scope when omitted after import. A new or replacement webhook needs a team or `all_public_teams = true`. Linear ignores `team_id` for all-public webhooks. Scope changes replace the webhook and may require a new signing secret. Never store unprotected state.
- Git target branches are visible through rules. The provider retains the last known state with a warning while a branch has no referencing rule. Associate it with a rule to resume verification.
- Existing custom emoji and integration template links use replacement for immutable values. Workspace roles adopt an existing member. Destroying a role assignment does not change or suspend the member.

## New import formats

The existing import commands remain valid. New team Home sections and pins use `team_uuid:object_uuid`. Workspace Home sections, pins and integration template assignments use their object UUID. `linear_user_role` uses the existing user UUID. The provider refuses to manage Linear's default Home sections and prevents deletion of a section while ordinary pins would be removed with it.

## Refresh, deletion and lost access

Linear can return [GraphQL errors alongside HTTP 200](https://linear.app/developers/graphql#error-handling). The [public SDK](https://github.com/linear/linear/blob/aacef3137086c3c57fd854227919e997e58f62dc/packages/sdk/src/error.ts#L7-L29) does not distinguish an externally deleted object from every case of lost visibility. A failed direct lookup now stops the plan and keeps the previous state. This includes HTTP 404, `EntityNotFoundError`, `INPUT_ERROR`, unexpected `null` and incomplete root responses. A failed delete also keeps the object under management.

1. Check the original workspace, [API key permissions](https://linear.app/docs/api-and-webhooks), team access and archives. Retry a read with the intended credentials.
2. If the object still exists, restore access before applying. If its UUID changed, verify the replacement and use the appropriate import command.
3. Only after an administrator independently confirms deletion, back up state securely and remove the obsolete address from state. For example, `tofu state rm linear_workspace_label.obsolete` forgets the binding. With the block still in configuration the next plan proposes creation. Review that plan before applying.

Three reads can establish absence within a known scope.

- For workspace display preferences, the exact custom view must still exist and explicitly return `organizationViewPreferences: null`.
- For a Git automation rule, every page for the original team must succeed, including archived rules. The provider also verifies team administration access. Destroying a Git target branch requires the same checks and stops if even one rule still references it. Remove or redirect the rules first.
- For a Home section or pin, the complete list must belong to the original team or workspace. The provider verifies team administration or an active workspace administrator or owner. Workspace Home resources record `workspace_id` on creation or import. Section deletion also requires this access to check for pins that Linear would remove.

## Imports and stricter validation

- Imported values for `shared`, `indefinite`, `is_production`, `frozen` and `is_regex` survive omission. To change one to `false`, set it explicitly. Removing a team membership leaves membership of parent teams unchanged.
- Linear controls inherited workflow states and the reserved `triage` and `duplicate` states. Their imports are read-only and destroy releases management. Keep an existing `paused` project status or choose an assignable type for new statuses. Only `started` release stages support edits, freezing and archival. For other types, inspect `linear_release_stages` and match Linear's existing default exactly. Destroy leaves those default stages in place.
- Use JSON objects for security policies. Team roles are `member` or `owner`. Workspace policy values use workspace roles. Unspecified keys returned by Linear do not cause repeated plans. Update older team examples that use `admin` to the intended team role.
- Use an object for `template_json`. Existing JSON-encoded strings containing an object still work. Release note templates require `pipeline_id` and cannot have a team. Changes of template type or pipeline require replacement.
- A schedule accepts at most 200 non-overlapping shifts. Combine adjacent shifts for the same person and override. Editing entries replaces the complete list. Review any externally maintained shifts first.
- For email intake, `address` is the routing token. Use `email_address` for the full endpoint. Set one destination, either a team or an issue template. To switch, remove the old destination and supply the new one.

## Private values and state

The existing `email` fields of `linear_user` and `linear_users` remain visible for compatibility with existing outputs and expressions. The new `linear_viewer` data source also exposes `email`. The existing intake resource’s routing token and forwarding address remain visible. New intake and invitation lookups, the full intake endpoint on the resource and the URL returned by `linear_entity_external_link` use sensitive attributes. Webhook lookups omit the URL and signing secret.

Mark outputs containing personal or routing information `sensitive = true`. Sensitive values still enter state and may appear in saved plans. Restrict access to both and use encrypted storage. The resource documentation uses **write-only** for settings Linear accepts but never returns. Such values can also remain in Terraform state.
