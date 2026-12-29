package provider

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const homeTeamID = "00000000-0000-4000-8000-000000000022"

func TestAccHomeLifecycle(t *testing.T) {
	for _, scope := range []string{"team", "workspace"} {
		t.Run(scope, func(t *testing.T) {
			mock := newLinearMock()
			mock.seedSingleton("organization", map[string]any{"id": "workspace"})
			mock.seed("team", homeTeamID, map[string]any{"name": "Platform"})
			srv := mock.server(t)
			section := "linear_" + scope + "_resource_section.guide"
			pin := "linear_" + scope + "_pinned_resource.doc"
			config := func(title string, card bool) string {
				team, order := "", ""
				if scope == "team" {
					team = fmt.Sprintf("team_id = %q", homeTeamID)
				}
				if card {
					order = "card_sort_order = 3"
				}
				return providerConfig(srv.URL) + fmt.Sprintf(`
resource "linear_%[1]s_resource_section" "guide" {
  %[2]s
  title = %[3]q
  sort_order = 5
}
resource "linear_%[1]s_pinned_resource" "doc" {
  %[2]s
  document_id = "00000000-0000-4000-8000-000000000033"
  section_id = linear_%[1]s_resource_section.guide.id
  show_as_card = %[4]t
  %[5]s
}
`, scope, team, title, card, order)
			}
			current := config("Links", false)
			importStep := func(address string) resource.TestStep {
				step := resource.TestStep{ResourceName: address, Config: current, ImportState: true, ImportStateVerify: true}
				if scope == "team" {
					step.ImportStateIdFunc = func(state *terraform.State) (string, error) {
						entry := state.RootModule().Resources[address]
						return homeTeamID + ":" + entry.Primary.ID, nil
					}
				}
				return step
			}
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: protoV6ProviderFactories,
				Steps: []resource.TestStep{
					{Config: config("Guide", true), Check: resource.ComposeAggregateTestCheckFunc(
						resource.TestCheckResourceAttr(section, "is_default", "false"),
						resource.TestCheckResourceAttr(pin, "card_sort_order", "3"),
						resource.TestCheckResourceAttrPair(pin, "section_id", section, "id"),
					)},
					{Config: current, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(section, plancheck.ResourceActionUpdate),
						plancheck.ExpectResourceAction(pin, plancheck.ResourceActionUpdate),
					}}, Check: resource.ComposeAggregateTestCheckFunc(
						resource.TestCheckResourceAttr(section, "title", "Links"),
						resource.TestCheckResourceAttr(pin, "show_as_card", "false"),
						resource.TestCheckNoResourceAttr(pin, "card_sort_order"),
					)},
					{Config: current, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}},
					importStep(section), importStep(pin),
				},
			})
			if mock.count(scope+"ResourceSection") != 0 || mock.count(scope+"PinnedResource") != 0 {
				t.Fatal("home resources left after destroy")
			}
			changes := mock.updateInputs(scope + "PinnedResource")
			if len(changes) != 1 || len(changes[0]) != 2 || changes[0]["showAsCard"] != false || changes[0]["cardSortOrder"] != nil {
				t.Errorf("unexpected pin mutations: %#v", changes)
			}
		})
	}
}

func TestHomeSectionGuards(t *testing.T) {
	h := homeCollection{}
	for _, body := range []string{
		`{"data":{"organization":{"id":"w"},"workspaceResourceSections":[{"id":"s","isDefault":true}]}}`,
		`{"data":{"organization":{"id":"w"},"workspaceResourceSections":[{"id":"s"}]}}`,
		`{"data":{"organization":{"id":"w"},"workspaceResourceSections":[null]}}`,
		`{"data":{"organization":{"id":"w"},"workspaceResourceSections":null}}`,
		`{"data":{}}`,
		`{"errors":[{"message":"access denied"}]}`,
	} {
		c := graphqlServer(t, func(mockRequest) string { return body })
		if _, err := h.find(t.Context(), c, "w", "s"); err == nil || errors.Is(err, errConfirmedAbsent) {
			t.Errorf("default or incomplete list accepted as safe: %s (%v)", body, err)
		}
	}
	c := graphqlServer(t, func(req mockRequest) string {
		if mockOperationName(req.Query) == "homeWorkspaceAccess" {
			return `{"data":{"viewer":{"id":"v","active":true,"admin":true,"owner":false,"organization":{"id":"w"}}}}`
		}
		return `{"data":{"organization":{"id":"w"},"workspaceResourceSections":[]}}`
	})
	if _, err := h.find(t.Context(), c, "w", "s"); !errors.Is(err, errConfirmedAbsent) {
		t.Fatalf("missing section returned %v", err)
	}
}

