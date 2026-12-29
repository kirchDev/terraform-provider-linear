package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/kirchDev/terraform-provider-linear/internal/client"
)

type integrationScopesModel struct {
	IntegrationID types.String `tfsdk:"integration_id"`
	Scopes        types.Set    `tfsdk:"scopes"`
	HasAllScopes  types.Bool   `tfsdk:"has_all_scopes"`
	MissingScopes types.Set    `tfsdk:"missing_scopes"`
}

// NewIntegrationScopesDataSource returns the linear_integration_scopes data source.
func NewIntegrationScopesDataSource() datasource.DataSource {
	return &standardDataSource{
		typeName: "integration_scopes",
		kind:     "integration scopes",
		schema: func() schema.Schema {
			return schema.Schema{
				MarkdownDescription: "Compares the scopes recorded by Linear for an active integration with a requested set. This checks stored grants only. It cannot verify whether the upstream token still works.",
				Attributes: map[string]schema.Attribute{
					"integration_id": schema.StringAttribute{Required: true, MarkdownDescription: "UUID of the active integration."},
					"scopes":         schema.SetAttribute{Required: true, ElementType: types.StringType, MarkdownDescription: "OAuth scope names to check."},
					"has_all_scopes": schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether Linear records every requested scope."},
					"missing_scopes": schema.SetAttribute{Computed: true, ElementType: types.StringType, MarkdownDescription: "Requested scopes missing from the connection, or null if Linear did not report individual scopes."},
				},
			}
		},
		newModel: func() any { return &integrationScopesModel{} },
		read: func(ctx context.Context, c *client.Client, model any) error {
			return readIntegrationScopes(ctx, c, model.(*integrationScopesModel))
		},
	}
}

func readIntegrationScopes(ctx context.Context, c *client.Client, m *integrationScopesModel) error {
	var scopes []string
	if d := m.Scopes.ElementsAs(ctx, &scopes, false); d.HasError() || len(scopes) == 0 || m.IntegrationID.ValueString() == "" {
		return fmt.Errorf("provide the integration UUID and at least one scope")
	}
	for _, scope := range scopes {
		if strings.TrimSpace(scope) == "" {
			return fmt.Errorf("scope names cannot be empty")
		}
	}
	slices.Sort(scopes)
	const doc = `query integrationHasScopes($integrationId: String!, $scopes: [String!]!) {
		integrationHasScopes(integrationId:$integrationId,scopes:$scopes) { hasAllScopes missingScopes }
	}`
	var data map[string]json.RawMessage
	if err := c.Query(ctx, doc, map[string]any{"integrationId": m.IntegrationID.ValueString(), "scopes": scopes}, &data); err != nil {
		return err
	}
	var status struct {
		HasAll  *bool    `json:"hasAllScopes"`
		Missing []string `json:"missingScopes"`
	}
	if err := decodeField(data, "integrationHasScopes", &status); err != nil {
		return err
	}
	if status.HasAll == nil || (*status.HasAll && len(status.Missing) > 0) {
		return fmt.Errorf("the Linear API returned an inconsistent integration scope result")
	}
	m.HasAllScopes = types.BoolPointerValue(status.HasAll)
	if status.Missing == nil {
		m.MissingScopes = types.SetNull(types.StringType)
		return nil
	}
	for _, name := range status.Missing {
		if !slices.Contains(scopes, name) {
			return fmt.Errorf("the Linear API returned an unrequested scope")
		}
	}
	missing, err := setOfStrings(ctx, status.Missing)
	if err != nil {
		return err
	}
	m.MissingScopes = missing
	return nil
}
