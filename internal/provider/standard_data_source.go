package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/kirchDev/terraform-provider-linear/internal/client"
)

// Data sources differ from resources in almost everything except the plumbing:
// metadata, schema, configure. standardDataSource carries that plumbing so each
// data source file is its schema, its model and its read.

var (
	_ datasource.DataSource              = (*standardDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*standardDataSource)(nil)
)

type standardDataSource struct {
	client *client.Client

	// typeName is the data source type without the provider prefix, e.g. "team".
	typeName string
	// kind names the entity in diagnostics, e.g. "team".
	kind string
	// schema returns the data source schema.
	schema func() schema.Schema
	// newModel returns a zero model the config is read into and the state
	// written from.
	newModel func() any
	// read fills the model from the API.
	read func(ctx context.Context, c *client.Client, model any) error
}

func (d *standardDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + d.typeName
}

func (d *standardDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = d.schema()
}

func (d *standardDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c, ok := dataSourceClient(req, resp); ok {
		d.client = c
	}
}

func (d *standardDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	model := d.newModel()
	resp.Diagnostics.Append(req.Config.Get(ctx, model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := d.read(ctx, d.client, model); err != nil {
		resp.Diagnostics.AddError("Unable to read Linear "+d.kind, err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, model)...)
}

// Keep archived records opt-in on collection lookups, including when a
// secondary filter is present. A missing filter is different from an empty
// filter object on some Linear endpoints.
func filteredConnection[T any](ctx context.Context, c *client.Client, root, fields, filterType string, filter map[string]any, archived bool, out *[]T) error {
	params, args := "$includeArchived: Boolean!", "includeArchived: $includeArchived"
	vars := map[string]any{"includeArchived": archived}
	if len(filter) > 0 {
		params += ", $filter: " + filterType
		args += ", filter: $filter"
		vars["filter"] = filter
	}
	return connection(ctx, c, root, params, args, fields, vars, out)
}

func includeArchivedAttribute() schema.BoolAttribute {
	return schema.BoolAttribute{Optional: true, MarkdownDescription: "Include archived records. Defaults to `false`."}
}

func lookupFilter(teamID, name types.String) map[string]any {
	filter := map[string]any{}
	if id := teamID.ValueString(); id != "" {
		filter["team"] = map[string]any{"id": map[string]any{"eq": id}}
	}
	if name.ValueString() != "" {
		filter["name"] = map[string]any{"eq": name.ValueString()}
	}
	return filter
}

func matchesLookup(team *ref, name string, teamID, requestedName types.String) bool {
	return (teamID.ValueString() == "" || (team != nil && team.ID == teamID.ValueString())) &&
		(requestedName.ValueString() == "" || requestedName.ValueString() == name)
}
