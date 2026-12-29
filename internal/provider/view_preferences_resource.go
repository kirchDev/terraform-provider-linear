package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/kirchDev/terraform-provider-linear/internal/client"
)

// View preferences are how a custom view remembers its layout, grouping and
// ordering. Two things about the API shape this resource:
//
//  1. There is no top-level viewPreferences(id:) query. The only way back to
//     them is through the view — customView(id:).organizationViewPreferences —
//     so this resource is anchored to a custom view and takes custom_view_id as
//     a required, replace-forcing attribute. Linear can attach preferences to a
//     team, project or label as well; those have no read path, so they are out
//     of scope rather than half-supported.
//
//  2. preferences goes in as a JSONObject but comes back as ViewPreferencesValues,
//     a typed object with over 250 fields. Selecting all of them would flood
//     state with nulls, so the read selects exactly the keys the configuration
//     sets. Before a replacement write, read all overrides and preserve the
//     ones outside our prior and planned keys. Only managed keys enter state.

var (
	_ resource.Resource                = (*viewPreferencesResource)(nil)
	_ resource.ResourceWithConfigure   = (*viewPreferencesResource)(nil)
	_ resource.ResourceWithImportState = (*viewPreferencesResource)(nil)
)

// NewViewPreferencesResource returns a new linear_view_preferences resource.
func NewViewPreferencesResource() resource.Resource {
	return &viewPreferencesResource{}
}

type viewPreferencesResource struct {
	client *client.Client
}

type viewPreferencesModel struct {
	ID              types.String         `tfsdk:"id"`
	CustomViewID    types.String         `tfsdk:"custom_view_id"`
	ViewType        types.String         `tfsdk:"view_type"`
	Type            types.String         `tfsdk:"type"`
	PreferencesJSON jsontypes.Normalized `tfsdk:"preferences_json"`
	InsightsJSON    jsontypes.Normalized `tfsdk:"insights_json"`
}

func (r *viewPreferencesResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_view_preferences"
}

func (r *viewPreferencesResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages the workspace-wide display preferences of a Linear custom view — its " +
			"layout, grouping, ordering and which columns are shown.\n\n" +
			"The preferences object has over 250 fields whose set follows what Linear's UI offers, so it goes " +
			"through as JSON rather than typed HCL. Only the keys the configuration sets are read back, so drift " +
			"is reported for the preferences under management and no others. Updates and destroy preserve other display overrides. " +
			"Changing display settings requires GraphQL introspection so Linear’s full replacement input includes those overrides. " +
			"Destroy deletes the record only when no other overrides remain. This can also clear insight defaults that Linear does not return. Import existing preferences " +
			"using the custom view UUID before applying. Linear would otherwise replace the record.\n\n" +
			"```terraform\n" +
			"resource \"linear_view_preferences\" \"in_review\" {\n" +
			"  custom_view_id = linear_custom_view.in_review.id\n" +
			"  view_type      = \"customView\"\n\n" +
			"  preferences_json = jsonencode({\n" +
			"    layout       = \"board\"\n" +
			"    issueGrouping = \"assignee\"\n" +
			"    viewOrdering = \"priority\"\n" +
			"  })\n" +
			"}\n" +
			"```",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "UUID of the view preferences.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"custom_view_id": schema.StringAttribute{
				MarkdownDescription: "UUID of the `linear_custom_view` these preferences belong to. Changing it " +
					"replaces the resource — Linear's `viewPreferencesUpdate` only takes the preferences themselves.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"view_type": schema.StringAttribute{
				MarkdownDescription: "Which Linear view surface the preferences apply to, e.g. `customView`, " +
					"`board`, `project`, `cycle`. Changing it replaces the resource.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"type": schema.StringAttribute{
				MarkdownDescription: "Scope of the preferences. Only `organization` — workspace-wide preferences — " +
					"is managed here; per-user preferences are personal state, not configuration.",
				Computed:      true,
				PlanModifiers: keepString(),
			},
			"insights_json": schema.StringAttribute{
				MarkdownDescription: "**Write-only** default insight parameters as a JSON object. Linear does not return these settings. " +
					"Removing the argument leaves the existing values in place.",
				Optional: true, CustomType: jsontypes.NormalizedType{}, PlanModifiers: keepJSON(),
			},
			"preferences_json": schema.StringAttribute{
				MarkdownDescription: "Display preferences as a JSON object, e.g. " +
					"`jsonencode({ layout = \"board\", issueGrouping = \"assignee\" })`. Keys are Linear's own " +
					"`ViewPreferencesValues` field names. Label group columns are arrays of `{ id, active }` objects. " +
					"Use `groupOrderingMode` and `timelineZoomScale` for current grouping and zoom settings. Compared semantically.",
				Required:      true,
				CustomType:    jsontypes.NormalizedType{},
				PlanModifiers: keepJSON(),
			},
		},
	}
}

