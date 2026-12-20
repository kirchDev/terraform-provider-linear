package provider

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// The view round-trip is the test that matters most in this provider. Linear
// normalises filterData server-side, so the JSON coming back is not the JSON
// that went out. If filter_json compared byte for byte, every plan after the
// first would show a diff — which is exactly what stalled the upstream pull
// request for views. The mock re-serialises JSON on the way in to reproduce
// that, and the assertion below is that the plan is nevertheless empty.
func TestAccCustomView_filterRoundTrip(t *testing.T) {
	mock := newLinearMock()
	srv := mock.server(t)

	// Written with the keys out of alphabetical order and with nesting, so the
	// mock's re-serialisation genuinely changes the bytes.
	const config = `
resource "linear_custom_view" "test" {
  name        = "In Review"
  description = "Everything waiting on a reviewer"
  shared      = true

  filter_json = jsonencode({
    state  = { type = { eq = "started" } }
    labels = { some = { name = { eq = "ai" } } }
    assignee = { null = false }
  })
}
`

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: providerConfig(srv.URL) + config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("linear_custom_view.test", "id"),
					resource.TestCheckResourceAttr("linear_custom_view.test", "name", "In Review"),
					resource.TestCheckResourceAttr("linear_custom_view.test", "shared", "true"),
				),
			},
			{
				// The refresh-and-plan the framework runs here is the actual
				// assertion: a semantic comparison keeps it empty, a byte
				// comparison would not.
				Config: providerConfig(srv.URL) + config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectEmptyPlan(),
					},
				},
			},
			{
				ResourceName:      "linear_custom_view.test",
				ImportState:       true,
				ImportStateVerify: true,
				Config:            providerConfig(srv.URL) + config,
			},
		},
	})
}

// A view whose filter changes should update in place rather than being
// replaced, and the new filter should be what comes back.
func TestAccCustomView_updateFilter(t *testing.T) {
	mock := newLinearMock()
	srv := mock.server(t)

	view := func(labelName string) string {
		return fmt.Sprintf(`
resource "linear_custom_view" "test" {
  name = "In Review"

  filter_json = jsonencode({
    labels = { some = { name = { eq = %q } } }
  })
}
`, labelName)
	}

	var firstID string

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: providerConfig(srv.URL) + view("ai"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrWith("linear_custom_view.test", "id", func(v string) error {
						firstID = v
						return nil
					}),
				),
			},
			{
				Config: providerConfig(srv.URL) + view("infra"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrWith("linear_custom_view.test", "id", func(v string) error {
						if v != firstID {
							return fmt.Errorf("view was replaced (%s → %s); a filter change is an in-place update", firstID, v)
						}
						return nil
					}),
					resource.TestCheckResourceAttrWith("linear_custom_view.test", "filter_json", func(v string) error {
						if !strings.Contains(v, "infra") {
							return fmt.Errorf("filter_json did not pick up the new label: %s", v)
						}
						return nil
					}),
				),
			},
		},
	})

	// resource.Test destroys everything at the end of the case, so what is left
	// upstream says whether the update replaced the view behind a delete or
	// really did update it in place.
	if got := mock.count("customView"); got != 0 {
		t.Errorf("mock still holds %d views after destroy, want 0", got)
	}
}

// Destroying the resource has to actually delete it upstream — and a resource
// deleted outside Terraform has to leave state on the next refresh rather than
// failing the plan.
func TestAccCustomView_destroyAndDriftRemoval(t *testing.T) {
	mock := newLinearMock()
	srv := mock.server(t)

	const config = `
resource "linear_custom_view" "test" {
  name        = "Scratch"
  filter_json = jsonencode({ state = { type = { eq = "backlog" } } })
}
`

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: providerConfig(srv.URL) + config},
			{
				// Delete it behind Terraform's back. Linear reports the missing
				// entity as EntityNotFoundError inside an HTTP 200; the refresh has
				// to read that as "gone" and plan a create, not error out.
				PreConfig: func() {
					mock.mu.Lock()
					mock.entities["customView"] = map[string]map[string]any{}
					mock.mu.Unlock()
				},
				Config: providerConfig(srv.URL) + config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("linear_custom_view.test", plancheck.ResourceActionCreate),
					},
				},
			},
		},
	})

	if got := mock.count("customView"); got != 0 {
		t.Errorf("mock still holds %d views after destroy, want 0", got)
	}
}