func TestHomeSectionDeleteChecksUnmanagedPins(t *testing.T) {
	for _, tc := range []struct {
		name string
		row  string
		safe bool
	}{
		{"ordinary", `{"id":"p","document":{"id":"d"},"entityExternalLink":null,"section":{"id":"s"},"showAsCard":false,"sortOrder":1,"cardSortOrder":null}`, false},
		{"card", `{"id":"p","document":{"id":"d"},"entityExternalLink":null,"section":{"id":"s"},"showAsCard":true,"sortOrder":1,"cardSortOrder":1}`, true},
		{"another section", `{"id":"p","document":null,"entityExternalLink":{"id":"l"},"section":{"id":"other"},"showAsCard":false,"sortOrder":1,"cardSortOrder":null}`, true},
		{"unknown target", `{"id":"p","document":null,"entityExternalLink":null,"section":{"id":"s"},"showAsCard":false,"sortOrder":1,"cardSortOrder":null}`, false},
		{"partial", `{"id":"p"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := graphqlServer(t, func(req mockRequest) string {
				if !strings.HasPrefix(req.Query, "query workspacePinnedResources ") {
					t.Errorf("unexpected operation: %s", req.Query)
				}
				return `{"data":{"workspacePinnedResources":[` + tc.row + `]}}`
			})
			err := (homeCollection{}).checkSectionPins(t.Context(), c, "", "s")
			if (err == nil) != tc.safe {
				t.Errorf("safe = %v, error = %v", tc.safe, err)
			}
		})
	}
}

func TestPinValidationAndSectionClear(t *testing.T) {
	id := types.StringValue("id")
	for _, m := range []homePinModel{
		{},
		{DocumentID: id, ExternalLinkID: id},
		{ExternalLinkID: id, ShowAsCard: types.BoolValue(true)},
	} {
		if !m.validate(t.Context()).HasError() {
			t.Errorf("invalid pin accepted: %+v", m)
		}
	}
	m := homePinModel{DocumentID: id, SectionID: types.StringValue(""), EffectiveSectionID: types.StringUnknown()}
	in := m.input(t.Context(), true)
	if value, ok := in["sectionId"]; !ok || value != nil {
		t.Fatalf("no explicit clear: %v", in)
	}
	if err := m.decode(t.Context(), json.RawMessage(`{"id":"p","document":{"id":"id"},"entityExternalLink":null,"section":{"id":"top"},"showAsCard":false,"sortOrder":1,"cardSortOrder":null}`)); err != nil {
		t.Fatal(err)
	}
	if !m.SectionID.Equal(types.StringValue("")) || m.EffectiveSectionID.ValueString() != "top" {
		t.Fatalf("unexpected automatic placement: %+v", m)
	}
}

func TestAccIntegrationTemplateAssociation(t *testing.T) {
	mock := newLinearMock()
	srv := mock.server(t)
	mock.seed("integration", "service", map[string]any{})
	mock.seed("template", "sample", map[string]any{})
	config := func(channel string) string {
		return providerConfig(srv.URL) + fmt.Sprintf(`
resource "linear_integration_template" "link" {
  integration_id = "service"
  template_id = "sample"
  foreign_entity_id = %q
}
`, channel)
	}
	const address = "linear_integration_template.link"
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config("channel-a")},
			{Config: config("channel-b"), ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
				plancheck.ExpectResourceAction(address, plancheck.ResourceActionDestroyBeforeCreate),
			}}},
			{Config: config("channel-b"), ResourceName: address, ImportState: true, ImportStateVerify: true},
		},
	})
	if mock.count("integrationTemplate") != 0 || mock.count("integration") != 1 || mock.count("template") != 1 {
		t.Fatal("destroy must remove only the link")
	}
}
