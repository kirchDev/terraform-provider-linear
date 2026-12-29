package provider

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var integrationTemplateEntity = entity{
	name:   "integrationTemplate",
	fields: "id integration { id } template { id } foreignEntityId",
}

// NewIntegrationTemplateResource manages only the link between two existing
// objects. Connecting an integration remains an interactive OAuth operation.
func NewIntegrationTemplateResource() resource.Resource {
	return &standardResource{
		entity:   integrationTemplateEntity,
		typeName: "integration_template",
		kind:     "integration template link",
		schema:   integrationTemplateSchema,
		newModel: func() crudModel { return &integrationTemplateModel{} },
	}
}

type integrationTemplateAttributes struct {
	ID              string  `json:"id"`
	Integration     *ref    `json:"integration"`
	Template        *ref    `json:"template"`
	ForeignEntityID *string `json:"foreignEntityId"`
}

type integrationTemplateModel struct {
	ID              types.String `tfsdk:"id"`
	IntegrationID   types.String `tfsdk:"integration_id"`
	TemplateID      types.String `tfsdk:"template_id"`
	ForeignEntityID types.String `tfsdk:"foreign_entity_id"`
}

func (m *integrationTemplateModel) id() string { return m.ID.ValueString() }

func (m *integrationTemplateModel) input(_ context.Context, update bool) map[string]any {
	// Linear has no update mutation. All configurable fields force replacement.
	if update {
		return nil
	}
	in := map[string]any{"integrationId": m.IntegrationID.ValueString(), "templateId": m.TemplateID.ValueString()}
	putString(in, "foreignEntityId", m.ForeignEntityID, false)
	return in
}

func (m *integrationTemplateModel) decode(_ context.Context, raw json.RawMessage) error {
	var a integrationTemplateAttributes
	if err := json.Unmarshal(raw, &a); err != nil {
		return err
	}
	if a.ID == "" || a.Integration == nil || a.Integration.ID == "" || a.Template == nil || a.Template.ID == "" {
		return fmt.Errorf("incomplete integration template link")
	}
	m.ID = types.StringValue(a.ID)
	m.IntegrationID = refID(a.Integration)
	m.TemplateID = refID(a.Template)
	m.ForeignEntityID = types.StringPointerValue(a.ForeignEntityID)
	return nil
}

func integrationTemplateSchema() schema.Schema {
	id := func(description string) schema.StringAttribute {
		return schema.StringAttribute{
			MarkdownDescription: description + " Changing this replaces the link.",
			Required:            true,
			PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
		}
	}
	return schema.Schema{
		MarkdownDescription: "Links an existing issue template to a connected Slack, Slack Asks, Intercom, Zendesk or Salesforce integration. " +
			"Import using the link UUID. Destroy removes the association and leaves the integration and template intact.\n\n" +
			"**Slack Asks enables triage** on the team that owns the template. Use a connected intake destination and a team template. " +
			"Keep `linear_team.triage_enabled` consistent with that choice. Destroy leaves triage enabled. Only Slack Asks supports " +
			"private team templates. Other supported integrations accept up to ten templates.",
		Attributes: map[string]schema.Attribute{
			"id":             schema.StringAttribute{MarkdownDescription: "UUID of the association.", Computed: true, PlanModifiers: keepString()},
			"integration_id": id("UUID of the existing integration."),
			"template_id":    id("UUID of the issue template."),
			"foreign_entity_id": schema.StringAttribute{
				MarkdownDescription: "External destination ID of 1–255 characters. Slack Asks requires a connected channel ID. " +
					"Changing the destination replaces the link. Omitting it keeps an imported destination. To remove an existing scope, explicitly replace the link without this argument.",
				Optional: true, Computed: true, PlanModifiers: keepString(stringplanmodifier.RequiresReplace()),
				Validators: []validator.String{stringvalidator.LengthBetween(1, 255)},
			},
		},
	}
}
