# Contributing to terraform-provider-linear

Thanks for taking the time to contribute! 🛠️ This document covers what you need to get a PR landed.

## Code of Conduct

This project follows the [Contributor Covenant Code of Conduct](CODE_OF_CONDUCT.md). By participating, you agree to uphold it.

## Reporting issues

- **Questions & ideas, or something that might be a bug**: start in the [Discord forum](https://discord.kirch.dev/) — that's where the low-friction, unconfirmed stuff lives.
- **Confirmed bugs**: open a [Bug report](https://github.com/kirchDev/terraform-provider-linear/issues/new?template=bug_report.yml) with a minimal reproduction if at all possible.
- **Feature requests**: open a [Feature request](https://github.com/kirchDev/terraform-provider-linear/issues/new?template=feature_request.yml).
- **Security vulnerabilities**: **do not** open a public issue. Follow [SECURITY.md](SECURITY.md).

## Development setup

Requirements:

- **Go 1.27+** (the provider; `go.mod` pins `toolchain go1.27.5`, which Go fetches on its own), `golangci-lint` and `govulncheck` (`go install golang.org/x/vuln/cmd/govulncheck@latest`)
- Use Node **24** from `.nvmrc` for tooling and GraphQL contract tests. `package.json` requires Node **>=24** and pins **pnpm 12.31.0**.
- `git`; OpenTofu or Terraform to load the built binary
- Unit, mock acceptance and GraphQL contract tests require no Linear API key. Keep production credentials out of the test environment.

Clone and install:

```bash
git clone https://github.com/kirchDev/terraform-provider-linear.git
cd terraform-provider-linear
pnpm install --frozen-lockfile
make build     # builds the provider binary
```

## Running the suite

| Command          | What it does                                                                      |
| :--------------- | :-------------------------------------------------------------------------------- |
| `pnpm lint`      | oxlint across the repo.                                                           |
| `pnpm format`    | oxfmt check across JS / JSON / YAML / MD.                                         |
| `pnpm check`     | Runs `lint` and `format`.                                                         |
| `pnpm check:fix` | Auto-fix lint + format issues.                                                    |
| `pnpm check:api` | Run the local mock suite and validate its requests against the pinned SDK schema. |
| `make build`     | Build the provider binary.                                                        |
| `make vet`       | `go vet ./...`.                                                                   |
| `make test`      | Go unit tests.                                                                    |
| `make testacc`   | Mock acceptance tests (no token needed).                                          |

The [CI workflow](.github/workflows/ci.yml) runs shared Node and Go checks and a separate GraphQL job. The latter uses read-only repository access, pinned action commits, the frozen lockfile and checksum-verified copies of OpenTofu and the public SDK schema. No Linear credentials are required. The fast `pnpm check` remains independent of the schema download.

## Checking Linear API contracts

Fetch the public schema once. This reads the Linear SDK repository at the immutable Git commit recorded in [scripts/linear-sdk.txt](scripts/linear-sdk.txt) and verifies its SHA-256 checksum. The file is local and ignored by Git. It can also be transferred from a trusted cache.

```bash
bash scripts/fetch-schema.sh --pinned
```

After installing the locked Node packages and caching Go dependencies and the CLI, run the following without network access. The explicit CLI path prevents the test harness from trying to download Terraform.

```bash
export TF_ACC_TERRAFORM_PATH="$(command -v tofu)"
export TF_ACC_PROVIDER_HOST=registry.opentofu.org
pnpm check:api
```

For Terraform, use its absolute binary path and `registry.terraform.io`. The script first tests a saved plan across separate provider processes using a mock that withdraws historical fields. It then runs the public mock acceptance tests, collects only their requests in a temporary directory, validates the documents and variables with GraphQL.js, checks mutation coverage and removes the fixtures. It rejects a mismatched schema before running the suite. The suite checks nested selections, scalar types, nullability, input objects, enum values and deprecations. An additional Go test sets configurable attributes one at a time and sends the resulting input fields to GraphQL.js for type checks. Complete mock requests still verify required siblings. New SDK input fields on managed mutations must be covered or explicitly excluded in the coverage guide and checker. Negative tests cover misplaced legacy exceptions, deprecated inputs, unrecognized mappings and type changes. The two compatibility exceptions are limited to the exact historical workspace mutation fixture and the complete read that preserves existing display overrides during replacement. Run `LINEAR_MOCK_REPORT=1 pnpm check:api` for the exercised GraphQL field paths. The report also includes the Terraform-to-input mappings from synthetic examples. These checks cannot establish permissions, subscription entitlements or unexercised input combinations.

### Reviewing a new SDK release

1. Compare the [SDK changelog](https://github.com/linear/linear/blob/master/packages/sdk/CHANGELOG.md), [API deprecations](https://linear.app/developers/deprecations) and the [coverage table](API_COVERAGE.md).
2. Fetch the latest public SDK source with `bash scripts/fetch-schema.sh`. Run `pnpm check:api --candidate` to inspect it without changing the pin. This mode reports the candidate checksum.
3. Verify that the reviewed file matches the release commit. Update the three space-separated fields in `scripts/linear-sdk.txt` together. They are the SDK version, full commit SHA and SHA-256 of `packages/sdk/src/schema.graphql`.
4. Update affected Go schema snapshots, tests, migration notes, examples and generated docs. Fetch again with `--pinned` and run `pnpm check:api`, `go test ./...` and `pnpm check` before submitting.

## Branching & PRs

1. **Open feature pull requests against `dev`.** Start from the integration branch. Promotion to `main` and the release PR use the repository workflows.
2. **Conventional Commits required.** Commitlint enforces this on every commit. Examples:
   - `feat(custom-view): add linear_custom_view resource`
   - `fix(client): preserve state after a failed lookup`
   - `docs(readme): document the provider config block`
   - `chore(deps): bump terraform-plugin-framework`
   - Breaking changes: `feat!: ...` or include `BREAKING CHANGE:` in the body.
3. **One concern per PR.** Smaller PRs land faster.
4. **Update relevant docs.** README, CONTRIBUTING, or resource docs if you change behaviour.
   `docs/` is generated — run `make docs`, never hand-edit it.

## Style & quality gates

Husky runs the following on `git commit`:

- **JS / JSON / YAML / MD** → `oxlint` + `oxfmt`

For Go, run `make fmt && make vet` before pushing — CI gofmt-checks, vets, lints, builds and tests. If a hook fails, fix the issue and commit again. **Don't `--no-verify`** unless I explicitly ask.

> [!TIP]
> Run `pnpm check:fix` and `make fmt` before opening a PR — saves a CI cycle.

## License

By contributing, you agree that your contributions will be licensed under the [MIT License](LICENSE).
