package provider

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

// A provider served in-process can accidentally share a client's selection
// cache between plan and apply. Use the actual provider binary and separate
// CLI invocations to test the private state passed across that boundary.
func legacyCLI(t *testing.T) (func(string, string), func(int, ...string) []byte) {
	t.Helper()
	if os.Getenv("TF_ACC") != "1" {
		t.Skip("requires a local Terraform or OpenTofu CLI")
	}
	cli := os.Getenv("TF_ACC_TERRAFORM_PATH")
	if cli == "" {
		cli = "tofu"
		if _, err := exec.LookPath(cli); err != nil {
			cli = "terraform"
		}
	}
	dir := t.TempDir()
	binary := filepath.Join(dir, "terraform-provider-linear")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	build := exec.CommandContext(t.Context(), "go", "build", "-o", binary, "../..")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building provider: %v\n%s", err, out)
	}
	write := func(name, contents string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("dev.tfrc", fmt.Sprintf(`provider_installation {
  dev_overrides { "kirchdev/linear" = %q }
}
`, filepath.ToSlash(dir)))
	run := func(want int, args ...string) []byte {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), cli, args...)
		cmd.Dir = dir
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "CHECKPOINT_DISABLE=1",
			"TF_INPUT=0", "TF_CLI_CONFIG_FILE=" + filepath.Join(dir, "dev.tfrc")}
		out, err := cmd.Output()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != want {
			if exit, ok := err.(*exec.ExitError); ok {
				out = append(out, exit.Stderr...)
			}
			t.Fatalf("%v: expected exit %d, got %v\n%s", args, want, err, out)
		}
		return out
	}

	return write, run
}

func TestLegacySavedPlan(t *testing.T) {
	write, run := legacyCLI(t)
	mock := newLinearMock()
	seedWorkspace(mock)
	config := `terraform {
  required_providers {
    linear = { source = "kirchdev/linear" }
  }
}
` + providerConfig(mock.server(t).URL) + `
resource "linear_team" "sample" {
  count = 2
  name  = "Team ${count.index}"
  join_by_default = true
  %s
}
resource "linear_workspace_settings" "sample" {
  generated_updates_enabled = true
  %s
}
`
	write("main.tf", fmt.Sprintf(config, `slack_auto_create_project_channel = true
  inherit_slack_auto_create_project_channel = false`, `working_days = [1, 2]
  ai_telemetry_enabled = false`))
	run(0, "apply", "-auto-approve")
	teamWrites := len(mock.updateInputs("team"))
	workspaceWrites := len(mock.updateInputs("organization"))
	setPublicOnly := func(only bool) {
		mock.mu.Lock()
		defer mock.mu.Unlock()
		mock.exposes = nil
		if only {
			mock.expose("team", "Team", teamTypeFields)
			mock.expose("organization", "Organization", organizationTypeFields)
		}
	}
	setPublicOnly(true)
	run(0, "plan", "-detailed-exitcode")
	write("main.tf", fmt.Sprintf(config, "", ""))
	// An ordinary plan does not persist the fallback. A refresh-only apply
	// does, so a later plan can use it even with refresh disabled.
	run(0, "plan", "-refresh=false", "-detailed-exitcode")
	run(0, "apply", "-refresh-only", "-auto-approve")
	run(2, "plan", "-refresh=false", "-detailed-exitcode")

	// Recovery must clear the marker. Live, unconfigured values stay put.
	setPublicOnly(false)
	run(0, "plan", "-detailed-exitcode")
	run(0, "apply", "-refresh-only", "-auto-approve")
	run(0, "plan", "-refresh=false", "-detailed-exitcode")

	setPublicOnly(true)
	run(2, "plan", "-out=remove.plan", "-parallelism=1", "-detailed-exitcode")
	run(0, "apply", "remove.plan")
	run(0, "plan", "-detailed-exitcode")

	var state struct {
		Values struct {
			Root struct {
				Resources []struct {
					Type   string
					Values map[string]any
				}
			} `json:"root_module"`
		}
	}
	if err := json.Unmarshal(run(0, "show", "-json"), &state); err != nil {
		t.Fatal(err)
	}
	if len(state.Values.Root.Resources) != 3 {
		t.Fatal("expected both teams and the workspace in state")
	}
	for _, res := range state.Values.Root.Resources {
		values := res.Values
		switch res.Type {
		case "linear_team":
			if values["join_by_default"] != true || values["slack_auto_create_project_channel"] != nil || values["inherit_slack_auto_create_project_channel"] != nil {
				t.Fatal("team did not keep just the explicitly configured legacy setting")
			}
		case "linear_workspace_settings":
			if values["generated_updates_enabled"] != true || values["working_days"] != nil || values["ai_telemetry_enabled"] != nil {
				t.Fatal("workspace did not keep just the explicitly configured legacy setting")
			}
		default:
			t.Fatalf("unexpected resource %s", res.Type)
		}
	}
	if teamWrites != len(mock.updateInputs("team")) || workspaceWrites != len(mock.updateInputs("organization")) {
		t.Fatal("dropping unavailable settings caused a write")
	}
}

