<div align="center">

# 📐 terraform-provider-linear

**Manage your Linear workspace as code — teams, labels, workflow states, views, git automation and workspace settings, reconciled by OpenTofu**

[![Release](https://img.shields.io/github/v/release/kirchDev/terraform-provider-linear?style=flat-square&label=release&color=5E6AD2)](https://github.com/kirchDev/terraform-provider-linear/releases/latest)
[![OpenTofu Registry](https://img.shields.io/badge/opentofu-kirchdev%2Flinear-FFDA18?style=flat-square&logo=opentofu&logoColor=black)](https://search.opentofu.org/provider/kirchdev/linear/latest)
[![Terraform Registry](https://img.shields.io/badge/terraform-kirchdev%2Flinear-7b42bc?style=flat-square&logo=terraform&logoColor=white)](https://registry.terraform.io/providers/kirchDev/linear/latest)
[![Tests](https://img.shields.io/github/actions/workflow/status/kirchDev/terraform-provider-linear/ci.yml?branch=main&style=flat-square&label=tests)](https://github.com/kirchDev/terraform-provider-linear/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/github/license/kirchDev/terraform-provider-linear?style=flat-square&color=5E6AD2)](LICENSE)

</div>

---

```hcl
resource "linear_custom_view" "in_review" {
  name    = "In Review"
  team_id = linear_team.eng.id
  shared  = true

  filter_json = jsonencode({
    state = { type = { eq = "started" } }
  })
}
```

Declare workspace settings, teams, workflows and shared views in HCL. OpenTofu or Terraform can then show how the configuration differs from Linear.

> [!IMPORTANT]
> **Pre-1.0 / beta.** The contract suite checks mock requests against the [published Linear SDK schema](https://github.com/linear/linear/blob/aacef3137086c3c57fd854227919e997e58f62dc/packages/sdk/src/schema.graphql). It cannot verify plan entitlements, workspace permissions or live defaults. Read the [migration guide](MIGRATION.md) and review the plan before upgrading.

## 📦 Install & run

```hcl
terraform {
  required_providers {
    linear = {
      source  = "kirchdev/linear"
      version = "0.4.1"
    }
  }
}

# Supply LINEAR_TOKEN through the environment.
provider "linear" {}

resource "linear_team" "eng" {
  name = "Engineering"
  key  = "ENG"
}
```

```bash
tofu init
tofu plan
```

> [!NOTE]
> Use a personal API key from **Settings → API**. Configure an alias and a separate key per workspace. The example pins an existing release. This branch may include features awaiting release. Use the documentation at your installed version’s tag.

## ✨ Features

- Manage workflow states and Git automation rules per team, including branch-specific overrides.
- Define saved views with semantic JSON filters, manage their shared display settings and check whether other people subscribe.
- Organize existing links and documents in team and workspace Home sections. The provider protects default sections and checks for pins before deleting a section.
- Adopt workspace settings, member roles and existing notification settings. Destroying these resources stops management while preserving access and connections.
- Look up existing teams, users, labels, templates, integrations and release configuration before importing them.

## 🗺️ Coverage

This checkout contains **31 resources and 67 data sources**. The [coverage table](API_COVERAGE.md) maps each area to the current Linear API and explains limitations on reads, imports and deletes.

Issue and project content, personal preferences, OAuth connections, invitations by email and user suspension stay outside the managed lifecycle. The provider can read invitation metadata. The security setting `agentGuidanceRole` controls who can edit guidance. Linear exposes no public mutation for the guidance text.

## 📚 Documentation

- [Provider setup](docs/index.md), [resources](docs/resources/) and [data sources](docs/data-sources/) are generated from the provider schema and [examples](examples/).
- [Migration notes](MIGRATION.md) cover existing state, renamed Slack settings, team visibility, reserved statuses, imports and replacement behavior.
- [Development and GraphQL contract checks](CONTRIBUTING.md) explain how to verify the provider offline with a pinned SDK schema.

## 🤝 Contributing

PRs welcome. Conventional Commits required (enforced via commitlint). Husky runs the linters/formatters on `git commit`.

> [!TIP]
> Run `make build && go vet ./...` before pushing — CI will catch what husky missed.

See [CONTRIBUTING.md](CONTRIBUTING.md) for the full workflow.

## 🛣️ Versioning

[Semantic Versioning](https://semver.org/) via [bumpthis](https://github.com/kirchDev/bumpthis) — see [CHANGELOG.md](CHANGELOG.md).

## 📄 License

[MIT](LICENSE) © [Titus Kirch](https://github.com/TitusKirch/) / [IT-Dienstleistungen Titus Kirch](https://kirch.dev)
