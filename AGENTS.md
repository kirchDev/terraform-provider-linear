# CLAUDE.md

This file provides guidance to AI coding agents — Claude Code (claude.ai/code) and vendor-neutral tools such as Codex, OpenCode, Cursor, and Copilot — when working with code in this repository.

## Agent instruction files

`CLAUDE.md` and `AGENTS.md` are kept **byte-identical**. `CLAUDE.md` is what Claude Code reads; `AGENTS.md` is what vendor-neutral agent tools read — Codex, OpenCode, Cursor, Copilot, and whatever follows them. Two real files, deliberately not a symlink: not every tool resolves one.

**After editing either file, copy it over the other — don't repeat the edit by hand:**

```bash
cp CLAUDE.md AGENTS.md   # or the reverse, whichever you just edited
```

Retyping a change is exactly how the two drift; one reflowed line or reworded clause is enough. `diff CLAUDE.md AGENTS.md` must print nothing. If it ever does, treat it as a defect and fix it by letting one file win wholesale — never by merging them.

## What this repo is

A first-party **OpenTofu / Terraform provider for [Linear](https://linear.app)**, owned by kirchDev. It manages Linear _workspace configuration_ (teams, labels, workflow states, views, git automation, webhooks, workspace settings) as code so the Linear estate can live in the same IaC workflow as the rest of the kirchDev infrastructure.

- **Provider type (HCL):** `linear` → `provider "linear" {}`
- **OpenTofu registry address:** `kirchdev/linear`
- **Go module:** `github.com/kirchDev/terraform-provider-linear`
- **SDK:** `terraform-plugin-framework` (NOT the legacy SDKv2)

The repo name format `NAMESPACE/terraform-provider-NAME` is **mandatory** for the OpenTofu/Terraform registry — it's not a style choice.

**Scope is workspace configuration.** Keep issue, project and document content, cycles, personal preferences, favorites, OAuth connection flows and one-shot events outside managed resources. Integration template links bind existing objects. Home pins reference existing documents and links. The public API still has no query or mutation to manage agent guidance text. `agentGuidanceRole` controls who can edit guidance. See [API coverage](API_COVERAGE.md) before extending this boundary.

## Current state

> [!IMPORTANT]
> This checkout implements **31 resources and 67 data sources**. The test suite uses local GraphQL mocks and the published SDK schema. Workspace entitlements, authorization and live defaults remain unverified. Read [MIGRATION.md](MIGRATION.md) before changing any existing state behavior.

Two layers coexist:

- **Node meta layer** (from the `scaffold` template): pnpm + oxlint + oxfmt + husky + commitlint + bumpthis + CI/CodeQL/Dependabot + issue/PR templates. Gates config/docs (JSON/YAML/MD).
- **Go provider**: `internal/client/` (the GraphQL client) and `internal/provider/` (resources, data sources, the shared CRUD machinery).

### How a resource file is put together

Linear's mutations are strikingly regular — `xCreate(input:)`, `x(id:)`, `xUpdate(id:, input:)`, `xDelete(id:)` — so that shape is implemented once and each resource contributes only what differs:

- **`graphql.go`** builds the GraphQL documents. The `payloadField` override covers nonstandard result names. Check `success` on every mutation. Both root and nested connections must consume all pages. Home lists are arrays.
- **`standard_resource.go`** — `standardResource` implements Create/Read/Update/Delete/ImportState against an `entity` plus a `crudModel` (`id()`, `input(ctx, forUpdate)`, `decode(ctx, raw)`). A model that also implements `createThenUpdate` gets a follow-up update after create, for entities whose create input is narrower than their update input (`linear_team` above all). A `readFn` replaces the `x(id:)` read where **Linear has no root query for the entity at all** — it takes the state model, not the bare id, because such an entity is only reachable through a parent whose id the model carries (`linear_git_automation_state` reads through `Team.gitAutomationStates`; on import, where the parent is not known yet, it searches the teams). **Both mutations send only what changed**: the update input is built from the plan and from the value the change starts out at — prior state on an update, the create response on the follow-up update — and every key that did not move is dropped, with nothing left meaning the mutation is skipped entirely. **State is never the mutation's own answer** — every update path reads the entity back afterwards, and the create's follow-up update with it. An `xUpdate` payload does not always reflect the write it is answering: `organizationUpdate` replied `customersEnabled: true` to the very mutation that set it to `false`, while `query organization` beside it already reported `false`. Decoding that reply hands Terraform a value that is not the one it planned, and the apply dies with `provider produced inconsistent result after apply` on a change that in fact landed — the write done, only the state write lost. One extra query per update is what it costs to have state hold what is live on both paths. Optional+Computed is what makes this necessary: the plan is full of live values the configuration never mentioned, and echoing them back is a write. Linear refuses at least two such echoes outright — `teamUpdate` answers `invalid input: team owners not available` when it receives a team's own unchanged `securitySettings` on a workspace whose plan has no team owners, and `organizationUpdate` refuses the workspace's own `urlKey` — which made every in-place update of the resource fail regardless of what the configuration changed. A key the comparison side does not carry is **sent**, not dropped: that is an attribute with no comparison value rather than an unchanged one, which is what a write-only attribute is against a create response.
- **`helpers.go`** — the `put*` input builders. Their `clear` flag is the one subtlety: on **update** an attribute the user removed has to be sent as an explicit `null`, or removing it from the config is a silent no-op. Optional+Computed attributes pass `clear=false`, because for those an absent value legitimately means "keep what is live".
- **Use `""` only for references that explicitly support clearing.** For these Optional+Computed attributes, omission or `null` keeps the live value. `putRef` translates `""` to a GraphQL `null`, `keepCleared` restores `""` on read and `clearWithEmptyString` documents the behavior. A Home pin accepts `""` for `section_id`. Changing its target replaces the pin. To redirect email intake, remove the old destination and supply the other one. Empty free text remains a value.
- **`plan.go`** — `keepBool`/`keepString`/`keepFloat`/`keepInt`/`keepList`/`keepSet`/`keepJSON`, the plan modifiers **every Computed attribute carries**. `helpers.go` above is the _apply_ half of "an absent value means keep what is live"; this is the _plan_ half. Without it the framework marks such an attribute `(known after apply)` — it decides that from the **configuration**, not from the value the plan already holds — so one real change turns every unset attribute on the resource unknown at once. The predicate is `Computed`, not Optional+Computed: Optional+Computed is nearly all of them, but a **read-only** attribute carries no configuration value either and goes unknown by the same mechanism (`linear_workspace_settings.releases_enabled` is the one that sat in that gap). The exceptions are attributes with a `Default`, which the framework never marks unknown to begin with, and attributes Linear derives from **another attribute of the same resource** (`linear_team.key` from the name, `linear_release_pipeline.slug_id`, the `name`/`display_name` pairs), where unknown is the honest plan — except where the source is JSON: `linear_custom_view.model_name` carries `keepUnlessJSONChanges`, because a filter that differs from state in formatting alone would otherwise turn it unknown on every plan; `plan_test.go` holds that list and fails on any Computed attribute that is in neither camp. A **second** provider-wide guard in the same file, `TestJSONAttributesAreComparedSemanticallyInThePlan`, requires `keepJSON()` — never a bare `keepString()` — on every `jsontypes.Normalized` attribute: the framework runs a custom type's semantic equality in Create, Read and Update and **nowhere in `PlanResourceChange`**, so without it a document differing from state in formatting alone plans as a change on every plan, forever.
- **`standard_data_source.go`** handles typed data source models. **`catalog_data_source.go`** shares schema, fixed selections and decoding for small item and list projections. Only read data suitable for state. Omit credentials and mark sensitive outputs.

Special lifecycles include workspace adoption, custom-view preferences, Home sections and pins, and role management. Existing integration settings can be adopted only after an unambiguous lookup. Destroy must never remove the underlying integration, revoke a role, suspend an account or delete someone else’s Home pins.

**Attributes Linear accepts but never returns** are modelled as plain `Optional` (never `Computed`) and left untouched by `decode`, with **write-only** stated in their description. Marking them Computed instead would make Terraform reject the apply, because the value it planned is not the value that comes back.

## API shape (Linear GraphQL)

The sibling providers (`../terraform-provider-discord`, `../terraform-provider-laravelforge`) both speak REST. **Linear does not** — this is the one place where their patterns don't transfer.

- Single endpoint `https://api.linear.app/graphql`, everything is a `POST`. There are no per-resource paths, so the client exposes `Query`/`Mutate`, not `Get`/`List`/`Write`/`Delete`.
- **Auth is `Authorization: <api key>` — no `Bearer` prefix.** A personal API key is **workspace-scoped**, which is why multi-workspace setups need one aliased provider per workspace.
- **GraphQL errors can accompany HTTP 200.** Every API error, including a historical `EntityNotFoundError`, preserves state. Use `confirmedAbsence` only for an explicitly nullable relationship on a verified parent or a complete, validated collection with independently confirmed access and archived rows where applicable. Direct lookup failures cannot establish deletion.
- **Check `extensions.validationErrors` for rejected inputs.** Linear may return just `Argument Validation Error` in `message`. `APIError.Error()` also renders the field and constraint from `property` and `constraints`. Planning already rejects new assignments of reserved workflow status types such as `triage` and `duplicate`. Existing statuses of these types can be imported. Linear checks additional rules at apply time.
- **Rate limits** are described in [Linear’s developer documentation](https://linear.app/developers/rate-limiting). The published API-key allowance is 2,500 requests per user per hour, shared across that user’s keys. Respect `Retry-After`. Retry transient server failures only on reads. A mutation can be retried after an explicit rate-limit rejection.
- **SDK schema**. `bash scripts/fetch-schema.sh --pinned` verifies and stores the public SDL in the ignored `.linear-schema.graphql` file. `pnpm check:api` validates the mock suite’s operations and input variables offline. The unpinned fetch and `--candidate` are for reviewing updates. Follow [CONTRIBUTING.md](CONTRIBUTING.md).

## Commands

Go (via `GNUmakefile`; needs **Go ≥ 1.27** — `go.mod` sets `go 1.27.0`; `golang.org/x/net` and friends need at least 1.26). `go.mod` also pins `toolchain go1.27.5`: `setup-go` in CI and the release reads that line, and builds with an older 1.27 patch could ship a standard library with since-fixed vulnerabilities. Raise it when a newer Go patch fixes the standard library; keep it at a version the local `golangci-lint` was built with or newer, and one the CI `golangci-lint` (the `_ci-go.yml` default in `kirchDev/workflows`, v2.15.0 at v0.28.0) supports.

| Command        | What it does                                                                  |
| :------------- | :---------------------------------------------------------------------------- |
| `make build`   | `go build -o terraform-provider-linear`                                       |
| `make tidy`    | `go mod tidy`                                                                 |
| `make fmt`     | `gofmt -s -w .`                                                               |
| `make vet`     | `go vet ./...`                                                                |
| `make lint`    | `golangci-lint run`                                                           |
| `make docs`    | render `docs/` from the schema (build + export + tfplugindocs)                |
| `make test`    | `go test ./...`                                                               |
| `make testacc` | `TF_ACC=1 go test ./...` — mock acceptance tests; needs a TF binary, no token |
| `make vuln`    | `govulncheck ./...` — reachable vulnerabilities, standard library included   |

Node meta layer: `pnpm install` (wires husky hooks), `pnpm check` / `pnpm check:fix`. CI (`.github/workflows/ci.yml`) runs a **Go job** (build·vet·gofmt·golangci-lint·test + `TF_ACC` mock acceptance tests, OpenTofu installed) and a **Lint job** (oxlint + oxfmt).

> [!NOTE]
> Generated files are excluded from oxfmt via `.prettierignore` (`docs/` from tfplugindocs, `CHANGELOG.md` from bumpthis). Don't reformat them — the next generation undoes it.

### Manual smoke test (loads the binary in OpenTofu)

```bash
make build
cat > /tmp/linear.tfrc <<EOF
provider_installation {
  dev_overrides { "kirchdev/linear" = "$(pwd)" }
  direct {}
}
EOF
TF_CLI_CONFIG_FILE=/tmp/linear.tfrc tofu -chdir=path/to/example validate
```

`validate` exercises the schema without calling the API; `plan`/`apply` would need a real `LINEAR_TOKEN`.

## Patterns & gotchas

- Follow the sibling providers' file conventions: one file per entity, one `*Attributes` struct, constructors `New{Camel}Resource` / `New{Camel}DataSource`, TypeName `linear_{snake}`, everything registered in `provider.go`.
- **Deeply nested configuration** uses semantic JSON attributes. Validate input object shapes. Team policy roles are `member` or `owner`. Workspace policy roles use `UserRoleType`. Template bodies may arrive as JSON-encoded strings.
- **JSON attributes must compare semantically.** Linear normalises `filterData` server-side, so a byte comparison drifts on every plan. Use `jsontypes.Normalized` (`terraform-plugin-framework-jsontypes`), not `types.String`.
- **`workflow_state.type`** remains a string so existing reserved statuses can be imported. Reject new `duplicate` and `triage` assignments. Keep existing `paused` project statuses importable without writing that type.
- **Git automation is one entity per event.** `GitAutomationState` carries a single `event` (`draft` / `start` / `review` / `mergeable` / `merge`). Bundling all five into one resource is what breaks `merge` round-tripping in the community provider — don't repeat it.
- **`workspace_settings`** adopts the existing workspace. Destroy drops state only. Use Optional + Computed for readable settings and document write-only inputs. Never widen access or retry a mutation without a rejected flag. SDK 102 stopped publishing some previously internal inputs. Keep the compatibility behavior in `compatibility.go` and the migration guide in sync.

## Release & publishing

- **bumpthis** (`.github/workflows/release.yml`, `release-type: go`) owns versioning + CHANGELOG + the tag + GitHub release. It runs on `main` with a **GitHub App token**, minted from `RELEASE_APP_PRIVATE_KEY` in the `release` environment.
- When it cuts a release (`release-created == 'true'`), a second job in the **same workflow** runs **goreleaser**: builds the cross-platform archives, **GPG-signs** the checksums (key + passphrase from the `release` environment) and **appends** them to the release (`release.mode: append`).
- The registry consumes the per-platform zips + `SHA256SUMS` + detached `.sig` + `manifest.json` (protocol `6.0`, from `terraform-registry-manifest.json`).
- The GPG key in `KEYS` is the **same** key the sibling providers use — already registered, nothing to rotate.

## Conventions

- **Conventional Commits enforced** via commitlint on `git commit`. Don't `--no-verify` unless explicitly asked.
- **House style** for READMEs/meta files: centered hero block, prescribed section emojis (✨ 📦 🚀 🤝 🛣️ 📄), GitHub callouts (`> [!TIP]`), license footer `[MIT](LICENSE) © [Titus Kirch](https://github.com/TitusKirch/) / [IT-Dienstleistungen Titus Kirch](https://kirch.dev)`.
- Siblings **`../terraform-provider-laravelforge`** and **`../terraform-provider-discord`** are the reference implementations of these provider conventions — check them when unsure. Everything transfers except the client (REST there, GraphQL here).

## Don't relitigate

The decision to build our own provider rather than extend `terraform-community-providers/linear` v0.3.7 is settled. That provider covers 7 of ~25 managable entities, has no views ([PR #29](https://github.com/terraform-community-providers/terraform-provider-linear/pull/29) open since Nov 2023), models `workflow_state.type` as an enum that excludes `duplicate`, does not round-trip the `merge` git event, and exposes 11 of ~50 `organizationUpdate` fields.
