package provider

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// The secret is deliberately not part of the read selection. Linear will return
// it, but a value that only ever travels outbound cannot leak through a refresh,
// a debug log or a `tofu show`. State keeps whatever the configuration set,
// which is enough to detect a change in the configuration itself.
var webhookEntity = entity{
	name:   "webhook",
	fields: `id url label enabled resourceTypes allPublicTeams team { id }`,
}

// NewWebhookResource returns a new linear_webhook resource.
func NewWebhookResource() resource.Resource {
	return &webhookResource{&standardResource{
		entity:   webhookEntity,
		typeName: "webhook",
		kind:     "webhook",
		schema:   webhookSchema,
		newModel: func() crudModel { return &webhookModel{} },
	}}
}

type webhookResource struct{ *standardResource }

// The destination is required only when creating a webhook. In particular,
// imports and updates can keep the live destination by omitting both fields.
func (r *webhookResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	var config, prior webhookModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if !req.State.Raw.IsNull() {
		resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	}
	if resp.Diagnostics.HasError() || config.TeamID.IsUnknown() || config.AllPublicTeams.IsUnknown() {
		return
	}
	if config.AllPublicTeams.ValueBool() {
		if !config.TeamID.IsNull() {
			resp.Diagnostics.AddAttributeWarning(path.Root("team_id"), "Webhook covers all public teams",
				"Linear ignores team_id when all_public_teams is true. Omit team_id to make the effective scope explicit.")
		} else {
			resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("team_id"), types.StringNull())...)
		}
		return
	}
	if !config.TeamID.IsNull() && config.TeamID.ValueString() != "" {
		if prior.AllPublicTeams.ValueBool() && config.AllPublicTeams.IsNull() {
			resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("all_public_teams"), types.BoolValue(false))...)
			resp.RequiresReplace = append(resp.RequiresReplace, path.Root("all_public_teams"))
		}
		return
	}
	if req.State.Raw.IsNull() || !config.TeamID.IsNull() ||
		(!config.AllPublicTeams.IsNull() && !config.AllPublicTeams.Equal(prior.AllPublicTeams)) {
		resp.Diagnostics.AddError("Invalid webhook scope", "Set a nonempty team_id or all_public_teams = true when creating or replacing a webhook.")
	}
}

func replaceWebhookTeam(ctx context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
	var all types.Bool
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("all_public_teams"), &all)...)
	resp.RequiresReplace = !all.ValueBool()
}

type webhookAttributes struct {
	ID             string   `json:"id"`
	URL            *string  `json:"url"`
	Label          *string  `json:"label"`
	Enabled        bool     `json:"enabled"`
	ResourceTypes  []string `json:"resourceTypes"`
	AllPublicTeams bool     `json:"allPublicTeams"`
	Team           *ref     `json:"team"`
}

type webhookModel struct {
	ID             types.String `tfsdk:"id"`
	TeamID         types.String `tfsdk:"team_id"`
	URL            types.String `tfsdk:"url"`
	Label          types.String `tfsdk:"label"`
	Enabled        types.Bool   `tfsdk:"enabled"`
	ResourceTypes  types.Set    `tfsdk:"resource_types"`
	AllPublicTeams types.Bool   `tfsdk:"all_public_teams"`
	Secret         types.String `tfsdk:"secret"`
}

func (m *webhookModel) id() string { return m.ID.ValueString() }

func (m *webhookModel) decode(ctx context.Context, raw json.RawMessage) error {
	var a webhookAttributes
	if err := json.Unmarshal(raw, &a); err != nil {
		return err
	}
	m.ID = types.StringValue(a.ID)
	m.URL = types.StringPointerValue(a.URL)
	m.Label = types.StringPointerValue(a.Label)
	m.Enabled = types.BoolValue(a.Enabled)
	m.AllPublicTeams = types.BoolValue(a.AllPublicTeams)
	// When both arguments were configured, Linear ignores teamId. Keep the
	// declared value local so older configurations can still be applied.
	if !a.AllPublicTeams || m.TeamID.IsUnknown() {
		m.TeamID = refID(a.Team)
	}

	set, err := setOfStrings(ctx, a.ResourceTypes)
	if err != nil {
		return err
	}
	m.ResourceTypes = set
	// Secret is left alone — see the note on webhookEntity.
	return nil
}

func (m *webhookModel) input(ctx context.Context, forUpdate bool) map[string]any {
	in := map[string]any{"url": m.URL.ValueString()}
	putString(in, "label", m.Label, false)
	putBool(in, "enabled", m.Enabled, false)
	putString(in, "secret", m.Secret, false)
	_ = putStringSet(ctx, in, "resourceTypes", m.ResourceTypes, false)
	// Neither teamId nor allPublicTeams exists on WebhookUpdateInput.
	if !forUpdate {
		if !m.AllPublicTeams.ValueBool() {
			putString(in, "teamId", m.TeamID, false)
		}
		putBool(in, "allPublicTeams", m.AllPublicTeams, false)
	}
	return in
}

