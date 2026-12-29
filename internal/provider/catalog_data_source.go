package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/kirchDev/terraform-provider-linear/internal/client"
)

// Small read-only lookups and their matching lists share one projection:
// each column declares the Terraform name, GraphQL scalar or relation,
// type and documentation. No GraphQL field or document comes from HCL.
// Resources and lookups with bespoke arguments keep their own models.
type catalogColumn struct {
	name        string
	source      string
	kind        columnType
	description string
}

type columnType int

const (
	columnString columnType = iota
	columnSensitive
	columnBool
	columnFloat
	columnInt
	columnStrings
	columnJSON

	// A nullable relation (e.g. team) can have a non-null selected value
	// (e.g. team.id). Keep the two requirements independent. check:api
	// compares both to the corresponding public GraphQL types.
	nonNullValue  columnType = 1 << 8
	nonNullParent columnType = 1 << 9
)

func (kind columnType) scalar() columnType { return kind &^ (nonNullParent | nonNullValue) }

type catalogColumns []catalogColumn

func (c catalogColumn) attribute() schema.Attribute {
	switch c.kind.scalar() {
	case columnBool:
		return schema.BoolAttribute{Computed: true, MarkdownDescription: c.description}
	case columnFloat:
		return schema.Float64Attribute{Computed: true, MarkdownDescription: c.description}
	case columnInt:
		return schema.Int64Attribute{Computed: true, MarkdownDescription: c.description}
	case columnStrings:
		return schema.ListAttribute{Computed: true, ElementType: types.StringType, MarkdownDescription: c.description}
	case columnJSON:
		return schema.StringAttribute{Computed: true, CustomType: jsontypes.NormalizedType{}, MarkdownDescription: c.description}
	default:
		return schema.StringAttribute{Computed: true, Sensitive: c.kind.scalar() == columnSensitive, MarkdownDescription: c.description}
	}
}

// A dotted source is a scalar on a related object, for example "team.id".
func (columns catalogColumns) selection() string {
	fields := make([]string, 0, len(columns))
	for _, c := range columns {
		if parent, field, nested := strings.Cut(c.source, "."); nested {
			fields = append(fields, parent+" { "+field+" }")
		} else {
			fields = append(fields, c.source)
		}
	}
	return strings.Join(fields, " ")
}

func (columns catalogColumns) attributes() map[string]schema.Attribute {
	attrs := make(map[string]schema.Attribute, len(columns))
	for _, column := range columns {
		attrs[column.name] = column.attribute()
	}
	return attrs
}

func (c catalogColumn) value(ctx context.Context, row map[string]json.RawMessage) (attr.Value, error) {
	field, child, nested := strings.Cut(c.source, ".")
	raw := row[field]
	absentParent := nested && string(raw) == "null"
	if absentParent && c.kind&nonNullParent != 0 {
		return nil, fmt.Errorf("the Linear API returned null for the required %s relation", field)
	}
	if nested && !absentParent {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(raw, &obj); err != nil {
			return nil, err
		}
		raw = obj[child]
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("the Linear API omitted %s", c.source)
	}
	if !absentParent && string(raw) == "null" && c.kind&nonNullValue != 0 {
		return nil, fmt.Errorf("the Linear API returned null for required field %s", c.source)
	}
	switch c.kind.scalar() {
	case columnBool:
		var v *bool
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, err
		}
		return types.BoolPointerValue(v), nil
	case columnFloat:
		var v *float64
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, err
		}
		return types.Float64PointerValue(v), nil
	case columnInt:
		var v *int64
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, err
		}
		return types.Int64PointerValue(v), nil
	case columnStrings:
		var items []*string
		if err := json.Unmarshal(raw, &items); err != nil {
			return nil, err
		}
		if items == nil {
			return types.ListNull(types.StringType), nil
		}
		values := make([]string, 0, len(items))
		for _, item := range items {
			if item == nil {
				return nil, fmt.Errorf("the Linear API returned a null item in %s", c.source)
			}
			values = append(values, *item)
		}
		return listOfStrings(ctx, values)
	case columnJSON:
		return jsonAttr(raw), nil
	default:
		var v *string
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, err
		}
		if c.name == "id" && (v == nil || *v == "") {
			return nil, fmt.Errorf("the Linear API returned an empty ID")
		}
		return types.StringPointerValue(v), nil
	}
}