// A rejected selection can hide drift on a field which Linear still returns
// on its own. Cleanup must not send a repair that was absent from the plan.
func TestPartialLegacyWithdrawal(t *testing.T) {
	write, run := legacyCLI(t)
	mock := newLinearMock()
	seedWorkspace(mock)
	config := `terraform {
  required_providers {
    linear = { source = "kirchdev/linear" }
  }
}
` + providerConfig(mock.server(t).URL) + `
resource "linear_team" "sample" {
  name = "Team"
  %s
}
resource "linear_workspace_settings" "sample" {
  %s
}
`
	const team = "join_by_default = true"
	const workspace = "generated_updates_enabled = true"
	write("main.tf", fmt.Sprintf(config, team+"\n  slack_auto_create_project_channel = true", workspace+"\n  working_days = [1, 2]"))
	run(0, "apply", "-auto-approve", "-no-color")

	type check struct {
		entity, field, attribute, dropped string
		writes                            int
	}
	checks := map[string]check{
		"linear_team":               {"team", "joinByDefault", "join_by_default", "slack_auto_create_project_channel", len(mock.updateInputs("team"))},
		"linear_workspace_settings": {"organization", "generatedUpdatesEnabled", "generated_updates_enabled", "working_days", len(mock.updateInputs("organization"))},
	}
	mock.mu.Lock()
	mock.expose("team", "Team", teamTypeFields+" joinByDefault")
	mock.expose("organization", "Organization", organizationTypeFields+" generatedUpdatesEnabled")
	for _, c := range checks {
		for _, record := range mock.entities[c.entity] {
			record[c.field] = false
		}
	}
	mock.mu.Unlock()
	run(0, "apply", "-refresh-only", "-auto-approve", "-no-color")
	write("main.tf", fmt.Sprintf(config, team, workspace))
	checkPlan := func(filename string, cleanup bool) {
		t.Helper()
		run(2, "plan", "-out="+filename, "-detailed-exitcode", "-no-color")
		var plan struct {
			Changes []struct {
				Type   string
				Change struct {
					Actions       []string
					Before, After map[string]any
				}
			} `json:"resource_changes"`
		}
		if err := json.Unmarshal(run(0, "show", "-json", filename), &plan); err != nil {
			t.Fatal(err)
		}
		if len(plan.Changes) != len(checks) {
			t.Fatalf("unexpected changes in %s: %v", filename, plan.Changes)
		}
		for _, change := range plan.Changes {
			c, ok := checks[change.Type]
			diff := change.Change
			if !ok || len(diff.Actions) != 1 || diff.Actions[0] != "update" ||
				diff.Before["id"] == nil || diff.Before["id"] != diff.After["id"] ||
				(diff.Before[c.dropped] != nil) != cleanup || diff.After[c.dropped] != nil ||
				diff.Before[c.attribute] != cleanup || diff.After[c.attribute] != true {
				t.Fatalf("unexpected %s change in %s: %v", change.Type, filename, diff)
			}
		}
	}
	checkPlan("remove.plan", true)
	run(0, "apply", "-no-color", "remove.plan")
	for _, c := range checks {
		if len(mock.updateInputs(c.entity)) != c.writes || mock.only(t, c.entity)[c.field] != false {
			t.Fatalf("cleanup wrote to %s", c.entity)
		}
	}

	// The old rejection does not establish that the smaller selection is
	// unavailable. A plan without a refresh cannot drop those fields.
	write("main.tf", fmt.Sprintf(config, "", ""))
	run(0, "plan", "-refresh=false", "-detailed-exitcode", "-no-color")
	write("main.tf", fmt.Sprintf(config, team, workspace))
	checkPlan("repair.plan", false)
	run(0, "apply", "-no-color", "repair.plan")
	for _, c := range checks {
		in := mock.updateInputs(c.entity)
		if len(in) != c.writes+1 || len(in[c.writes]) != 1 || in[c.writes][c.field] != true {
			t.Fatalf("unexpected repair for %s: %v", c.entity, in)
		}
	}
	run(0, "plan", "-detailed-exitcode", "-no-color")
}