func (r *viewPreferencesResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if c, ok := resourceClient(req, resp); ok {
		r.client = c
	}
}

func (r *viewPreferencesResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config viewPreferencesModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	keys, err := managedPreferenceKeys(config.PreferencesJSON)
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("preferences_json"), "Invalid Linear view preferences", err.Error())
		return
	}
	for _, key := range keys {
		var advice string
		switch key {
		case "projectGroupOrdering":
			advice = "Use groupOrderingMode instead."
		case "projectZoomLevel":
			advice = "Use timelineZoomScale instead."
		case "focusViewGrouping", "focusViewOrdering", "focusViewOrderingDirection":
			advice = "Linear no longer offers this setting. Remove the key."
		default:
			continue
		}
		resp.Diagnostics.AddAttributeWarning(path.Root("preferences_json"), "Deprecated Linear preference "+key, advice)
	}
	if !config.InsightsJSON.IsNull() && !config.InsightsJSON.IsUnknown() {
		var object map[string]json.RawMessage
		if err := json.Unmarshal([]byte(config.InsightsJSON.ValueString()), &object); err != nil || object == nil {
			resp.Diagnostics.AddAttributeError(path.Root("insights_json"), "Invalid Linear insights", "Expected a JSON object.")
		}
	}
}

func (m *viewPreferencesModel) input() (map[string]any, error) {
	in := map[string]any{}
	if err := putJSON(in, "preferences", m.PreferencesJSON, false); err != nil {
		return nil, err
	}
	if err := putJSON(in, "insights", m.InsightsJSON, false); err != nil {
		return nil, err
	}
	return in, nil
}