func (columns catalogColumns) decode(ctx context.Context, raw json.RawMessage) (map[string]attr.Value, error) {
	var row map[string]json.RawMessage
	if err := json.Unmarshal(raw, &row); err != nil {
		return nil, err
	}
	values := make(map[string]attr.Value, len(columns))
	for _, column := range columns {
		value, err := column.value(ctx, row)
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", column.name, err)
		}
		values[column.name] = value
	}
	return values, nil
}

func (columns catalogColumns) list(ctx context.Context, rows []json.RawMessage) (types.List, error) {
	kinds := make(map[string]attr.Type, len(columns))
	for _, column := range columns {
		kinds[column.name] = column.attribute().GetType()
	}
	seen := map[string]bool{}
	items := make([]attr.Value, 0, len(rows))
	for _, row := range rows {
		values, err := columns.decode(ctx, row)
		if err != nil {
			return types.List{}, err
		}
		if id, ok := values["id"].(types.String); ok {
			if seen[id.ValueString()] {
				return types.List{}, fmt.Errorf("the Linear API returned a duplicate ID")
			}
			seen[id.ValueString()] = true
		}
		item, d := types.ObjectValue(kinds, values)
		if d.HasError() {
			return types.List{}, fmt.Errorf("building list element: %v", d)
		}
		items = append(items, item)
	}
	out, d := types.ListValue(types.ObjectType{AttrTypes: kinds}, items)
	if d.HasError() {
		return types.List{}, fmt.Errorf("building result list: %v", d)
	}
	return out, nil
}

type catalogRead int

const (
	byID catalogRead = iota
	byClientID
	pageCollection
	pageQuotas
	pageLoops
	teamGitRules
	teamSLARules
	integrationTemplates
	arrayCollection
)

type catalogDataSource struct {
	client                      *client.Client
	typeName, root, description string
	columns                     catalogColumns
	read                        catalogRead
}

func catalog(name, root string, read catalogRead, columns catalogColumns, description string) datasource.DataSource {
	return &catalogDataSource{typeName: name, root: root, description: description, columns: columns, read: read}
}

func (d *catalogDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + d.typeName
}

func (d *catalogDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c, ok := dataSourceClient(req, resp); ok {
		d.client = c
	}
}

func (d *catalogDataSource) key() string {
	switch d.read {
	case byID:
		return "id"
	case byClientID:
		return "client_id"
	case teamGitRules, teamSLARules:
		return "team_id"
	case integrationTemplates:
		return "integration_type"
	default:
		return ""
	}
}

func (d *catalogDataSource) single() bool { return d.read == byID || d.read == byClientID }
func (d *catalogDataSource) includeArchived() bool {
	return d.read == pageCollection || d.read == pageLoops || d.read == teamGitRules
}

func (d *catalogDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attrs := d.columns.attributes()
	if !d.single() {
		attrs = map[string]schema.Attribute{
			d.typeName: schema.ListNestedAttribute{
				MarkdownDescription: "Matching " + strings.ReplaceAll(d.typeName, "_", " ") + " in Linear’s response order.",
				Computed:            true, NestedObject: schema.NestedAttributeObject{Attributes: attrs},
			},
		}
	}
	if key := d.key(); key != "" {
		desc := map[string]string{
			"id":               "UUID of the requested object.",
			"team_id":          "UUID of the team whose settings to read.",
			"client_id":        "Public OAuth client ID of the application.",
			"integration_type": "Integration service name, e.g. `slack`.",
		}
		attrs[key] = schema.StringAttribute{Required: true, MarkdownDescription: desc[key]}
	}
	if d.includeArchived() {
		attrs["include_archived"] = includeArchivedAttribute()
	}
	resp.Schema = schema.Schema{MarkdownDescription: d.description, Attributes: attrs}
}

