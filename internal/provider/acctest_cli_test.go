package provider

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const openTofuRegistry = "registry.opentofu.org"

// The acceptance harness only looks for a binary named `terraform`. Where
// OpenTofu is installed instead, as it is in CI, it finds nothing and downloads
// the latest Terraform for every test case, so the run depends on HashiCorp's
// services answering in time.
//
// TestMain selects the installed OpenTofu in that one case. Every case the
// harness already resolves without the network is left as it was.
func TestMain(m *testing.M) {
	for name, value := range installedCLI(os.Getenv, exec.LookPath) {
		if err := os.Setenv(name, value); err != nil {
			fmt.Fprintf(os.Stderr, "cannot select the installed CLI: %s\n", err)
			os.Exit(1)
		}
	}
	os.Exit(m.Run())
}

// installedCLI returns the harness settings that select an installed OpenTofu,
// or nil where the harness needs no help:
//
//   - without TF_ACC, because no test starts a CLI;
//   - with TF_ACC_TERRAFORM_PATH or TF_ACC_TERRAFORM_VERSION, because the caller
//     chose;
//   - with TF_ACC_PROVIDER_HOST naming another registry, because each CLI only
//     accepts the provider under its own;
//   - with `terraform` on PATH, because the harness finds that itself;
//   - with neither CLI on PATH, because there is nothing to select.
//
// The host goes with the path unless the caller already named it.
func installedCLI(getenv func(string) string, lookPath func(string) (string, error)) map[string]string {
	if getenv("TF_ACC") == "" {
		return nil
	}
	if getenv("TF_ACC_TERRAFORM_PATH") != "" || getenv("TF_ACC_TERRAFORM_VERSION") != "" {
		return nil
	}
	host := getenv("TF_ACC_PROVIDER_HOST")
	if host != "" && strings.TrimSuffix(host, "/") != openTofuRegistry {
		return nil
	}
	if _, err := lookPath("terraform"); err == nil || errors.Is(err, exec.ErrDot) {
		return nil
	}
	tofu, err := lookPath("tofu")
	if err != nil {
		return nil
	}
	// The harness rejects a path that is not absolute.
	if tofu, err = filepath.Abs(tofu); err != nil {
		return nil
	}
	settings := map[string]string{"TF_ACC_TERRAFORM_PATH": tofu}
	if host == "" {
		settings["TF_ACC_PROVIDER_HOST"] = openTofuRegistry
	}
	return settings
}

func TestInstalledCLI(t *testing.T) {
	tofu := filepath.Join(t.TempDir(), "tofu")
	terraform := filepath.Join(t.TempDir(), "terraform")
	onPath := func(found map[string]string) func(string) (string, error) {
		return func(name string) (string, error) {
			if path, ok := found[name]; ok {
				return path, nil
			}
			return "", exec.ErrNotFound
		}
	}
	openTofu := map[string]string{"TF_ACC_TERRAFORM_PATH": tofu, "TF_ACC_PROVIDER_HOST": openTofuRegistry}

	for name, tc := range map[string]struct {
		env  map[string]string
		path map[string]string
		want map[string]string
	}{
		"only OpenTofu is installed": {
			env:  map[string]string{"TF_ACC": "1"},
			path: map[string]string{"tofu": tofu},
			want: openTofu,
		},
		"OpenTofu's registry named by the caller is kept": {
			env:  map[string]string{"TF_ACC": "1", "TF_ACC_PROVIDER_HOST": openTofuRegistry},
			path: map[string]string{"tofu": tofu},
			want: map[string]string{"TF_ACC_TERRAFORM_PATH": tofu},
		},
		"OpenTofu's registry with a trailing slash is kept": {
			env:  map[string]string{"TF_ACC": "1", "TF_ACC_PROVIDER_HOST": openTofuRegistry + "/"},
			path: map[string]string{"tofu": tofu},
			want: map[string]string{"TF_ACC_TERRAFORM_PATH": tofu},
		},
		"Terraform's registry is the caller's choice": {
			env:  map[string]string{"TF_ACC": "1", "TF_ACC_PROVIDER_HOST": "registry.terraform.io"},
			path: map[string]string{"tofu": tofu},
		},
		"Terraform's registry with a trailing slash is the caller's choice": {
			env:  map[string]string{"TF_ACC": "1", "TF_ACC_PROVIDER_HOST": "registry.terraform.io/"},
			path: map[string]string{"tofu": tofu},
		},
		"any other registry is the caller's choice": {
			env:  map[string]string{"TF_ACC": "1", "TF_ACC_PROVIDER_HOST": "registry.example.com"},
			path: map[string]string{"tofu": tofu},
		},
		"a unit run starts no CLI": {
			path: map[string]string{"tofu": tofu},
		},
		"an explicit path is the caller's choice": {
			env:  map[string]string{"TF_ACC": "1", "TF_ACC_TERRAFORM_PATH": terraform},
			path: map[string]string{"tofu": tofu},
		},
		"an explicit version is the caller's choice": {
			env:  map[string]string{"TF_ACC": "1", "TF_ACC_TERRAFORM_VERSION": "1.17.3"},
			path: map[string]string{"tofu": tofu},
		},
		"the harness finds terraform itself": {
			env:  map[string]string{"TF_ACC": "1"},
			path: map[string]string{"terraform": terraform},
		},
		"terraform still wins where both are installed": {
			env:  map[string]string{"TF_ACC": "1"},
			path: map[string]string{"terraform": terraform, "tofu": tofu},
		},
		"nothing is installed": {
			env: map[string]string{"TF_ACC": "1"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			getenv := func(key string) string { return tc.env[key] }
			if got := installedCLI(getenv, onPath(tc.path)); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}

	t.Run("a relative result is made absolute", func(t *testing.T) {
		getenv := func(key string) string { return map[string]string{"TF_ACC": "1"}[key] }
		got := installedCLI(getenv, onPath(map[string]string{"tofu": filepath.Join("bin", "tofu")}))
		if !filepath.IsAbs(got["TF_ACC_TERRAFORM_PATH"]) {
			t.Errorf("got %q, want an absolute path", got["TF_ACC_TERRAFORM_PATH"])
		}
	})
}
