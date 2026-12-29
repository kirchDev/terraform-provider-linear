package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"

	"github.com/kirchDev/terraform-provider-linear/internal/client"
)

// SDK 102 stopped publishing a number of internal fields. Retain the old HCL
// surface for installations that still accept them, without making ordinary
// reads or mutation selections depend on their availability.
var internalTeamInputs = map[string]string{
	"inheritProductIntelligenceScope":      "inherit_product_intelligence_scope",
	"productIntelligenceScope":             "product_intelligence_scope",
	"inheritWorkflowStatuses":              "inherit_workflow_statuses",
	"inheritSlackAutoCreateProjectChannel": "inherit_slack_auto_create_project_channel",
	"slackAutoCreateProjectChannel":        "slack_auto_create_project_channel",
}

var internalWorkspaceInputs = map[string]string{
	"workingDays":                   "working_days",
	"generatedUpdatesEnabled":       "generated_updates_enabled",
	"aiAddonEnabled":                "ai_addon_enabled",
	"aiTelemetryEnabled":            "ai_telemetry_enabled",
	"agentAutomationEnabled":        "agent_automation_enabled",
	"codeIntelligenceEnabled":       "code_intelligence_enabled",
	"codeIntelligenceRepository":    "code_intelligence_repository",
	"codingAgentEnabled":            "coding_agent_enabled",
	"linearAgentEnabled":            "linear_agent_enabled",
	"slackProjectChannelsEnabled":   "slack_project_channels_enabled",
	"slackAutoCreateProjectChannel": "slack_auto_create_project_channel",
	"codingAgentSettings":           "coding_agent_settings_json",
	"linearAgentSettings":           "linear_agent_settings_json",
	"ipRestrictions":                "ip_restrictions_json",
	"customersEnabled":              "customers_enabled",
	"customersConfiguration":        "customers_configuration_json",
	"themeSettings":                 "theme_settings_json",
	"slaEnabled":                    "sla_enabled",
}

const legacyInputWarning = "Linear no longer publishes this input. Remove it from configuration and manage it in Linear if the API rejects it."

func markLegacyInputs(s *schema.Schema, inputs map[string]string) {
	for _, name := range inputs {
		switch a := s.Attributes[name].(type) {
		case schema.BoolAttribute:
			a.DeprecationMessage = legacyInputWarning
			s.Attributes[name] = a
		case schema.StringAttribute:
			a.DeprecationMessage = legacyInputWarning
			s.Attributes[name] = a
		case schema.ListAttribute:
			a.DeprecationMessage = legacyInputWarning
			s.Attributes[name] = a
		}
	}
}

// A validation rejection happens before execution. Permission failures,
// missing objects and partial responses are never a reason to suppress errors.
func schemaRejection(err error) bool {
	var api *client.APIError
	if !errors.As(err, &api) || len(api.Errors) == 0 || api.Partial ||
		(api.StatusCode != http.StatusOK && api.StatusCode != http.StatusBadRequest) {
		return false
	}
	for _, ge := range api.Errors {
		code := ge.Extension["code"]
		if len(ge.Path) != 0 || (code != nil && code != "GRAPHQL_VALIDATION_FAILED") {
			return false
		}
		switch ge.Extension["type"] {
		case nil, "", "graphql error":
			// Linear uses this generic type for GraphQL failures. Only the
			// validation code establishes a rejection before execution.
			if code != "GRAPHQL_VALIDATION_FAILED" {
				return false
			}
		case "GraphQLValidationError", "GRAPHQL_VALIDATION_FAILED":
			// Keep accepting explicit validation types without a code.
		default:
			return false
		}
		if status := ge.Extension["statusCode"]; status != nil && status != float64(http.StatusBadRequest) {
			return false
		}
		if raw, present := ge.Extension["http"]; present {
			info, ok := raw.(map[string]any)
			if !ok || info["status"] != float64(http.StatusBadRequest) {
				return false
			}
		}
	}
	return true
}