func (r *viewPreferencesResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan viewPreferencesModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// The create operation deletes conflicting records. Check for an existing
	// record and validate the user's selection before making the first write.
	existing, err := r.lookup(ctx, &plan)
	if err != nil {
		resp.Diagnostics.AddError("Unable to check Linear view preferences", err.Error())
		return
	}
	if existing != nil {
		resp.Diagnostics.AddError("Linear view preferences already exist", "Import the existing preferences using the custom view UUID to update them in place.")
		return
	}
	in, err := plan.input()
	if err != nil {
		resp.Diagnostics.AddError("Invalid Linear view preferences", err.Error())
		return
	}
	in["customViewId"] = plan.CustomViewID.ValueString()
	in["viewType"] = plan.ViewType.ValueString()
	in["type"] = "organization"
	const doc = `mutation viewPreferencesCreate($input: ViewPreferencesCreateInput!) {
		viewPreferencesCreate(input: $input) { success viewPreferences { id type viewType } }
	}`
	created, err := r.mutate(ctx, doc, map[string]any{"input": in}, "viewPreferencesCreate")
	if err != nil {
		resp.Diagnostics.AddError("Unable to create Linear view preferences", err.Error())
		return
	}
	plan.ID = types.StringValue(created.ID)
	plan.Type = types.StringValue(created.Type)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	if err := r.refresh(ctx, &plan); err != nil {
		resp.Diagnostics.AddError("Unable to verify created Linear view preferences", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *viewPreferencesResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	resp.State = req.State
	var state viewPreferencesModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.refresh(ctx, &state); err != nil {
		if errors.Is(err, errConfirmedAbsent) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Unable to read Linear view preferences", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *viewPreferencesResource) lookup(ctx context.Context, state *viewPreferencesModel) (*viewPreferencesPayload, error) {
	keys, err := managedPreferenceKeys(state.PreferencesJSON)
	if err != nil {
		return nil, err
	}
	return lookupViewPreferences(ctx, r.client, state, keys, "managedViewPreferences")
}

func lookupViewPreferences(ctx context.Context, c *client.Client, state *viewPreferencesModel, keys []string, operation string) (*viewPreferencesPayload, error) {
	selection := "id type viewType"
	if len(keys) > 0 {
		selection += " preferences { " + strings.Join(keys, " ") + " }"
	}
	doc := fmt.Sprintf("query %s($id: String!) {\n  customView(id: $id) {\n    id\n    organizationViewPreferences { %s }\n  }\n}", operation, selection)
	var data map[string]json.RawMessage
	if err := c.Query(ctx, doc, map[string]any{"id": state.CustomViewID.ValueString()}, &data); err != nil {
		return nil, err
	}
	var view map[string]json.RawMessage
	if err := decodeField(data, "customView", &view); err != nil {
		return nil, err
	}
	var viewID string
	if err := json.Unmarshal(view["id"], &viewID); err != nil || viewID == "" || viewID != state.CustomViewID.ValueString() {
		return nil, fmt.Errorf("the Linear API returned a different or incomplete custom view")
	}
	// This field is nullable in Linear's schema. Only an explicit null on
	// the expected view confirms there is no workspace preference.
	if string(view["organizationViewPreferences"]) == "null" {
		return nil, nil
	}
	var prefs viewPreferencesPayload
	if err := decodeField(view, "organizationViewPreferences", &prefs); err != nil {
		return nil, err
	}
	if prefs.ID == "" || prefs.Type != "organization" || prefs.ViewType == "" {
		return nil, fmt.Errorf("incomplete or unexpected organization preferences")
	}
	if id := state.ID.ValueString(); id != "" && prefs.ID != id {
		return nil, fmt.Errorf("view preferences changed identity from %q to %q. Check the replacement and import it explicitly", id, prefs.ID)
	}
	if want := state.ViewType.ValueString(); want != "" && prefs.ViewType != want {
		return nil, fmt.Errorf("the Linear API returned preferences for a different view type")
	}
	if len(keys) > 0 {
		var values map[string]json.RawMessage
		if err := json.Unmarshal(prefs.Preferences, &values); err != nil || values == nil {
			return nil, fmt.Errorf("view preference values were missing")
		}
		for _, selection := range keys {
			key, _, _ := strings.Cut(selection, " ")
			if _, ok := values[key]; !ok {
				return nil, fmt.Errorf("the Linear API omitted the %s display setting", key)
			}
		}
	}
	return &prefs, nil
}

func (r *viewPreferencesResource) refresh(ctx context.Context, state *viewPreferencesModel) error {
	prefs, err := r.lookup(ctx, state)
	if err != nil {
		return err
	}
	if prefs == nil {
		return confirmedAbsence("organizationViewPreferences")
	}
	state.ID = types.StringValue(prefs.ID)
	state.Type = types.StringValue(prefs.Type)
	state.ViewType = types.StringValue(prefs.ViewType)
	if len(prefs.Preferences) > 0 {
		state.PreferencesJSON = jsonAttr(prefs.Preferences)
	}
	return nil
}

func (r *viewPreferencesResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, prior viewPreferencesModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	in, err := plan.input()
	if err != nil {
		resp.Diagnostics.AddError("Invalid Linear view preferences", err.Error())
		return
	}
	before, err := prior.input()
	if err != nil {
		resp.Diagnostics.AddError("Invalid prior Linear view preferences", err.Error())
		return
	}
	changes := changedInput(in, before)
	if len(changes) > 0 {
		if _, ok := changes["preferences"]; ok {
			merged, changed, err := r.mergePreferences(ctx, &prior, changes["preferences"])
			if err != nil {
				resp.Diagnostics.AddError("Unable to preserve Linear view preferences", err.Error())
				return
			}
			if changed {
				changes["preferences"] = merged
			} else {
				delete(changes, "preferences")
			}
		} else if existing, err := r.lookup(ctx, &plan); err != nil || existing == nil {
			if err == nil {
				err = fmt.Errorf("preferences no longer exist. Refresh before applying")
			}
			resp.Diagnostics.AddError("Unable to check Linear view preferences", err.Error())
			return
		}
		if len(changes) > 0 {
			if err := r.update(ctx, plan.ID.ValueString(), changes); err != nil {
				resp.Diagnostics.AddError("Unable to update Linear view preferences", err.Error())
				return
			}
		}
	}
	if err := r.refresh(ctx, &plan); err != nil {
		resp.Diagnostics.AddError("Unable to verify Linear view preferences", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *viewPreferencesResource) update(ctx context.Context, id string, input map[string]any) error {
	const doc = `mutation viewPreferencesUpdate($id: String!, $input: ViewPreferencesUpdateInput!) {
		viewPreferencesUpdate(id: $id, input: $input) { success viewPreferences { id type viewType } }
	}`
	out, err := r.mutate(ctx, doc, map[string]any{"id": id, "input": input}, "viewPreferencesUpdate")
	if err != nil {
		return err
	}
	if out.ID != id {
		return fmt.Errorf("the Linear API updated a different view preference record")
	}
	return nil
}

// Unwrap the non-null and list wrappers returned by GraphQL introspection.
type preferenceFieldType struct {
	Kind   string               `json:"kind"`
	Name   string               `json:"name"`
	OfType *preferenceFieldType `json:"ofType"`
}

// Discover the selectable keys for the endpoint used by this provider.
// Full replacement writes also read deprecated overrides so that importing a
// subset of preferences does not silently remove old UI settings.
func viewPreferenceFields(ctx context.Context, c *client.Client, includeDeprecated bool) (map[string]bool, []string, error) {
	operation := "viewPreferenceFields"
	if includeDeprecated {
		operation = "viewPreferenceFieldsForMerge"
	}
	doc := `query ` + operation + `($includeDeprecated: Boolean!) {
        __type(name: "ViewPreferencesValues") {
            fields(includeDeprecated: $includeDeprecated) {
                name
                type { kind name ofType { kind name ofType { kind name ofType { kind name } } } }
            }
        }
    }`
	var data struct {
		Type struct {
			Fields []struct {
				Name string               `json:"name"`
				Type *preferenceFieldType `json:"type"`
			} `json:"fields"`
		} `json:"__type"`
	}
	if err := c.Query(ctx, doc, map[string]any{"includeDeprecated": includeDeprecated}, &data); err != nil {
		return nil, nil, fmt.Errorf("unable to enumerate display fields from the schema: %w", err)
	}
	names := map[string]bool{}
	keys := make([]string, 0, len(data.Type.Fields))
	for _, f := range data.Type.Fields {
		if !isGraphQLFieldName(f.Name) || strings.HasPrefix(f.Name, "__") || names[f.Name] {
			return nil, nil, fmt.Errorf("invalid display field in Linear schema")
		}
		typ := f.Type
		for typ != nil && (typ.Kind == "NON_NULL" || typ.Kind == "LIST") {
			typ = typ.OfType
		}
		if typ == nil || typ.Name == "" {
			return nil, nil, fmt.Errorf("the Linear API omitted the type of display field %s", f.Name)
		}
		switch typ.Kind {
		case "SCALAR", "ENUM":
			keys = append(keys, f.Name)
		case "OBJECT", "INTERFACE", "UNION":
			// A read-only inventory can omit a new object. A replacement
			// write cannot safely omit an existing override, even on destroy.
			known := typ.Kind == "OBJECT" && ((f.Name == "projectLabelGroupColumns" && typ.Name == "ViewPreferencesProjectLabelGroupColumn") ||
				(f.Name == "initiativeLabelGroupColumns" && typ.Name == "ViewPreferencesInitiativeLabelGroupColumn"))
			if !known {
				if includeDeprecated {
					return nil, nil, fmt.Errorf("cannot safely preserve the new composite display field %s (%s). Upgrade the provider before changing preferences", f.Name, typ.Name)
				}
				continue
			}
			keys = append(keys, preferenceSelection(f.Name))
		default:
			return nil, nil, fmt.Errorf("invalid type for display field %s", f.Name)
		}
		names[f.Name] = true
	}
	if len(keys) == 0 {
		return nil, nil, fmt.Errorf("the Linear API did not return the display preference schema")
	}
	sort.Strings(keys)
	return names, keys, nil
}

// ViewPreferencesUpdateInput.preferences replaces all display overrides. The
// set changes with Linear releases, so derive the selection from the endpoint
// at write time. A partial selection could erase settings added since release.
// A new composite field without a supported selection fails before mutation.
func (r *viewPreferencesResource) mergePreferences(ctx context.Context, prior *viewPreferencesModel, desired any) (map[string]any, bool, error) {
	names, keys, err := viewPreferenceFields(ctx, r.client, true)
	if err != nil {
		return nil, false, err
	}
	existing, err := lookupViewPreferences(ctx, r.client, prior, keys, "viewPreferencesForMerge")
	if err != nil {
		return nil, false, err
	}
	if existing == nil {
		return nil, false, confirmedAbsence("organizationViewPreferences")
	}
	var current map[string]any
	if err := json.Unmarshal(existing.Preferences, &current); err != nil {
		return nil, false, err
	}
	old := map[string]any{}
	if !prior.PreferencesJSON.IsNull() {
		if err := json.Unmarshal([]byte(prior.PreferencesJSON.ValueString()), &old); err != nil {
			return nil, false, err
		}
	}
	merged := map[string]any{}
	for name, value := range current {
		if value == nil {
			delete(current, name)
		} else if _, owned := old[name]; !owned {
			merged[name] = value
		}
	}
	managed, ok := desired.(map[string]any)
	if !ok {
		return nil, false, fmt.Errorf("display preferences must be a JSON object")
	}
	for name, value := range managed {
		if !names[name] {
			return nil, false, fmt.Errorf("unknown Linear display preference %q", name)
		}
		if value == nil {
			delete(merged, name)
		} else {
			merged[name] = value
		}
	}
	return merged, !reflect.DeepEqual(current, merged), nil
}

func (r *viewPreferencesResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state viewPreferencesModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if state.PreferencesJSON.IsNull() {
		resp.Diagnostics.AddWarning("Imported view preferences left in place", "No display keys have been managed since import.")
		return
	}
	others, changed, err := r.mergePreferences(ctx, &state, map[string]any{})
	if errors.Is(err, errConfirmedAbsent) {
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Unable to preserve Linear view preferences", err.Error())
		return
	}
	if len(others) > 0 {
		if changed {
			if err := r.update(ctx, state.ID.ValueString(), map[string]any{"preferences": others}); err != nil {
				resp.Diagnostics.AddError("Unable to remove managed Linear view preferences", err.Error())
				return
			}
		}
		resp.Diagnostics.AddWarning("Other Linear view settings retained", "Only managed display keys were removed. The shared preferences record and any insight defaults remain.")
		return
	}
	doc := "mutation viewPreferencesDelete($id: String!) {\n  viewPreferencesDelete(id: $id) { success }\n}"
	if _, err := mutationPayload(ctx, r.client, doc, map[string]any{"id": state.ID.ValueString()}, "viewPreferencesDelete"); err != nil {
		resp.Diagnostics.AddError("Unable to delete Linear view preferences", err.Error())
	}
}

// ImportState takes the custom view UUID, not the preferences UUID: the read
// path goes through the view, and the preferences id is only reachable from
// there. The preferences themselves come back empty on import, since there is no
// configuration yet to say which keys to select — the first plan fills them.
func (r *viewPreferencesResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("custom_view_id"), req, resp)
}

type viewPreferencesPayload struct {
	Preferences json.RawMessage `json:"preferences"`
	ID          string          `json:"id"`
	Type        string          `json:"type"`
	ViewType    string          `json:"viewType"`
}

func (r *viewPreferencesResource) mutate(ctx context.Context, doc string, vars map[string]any, op string) (*viewPreferencesPayload, error) {
	payload, err := mutationPayload(ctx, r.client, doc, vars, op)
	if err != nil {
		return nil, err
	}
	var out viewPreferencesPayload
	if err := decodeField(payload, "viewPreferences", &out); err != nil {
		return nil, err
	}
	if out.ID == "" {
		return nil, fmt.Errorf("the Linear API %s response did not contain a preferences ID", op)
	}
	return &out, nil
}

// managedPreferenceKeys returns the top-level keys of the preferences attribute,
// sorted so the generated query is stable. Keys are validated as GraphQL field
// names: they are interpolated into a query document, and a key carrying braces
// would let a configuration rewrite the query.
func managedPreferenceKeys(v jsontypes.Normalized) ([]string, error) {
	if v.IsNull() || v.IsUnknown() {
		return nil, nil
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal([]byte(v.ValueString()), &obj); err != nil {
		return nil, fmt.Errorf("parsing preferences_json: %w", err)
	}

	if obj == nil {
		return nil, fmt.Errorf("preferences_json must be a JSON object")
	}
	keys := make([]string, 0, len(obj))
	for k := range obj {
		if !isGraphQLFieldName(k) || strings.HasPrefix(k, "__") {
			return nil, fmt.Errorf("preferences_json key %q is not a valid Linear preference name", k)
		}
		keys = append(keys, preferenceSelection(k))
	}
	sort.Strings(keys)
	return keys, nil
}

func preferenceSelection(key string) string {
	if key == "projectLabelGroupColumns" || key == "initiativeLabelGroupColumns" {
		return key + " { id active }"
	}
	return key
}

func isGraphQLFieldName(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r == '_':
		case r >= '0' && r <= '9' && i > 0:
		default:
			return false
		}
	}
	return true
}