func (d *catalogDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var key types.String
	var archived types.Bool
	if name := d.key(); name != "" {
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(name), &key)...)
		if key.IsUnknown() || key.ValueString() == "" {
			resp.Diagnostics.AddAttributeError(path.Root(name), "Missing Linear lookup key", "Supply a nonempty "+name+".")
		}
	}
	if d.includeArchived() {
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("include_archived"), &archived)...)
	}
	if resp.Diagnostics.HasError() {
		return
	}
	values, err := d.fetch(ctx, key.ValueString(), archived.ValueBool())
	if err != nil {
		resp.Diagnostics.AddError("Unable to read Linear "+strings.ReplaceAll(d.typeName, "_", " "), err.Error())
		return
	}
	resp.State.Raw = req.Config.Raw
	for name, value := range values {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(name), value)...)
	}
}

func (d *catalogDataSource) fetch(ctx context.Context, key string, archived bool) (map[string]attr.Value, error) {
	// Linear accepts a key or name for a few of these roots. Match the
	// requested UUID independently, retaining the configured spelling.
	requested := key
	if d.read == byID || d.read == teamGitRules || d.read == teamSLARules {
		key = strings.ToLower(key)
		if !lowercaseUUID.MatchString(key) {
			return nil, fmt.Errorf("provide the Linear UUID for %s. Names, slugs and team keys are not supported", d.key())
		}
	}
	fields := d.columns.selection()
	if d.single() {
		var raw json.RawMessage
		if d.read == byID {
			if err := (entity{name: d.root, fields: fields}).read(ctx, d.client, key, &raw); err != nil {
				return nil, err
			}
		} else {
			doc := "query applicationInfo($clientId: String!) { applicationInfo(clientId: $clientId) { " + fields + " } }"
			var data map[string]json.RawMessage
			if err := d.client.Query(ctx, doc, map[string]any{"clientId": key}, &data); err != nil {
				return nil, err
			}
			if err := decodeField(data, d.root, &raw); err != nil {
				return nil, err
			}
		}
		values, err := d.columns.decode(ctx, raw)
		if err != nil {
			return nil, err
		}
		if d.read == byID {
			id := values["id"].(types.String)
			if !strings.EqualFold(id.ValueString(), key) {
				return nil, fmt.Errorf("the Linear API returned a different UUID")
			}
			values["id"] = types.StringValue(requested)
		} else if !types.StringValue(key).Equal(values[d.key()]) {
			return nil, fmt.Errorf("the Linear API returned a different %s", d.key())
		}
		return values, nil
	}

	var rows []json.RawMessage
	var err error
	switch d.read {
	case pageCollection:
		err = filteredConnection(ctx, d.client, d.root, fields, "", nil, archived, &rows)
	case pageQuotas:
		err = connection(ctx, d.client, d.root, "", "", fields, nil, &rows)
	case pageLoops:
		doc := `query loops($includeArchived: Boolean!, $after: String) {
			organization { loops(first: 250, after: $after, includeArchived: $includeArchived) {
				nodes { ` + fields + ` } pageInfo { hasNextPage endCursor }
			} }
		}`
		err = readConnection(ctx, d.client, doc, map[string]any{"includeArchived": archived}, &rows, "organization", "loops")
	case teamGitRules:
		rows, err = gitAutomationRules(ctx, d.client, key, fields, archived)
	case teamSLARules, integrationTemplates, arrayCollection:
		params, args := "", ""
		var vars map[string]any
		switch d.read {
		case teamSLARules:
			params, args = "($teamId: String!)", "(teamId: $teamId)"
			vars = map[string]any{"teamId": key}
		case integrationTemplates:
			params, args = "($integrationType: String!)", "(integrationType: $integrationType)"
			vars = map[string]any{"integrationType": key}
		}
		doc := fmt.Sprintf("query %s%s { %s%s { %s } }", d.root, params, d.root, args, fields)
		var data map[string]json.RawMessage
		if err = d.client.Query(ctx, doc, vars, &data); err == nil {
			err = decodeField(data, d.root, &rows)
		}
	}
	if err != nil {
		return nil, err
	}
	items, err := d.columns.list(ctx, rows)
	if err != nil {
		return nil, err
	}
	return map[string]attr.Value{d.typeName: items}, nil
}