// Mutations are never retried with a smaller input. That would silently
// discard configuration, and could create an intended private team in public.
func explainCompatibilityError(err error, op string, vars map[string]any) error {
	if !schemaRejection(err) {
		return err
	}
	in, _ := vars["input"].(map[string]any)
	var inputs map[string]string
	switch op {
	case "teamCreate", "teamUpdate":
		if op == "teamCreate" && in["private"] == true {
			return fmt.Errorf("%w. Linear no longer publishes TeamCreateInput.private. Create the private team in Linear and import its UUID. No public creation was attempted", err)
		}
		inputs = internalTeamInputs
	case "organizationUpdate":
		inputs = internalWorkspaceInputs
	case "teamMembershipCreate", "teamMembershipUpdate":
		inputs = map[string]string{"owner": "owner"}
	}
	var names []string
	for key, name := range inputs {
		if _, ok := in[key]; ok {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return err
	}
	slices.Sort(names)
	return fmt.Errorf("%w. This request included inputs missing from Linear's public schema (%s). Manage unsupported settings in Linear and remove those arguments from the configuration. The write was not retried", err, strings.Join(names, ", "))
}

// Only request an internal field when it already has a value in configuration
// or state. Omitting these settings in a new resource uses the public API only.
func compatibilityFields(values map[string]attr.Value) string {
	var fields []string
	for field, v := range values {
		if !v.IsNull() && !v.IsUnknown() {
			fields = append(fields, field)
		}
	}
	slices.Sort(fields)
	return strings.Join(fields, " ")
}

// A saved plan is expanded in a fresh provider process. Record the exact
// rejected selection with the resource, without any setting values. The client
// cache only avoids repeating an invalid read in the current process.
const unavailableKey = "linear_unavailable_fields_v1"

type unavailableFields string

type privateState interface {
	GetKey(context.Context, string) ([]byte, diag.Diagnostics)
	SetKey(context.Context, string, []byte) diag.Diagnostics
}

func (fields unavailableFields) save(ctx context.Context, data privateState, diags *diag.Diagnostics) {
	if diags.HasError() {
		return
	}
	var value []byte
	if fields != "" {
		value, _ = json.Marshal(fields) // A string is always valid JSON after encoding.
	} else {
		previous, d := data.GetKey(ctx, unavailableKey)
		diags.Append(d...)
		if d.HasError() || len(previous) == 0 {
			return
		}
	}
	// A successful read with no fallback clears any previous marker.
	diags.Append(data.SetKey(ctx, unavailableKey, value)...)
}

func readCompatible(c *client.Client, fields, extra string, fetch func(string) (json.RawMessage, error), diags *diag.Diagnostics) (json.RawMessage, unavailableFields, error) {
	read := func(selection string) (json.RawMessage, error) {
		raw, err := fetch(selection)
		if err != nil {
			return nil, err
		}
		if err := checkResourceFields(raw, selection); err != nil {
			return nil, err
		}
		return raw, nil
	}
	if extra == "" {
		raw, err := read(fields)
		return raw, "", err
	}
	combined := fields + " " + extra
	if !c.RejectedSelection(combined) {
		raw, err := read(combined)
		if !schemaRejection(err) {
			return raw, "", err
		}
	}

	// Do not cache failures in the public query itself. An unrelated error
	// must be returned and must never suppress future compatibility reads.
	raw, err := read(fields)
	if err != nil {
		return nil, "", err
	}
	if c.RejectSelection(combined) {
		diags.AddWarning("Linear no longer exposes legacy settings",
			"Refreshing public fields only. Drift cannot be verified for "+extra+". "+
				"The plan drops previously stored values for unconfigured fields without sending a reset to Linear. Explicit configuration is retained.")
	}
	return raw, unavailableFields(extra), nil
}

type compatibilityModel interface{ legacyValues() map[string]attr.Value }

func rejectedFields(ctx context.Context, data privateState, diags *diag.Diagnostics) string {
	if data == nil {
		return ""
	}
	raw, d := data.GetKey(ctx, unavailableKey)
	diags.Append(d...)
	var selection string
	if d.HasError() || len(raw) == 0 || json.Unmarshal(raw, &selection) != nil {
		return ""
	}
	return selection
}

func legacyFields(model any) string {
	if m, ok := model.(compatibilityModel); ok {
		return compatibilityFields(m.legacyValues())
	}
	return ""
}

// A rejected selection can hide drift on a field that is readable on its
// own. Dropping a sibling during apply must not introduce a value the plan
// could not see. Check changed settings and all public fields immediately.
// The next refresh checks the retained settings with the smaller selection.
func updateLegacyFields(ctx context.Context, data privateState, prior, plan any, diags *diag.Diagnostics) string {
	next, ok := plan.(compatibilityModel)
	if !ok {
		return ""
	}
	selection := next.legacyValues()
	previous, ok := prior.(compatibilityModel)
	if !ok {
		return compatibilityFields(selection)
	}
	before := previous.legacyValues()
	dropping := false
	for field, old := range before {
		if !old.IsNull() && !old.IsUnknown() && selection[field].IsNull() {
			dropping = true
			break
		}
	}
	if !dropping || rejectedFields(ctx, data, diags) != compatibilityFields(before) {
		return compatibilityFields(selection)
	}

	var deferred []string
	for field, value := range selection {
		if !value.IsNull() && !value.IsUnknown() && value.Equal(before[field]) {
			deferred = append(deferred, field)
			delete(selection, field)
		}
	}
	if len(deferred) != 0 {
		slices.Sort(deferred)
		diags.AddWarning("Check retained Linear settings on the next plan",
			"Linear rejected the previous field selection. This update keeps the planned values for "+strings.Join(deferred, ", ")+
				" without verifying them. Run a fresh plan to check for drift before changing these settings.")
	}
	return compatibilityFields(selection)
}

// After a verified fallback, remove stale unconfigured values from the plan
// only. Sending null to the API could reset settings the practitioner no
// longer manages. The regular input builders omit these null attributes.
func forgetUnavailable(ctx context.Context, prior, config compatibilityModel, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() || req.State.Raw.IsNull() {
		return
	}
	unavailable := rejectedFields(ctx, req.Private, &resp.Diagnostics)
	if unavailable == "" {
		return
	}
	resp.Diagnostics.Append(req.State.Get(ctx, prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	values := prior.legacyValues()
	if unavailable != compatibilityFields(values) {
		return
	}
	resp.Diagnostics.Append(req.Config.Get(ctx, config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	for field, current := range config.legacyValues() {
		if !current.IsNull() || values[field].IsNull() || values[field].IsUnknown() {
			continue
		}
		key, _, _ := strings.Cut(field, " ")
		name := internalWorkspaceInputs[key]
		if name == "" {
			name = internalTeamInputs[key]
		}
		switch key {
		case "joinByDefault":
			name = "join_by_default"
		case "restrictAgentInvocationToMembers":
			name = "restrict_agent_invocation_to_members"
		}
		if name != "" {
			resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root(name), current)...)
		}
	}
}

// GraphQL returns an explicit null when a selected nullable field is cleared.
// A field we could not select must instead keep the last known value.
func legacyValue[T attr.Value](fields map[string]json.RawMessage, name string, previous, current T) T {
	if _, ok := fields[name]; ok {
		return current
	}
	if !previous.IsUnknown() {
		return previous
	}
	var zero T
	return zero
}
