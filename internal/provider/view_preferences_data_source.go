package provider

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/kirchDev/terraform-provider-linear/internal/client"
)

type viewPreferencesDataSourceModel struct {
	CustomViewID    types.String         `tfsdk:"custom_view_id"`
	ID              types.String         `tfsdk:"id"`
	Configured      types.Bool           `tfsdk:"configured"`
	ViewType        types.String         `tfsdk:"view_type"`
	PreferencesJSON jsontypes.Normalized `tfsdk:"preferences_json"`
}

// NewViewPreferencesDataSource returns the linear_view_preferences data source.
func NewViewPreferencesDataSource() datasource.DataSource {
	return &standardDataSource{
		typeName: "view_preferences",
		kind:     "custom view preferences",
		schema: func() schema.Schema {
			return schema.Schema{
				MarkdownDescription: "Reads workspace display overrides on an existing custom view. Personal preferences and deprecated settings are excluded. The provider uses GraphQL schema introspection to enumerate current display fields. New object types are omitted until the provider knows which subfields can be read.",
				Attributes: map[string]schema.Attribute{
					"custom_view_id":   schema.StringAttribute{Required: true, MarkdownDescription: "UUID of the custom view."},
					"id":               schema.StringAttribute{Computed: true, MarkdownDescription: "UUID of the organization preferences record, if present. Import the resource by custom view UUID."},
					"configured":       schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether the custom view has organization preferences."},
					"view_type":        schema.StringAttribute{Computed: true, MarkdownDescription: "View type to which these preferences apply."},
					"preferences_json": schema.StringAttribute{Computed: true, CustomType: jsontypes.NormalizedType{}, MarkdownDescription: "Non-null display overrides, as a JSON object. Null when there is no organization preferences record."},
				},
			}
		},
		newModel: func() any { return &viewPreferencesDataSourceModel{} },
		read: func(ctx context.Context, c *client.Client, model any) error {
			return readViewPreferences(ctx, c, model.(*viewPreferencesDataSourceModel))
		},
	}
}

func readViewPreferences(ctx context.Context, c *client.Client, m *viewPreferencesDataSourceModel) error {
	if m.CustomViewID.ValueString() == "" {
		return fmt.Errorf("provide a custom view UUID")
	}
	_, keys, err := viewPreferenceFields(ctx, c, false)
	if err != nil {
		return err
	}
	prefs, err := lookupViewPreferences(ctx, c, &viewPreferencesModel{CustomViewID: m.CustomViewID}, keys, "viewPreferencesForLookup")
	if err != nil {
		return err
	}
	m.Configured = types.BoolValue(prefs != nil)
	if prefs == nil {
		m.ID = types.StringNull()
		m.ViewType = types.StringNull()
		m.PreferencesJSON = jsontypes.NewNormalizedNull()
		return nil
	}
	m.ID = types.StringValue(prefs.ID)
	m.ViewType = types.StringValue(prefs.ViewType)
	var values map[string]json.RawMessage
	if err := json.Unmarshal(prefs.Preferences, &values); err != nil {
		return err
	}
	for key, value := range values {
		if string(value) == "null" {
			delete(values, key)
		}
	}
	raw, err := json.Marshal(values)
	if err != nil {
		return err
	}
	m.PreferencesJSON = jsonAttr(raw)
	return nil
}