func (m *webhookModel) validate(_ context.Context) diag.Diagnostics {
	var d diag.Diagnostics
	if !m.URL.IsUnknown() && !m.URL.IsNull() {
		parsed, err := url.Parse(m.URL.ValueString())
		if err != nil || parsed.Scheme != "https" || parsed.Hostname() == "" || parsed.User != nil {
			d.AddAttributeError(path.Root("url"), "Invalid webhook URL", "Use a public HTTPS URL without embedded credentials.")
		}
	}
	if strings.Contains(strings.ToLower(m.Label.ValueString()), "://") {
		d.AddAttributeError(path.Root("label"), "Invalid webhook label", "Webhook labels cannot contain URLs.")
	}
	if !m.ResourceTypes.IsUnknown() && !m.ResourceTypes.IsNull() {
		entries := m.ResourceTypes.Elements()
		if len(entries) == 0 {
			d.AddAttributeError(path.Root("resource_types"), "Empty subscription", "Subscribe to at least one resource type.")
		}
		for _, entry := range entries {
			value, ok := entry.(types.String)
			if !ok || value.IsUnknown() {
				continue
			}
			if strings.TrimSpace(value.ValueString()) == "" || (value.ValueString() == "AuditEntry" && len(entries) > 1) {
				d.AddAttributeError(path.Root("resource_types"), "Invalid webhook subscription",
					"Use nonempty stream names. AuditEntry requires its own webhook.")
			}
		}
	}
	return d
}

func webhookSchema() schema.Schema {
	return schema.Schema{
		MarkdownDescription: "Manages a Linear webhook — the outbound HTTP callback Linear fires when the " +
			"subscribed resources change.\n\n" +
			"Scope it either to one team via `team_id` or to every public team via `all_public_teams`; both are " +
			"fixed at creation. Omit both to retain an imported webhook’s current scope. Changing the effective scope replaces the webhook and may generate a new signing secret.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "UUID of the webhook.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"url": schema.StringAttribute{
				MarkdownDescription: "Public HTTPS URL Linear posts events to, up to 1,000 characters.",
				Validators:          []validator.String{stringvalidator.LengthAtMost(1000)},
				Required:            true,
			},
			"label": schema.StringAttribute{
				MarkdownDescription: "Label identifying the webhook in the Linear UI. Up to 64 characters, without a URL.",
				Validators:          []validator.String{stringvalidator.LengthAtMost(64)},
				Optional:            true,
				Computed:            true,
				PlanModifiers:       keepString(),
			},
			"enabled": schema.BoolAttribute{
				MarkdownDescription: "Whether the webhook fires. Linear disables a webhook itself after repeated " +
					"delivery failures; setting this back to `true` re-enables it.",
				Optional:      true,
				Computed:      true,
				PlanModifiers: keepBool(),
			},
			"resource_types": schema.SetAttribute{
				MarkdownDescription: "Resources the webhook subscribes to, e.g. `Issue`, `Comment`, `Project`, " +
					"`Cycle`, `IssueLabel`, `Reaction`, `Release` and `ReleaseNote`. `AuditEntry` must be the only " +
					"stream on its webhook and requires audit log access.",
				Required:    true,
				ElementType: types.StringType,
			},
			"team_id": schema.StringAttribute{
				MarkdownDescription: "UUID of the team to receive events from. Required unless `all_public_teams` is true. " +
					"Ignored when `all_public_teams` is true. Changing the effective scope replaces the webhook.",
				Optional:      true,
				Computed:      true,
				PlanModifiers: keepString(stringplanmodifier.RequiresReplaceIf(replaceWebhookTeam, "Changing the team replaces team-scoped webhooks.", "Changing the team replaces team-scoped webhooks.")),
			},
			"all_public_teams": schema.BoolAttribute{
				MarkdownDescription: "Whether the webhook covers every public team rather than a single one. " +
					"Changing it replaces the webhook.",
				Optional:      true,
				Computed:      true,
				PlanModifiers: keepBool(boolplanmodifier.RequiresReplace()),
			},
			"secret": schema.StringAttribute{
				MarkdownDescription: "Signing secret Linear uses for the `Linear-Signature` header, so the " +
					"receiver can verify a delivery came from Linear.\n\n" +
					"**Write-only** by design: it is sent but never read back, so it cannot surface through a " +
					"refresh or a provider log. It is still stored in state — keep the state encrypted.",
				Optional:   true,
				Sensitive:  true,
				Validators: []validator.String{stringvalidator.LengthAtMost(256)},
			},
		},
	}
}