// Linear keeps a filter's keys in an order of its own, and jsonencode sorts
// them. An import puts Linear's bytes into state, so the configuration differs
// from state in formatting alone — and the plan has to be empty. model_name is
// what used to break it: keepJSON kept the filter, but the framework had already
// marked the read-only attribute beside it unknown, which planned an update that
// no apply could ever settle.
//
// Seeded and imported rather than created: a create leaves the configuration's
// own bytes in state, and then there is no difference to survive.
func TestAccCustomView_importedFilterInAnotherKeyOrder(t *testing.T) {
	mock := newLinearMock()
	srv := mock.server(t)
	seedCustomView(mock)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			importCustomView(srv.URL),
			{
				Config: providerConfig(srv.URL) + importedView("In Review", importedFilter),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectEmptyPlan(),
					},
				},
			},
			{
				// Another attribute changing is no reason for it to move either.
				Config: providerConfig(srv.URL) + importedView("Waiting on review", importedFilter),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("linear_custom_view.test", plancheck.ResourceActionUpdate),
						plancheck.ExpectKnownValue("linear_custom_view.test",
							tfjsonpath.New("model_name"), knownvalue.StringExact("Issue")),
					},
				},
			},
		},
	})

	if got := len(mock.updateInputs("customView")); got != 1 {
		t.Errorf("want one update, the rename — got %d", got)
	}
}

// The other half: Linear derives model_name from the filter, so once the filter
// really changes the value is Linear's to give, and the plan must not promise
// the old one.
func TestAccCustomView_changedFilterRecomputesModelName(t *testing.T) {
	for name, filter := range map[string]string{
		"another value": `filter_json = jsonencode({
    labels = { some = { name = { eq = "infra" } } }
    state  = { type = { eq = "started" } }
  })`,
		"another filter attribute": `project_filter_json = jsonencode({ name = { eq = "Infra" } })`,
	} {
		t.Run(name, func(t *testing.T) {
			mock := newLinearMock()
			srv := mock.server(t)
			seedCustomView(mock)

			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: protoV6ProviderFactories,
				Steps: []resource.TestStep{
					importCustomView(srv.URL),
					{
						Config: providerConfig(srv.URL) + importedView("In Review", filter),
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PreApply: []plancheck.PlanCheck{
								plancheck.ExpectResourceAction("linear_custom_view.test", plancheck.ResourceActionUpdate),
								plancheck.ExpectUnknownValue("linear_custom_view.test", tfjsonpath.New("model_name")),
							},
						},
					},
				},
			})
		})
	}
}

const customViewID = "00000000-0000-4000-8000-0000000000aa"

// importedFilter is the document seedCustomView stores, as a configuration
// writes it.
const importedFilter = `filter_json = jsonencode({
    labels = { some = { name = { eq = "ai" } } }
    state  = { type = { eq = "started" } }
  })`

func importedView(name, filter string) string {
	return fmt.Sprintf(`
resource "linear_custom_view" "test" {
  name   = %q
  shared = true

  %s
}
`, name, filter)
}

// seedCustomView stores a view the way Linear holds one. The filter is raw
// bytes: a map would come back sorted, which is the order jsonencode writes too.
func seedCustomView(mock *linearMock) {
	mock.seed("customView", customViewID, map[string]any{
		"name":       "In Review",
		"shared":     true,
		"modelName":  "Issue",
		"filterData": json.RawMessage(`{"state":{"type":{"eq":"started"}},"labels":{"some":{"name":{"eq":"ai"}}}}`),
	})
}

func importCustomView(endpoint string) resource.TestStep {
	return resource.TestStep{
		Config:             providerConfig(endpoint) + importedView("In Review", importedFilter),
		ResourceName:       "linear_custom_view.test",
		ImportState:        true,
		ImportStateId:      customViewID,
		ImportStatePersist: true,
	}
}
