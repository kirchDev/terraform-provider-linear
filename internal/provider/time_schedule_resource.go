package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
)

// A time schedule is the on-call rota a triage responsibility rotates through.
// Its entries are small and symmetric between input and output, so they are
// modelled as typed HCL rather than as a JSON blob.
var timeScheduleEntity = entity{
	name: "timeSchedule",
	fields: `id name externalId externalUrl config { nextShiftByUserId }
		entries { startsAt endsAt userId userEmail overriddenUser { userId userEmail } }`,
}

// NewTimeScheduleResource returns a new linear_time_schedule resource.
func NewTimeScheduleResource() resource.Resource {
	return &standardResource{
		entity:   timeScheduleEntity,
		typeName: "time_schedule",
		kind:     "time schedule",
		schema:   timeScheduleSchema,
		newModel: func() crudModel { return &timeScheduleModel{} },
	}
}

type timeScheduleEntryAttributes struct {
	StartsAt       string  `json:"startsAt"`
	EndsAt         string  `json:"endsAt"`
	UserID         *string `json:"userId"`
	UserEmail      *string `json:"userEmail"`
	OverriddenUser *struct {
		UserID    *string `json:"userId"`
		UserEmail *string `json:"userEmail"`
	} `json:"overriddenUser"`
}

type timeScheduleAttributes struct {
	Config struct {
		NextShiftByUserID json.RawMessage `json:"nextShiftByUserId"`
	} `json:"config"`
	ID          string                        `json:"id"`
	Name        string                        `json:"name"`
	ExternalID  *string                       `json:"externalId"`
	ExternalURL *string                       `json:"externalUrl"`
	Entries     []timeScheduleEntryAttributes `json:"entries"`
}

type timeScheduleEntryModel struct {
	StartsAt            types.String `tfsdk:"starts_at"`
	EndsAt              types.String `tfsdk:"ends_at"`
	UserID              types.String `tfsdk:"user_id"`
	UserEmail           types.String `tfsdk:"user_email"`
	OverriddenUserID    types.String `tfsdk:"overridden_user_id"`
	OverriddenUserEmail types.String `tfsdk:"overridden_user_email"`
}

type timeScheduleModel struct {
	NextShiftByUserIDJSON jsontypes.Normalized `tfsdk:"next_shift_by_user_id_json"`
	ID                    types.String         `tfsdk:"id"`
	Name                  types.String         `tfsdk:"name"`
	ExternalID            types.String         `tfsdk:"external_id"`
	ExternalURL           types.String         `tfsdk:"external_url"`
	Entries               types.List           `tfsdk:"entries"`
}

func timeScheduleEntryType() attr.Type {
	return types.ObjectType{AttrTypes: map[string]attr.Type{
		"starts_at":             types.StringType,
		"ends_at":               types.StringType,
		"user_id":               types.StringType,
		"user_email":            types.StringType,
		"overridden_user_id":    types.StringType,
		"overridden_user_email": types.StringType,
	}}
}

func (m *timeScheduleModel) id() string { return m.ID.ValueString() }

// Validate the full replacement before sending any changes. Comparing
// instants rather than text catches overlaps across timezone offsets.
func (m *timeScheduleModel) validate(ctx context.Context) diag.Diagnostics {
	var d diag.Diagnostics
	if m.Entries.IsUnknown() || m.Entries.IsNull() {
		return d
	}
	entries := m.Entries.Elements()
	attribute := path.Root("entries")
	if len(entries) > 200 {
		d.AddAttributeError(attribute, "Too many schedule entries", "A schedule can contain at most 200 shifts.")
		return d
	}
	type shift struct {
		index            int
		start, end       time.Time
		user, overridden string
		known            bool
	}
	shifts := make([]shift, 0, len(entries))
	for i, item := range entries {
		if item.IsUnknown() {
			continue
		}
		at := attribute.AtListIndex(i)
		object, ok := item.(types.Object)
		if !ok || object.IsNull() {
			d.AddAttributeError(at, "Missing shift", "Supply a start time, end time and user for every shift.")
			continue
		}
		var e timeScheduleEntryModel
		if errs := object.As(ctx, &e, basetypes.ObjectAsOptions{}); errs.HasError() {
			d.Append(errs...)
			continue
		}
		user, known := shiftUser(e.UserID, e.UserEmail)
		if known && user == "" {
			d.AddAttributeError(at, "Missing on-call user", "Set user_id or user_email for the shift.")
		}
		overridden, knownOverride := shiftUser(e.OverriddenUserID, e.OverriddenUserEmail)
		if knownOverride && overridden == "" && (!e.OverriddenUserID.IsNull() || !e.OverriddenUserEmail.IsNull()) {
			d.AddAttributeError(at, "Missing overridden user", "Provide a nonempty reference to the overridden user or omit both override arguments.")
		}
		start, startErr := time.Parse(time.RFC3339Nano, e.StartsAt.ValueString())
		end, endErr := time.Parse(time.RFC3339Nano, e.EndsAt.ValueString())
		// The attributes have their own RFC 3339 validation. Unknown start
		// or end times can only be checked once they have resolved.
		if startErr != nil || endErr != nil {
			continue
		}
		if !end.After(start) {
			d.AddAttributeError(at, "Invalid shift duration", "The shift must end after it starts.")
			continue
		}
		shifts = append(shifts, shift{i, start, end, user, overridden, known && knownOverride})
	}
	slices.SortFunc(shifts, func(a, b shift) int { return a.start.Compare(b.start) })
	for i := 1; i < len(shifts); i++ {
		before, after := shifts[i-1], shifts[i]
		at := attribute.AtListIndex(after.index)
		switch {
		case after.start.Before(before.end):
			d.AddAttributeError(at, "Overlapping shifts", fmt.Sprintf("This shift overlaps entries[%d]. Shifts in a schedule must not overlap.", before.index))
		case after.start.Equal(before.end) && before.known && after.known && before.user == after.user && before.overridden == after.overridden:
			d.AddAttributeError(at, "Adjacent shifts for the same user", fmt.Sprintf("Combine this shift with entries[%d]. They have the same on-call user and override.", before.index))
		}
	}
	return d
}

func shiftUser(id, email types.String) (string, bool) {
	if id.IsUnknown() || email.IsUnknown() {
		return "", false
	}
	if value := strings.TrimSpace(id.ValueString()); value != "" {
		return "id:" + value, true
	}
	if value := strings.TrimSpace(email.ValueString()); value != "" {
		return "external:" + value, true
	}
	return "", true
}

func (m *timeScheduleModel) decode(ctx context.Context, raw json.RawMessage) error {
	var a timeScheduleAttributes
	if err := json.Unmarshal(raw, &a); err != nil {
		return err
	}
	m.ID = types.StringValue(a.ID)
	m.Name = types.StringValue(a.Name)
	m.ExternalID = types.StringPointerValue(a.ExternalID)
	m.ExternalURL = types.StringPointerValue(a.ExternalURL)
	m.NextShiftByUserIDJSON = jsonAttr(a.Config.NextShiftByUserID)

	entries := make([]timeScheduleEntryModel, 0, len(a.Entries))
	var previous []timeScheduleEntryModel
	if !m.Entries.IsNull() && !m.Entries.IsUnknown() {
		_ = m.Entries.ElementsAs(ctx, &previous, false)
	}
	for i, e := range a.Entries {
		entry := timeScheduleEntryModel{
			StartsAt:  types.StringValue(e.StartsAt),
			EndsAt:    types.StringValue(e.EndsAt),
			UserID:    types.StringPointerValue(e.UserID),
			UserEmail: types.StringPointerValue(e.UserEmail),
		}
		if i < len(previous) {
			entry.StartsAt = timestampValue(previous[i].StartsAt, &e.StartsAt)
			entry.EndsAt = timestampValue(previous[i].EndsAt, &e.EndsAt)
		}
		if e.OverriddenUser != nil {
			entry.OverriddenUserID = types.StringPointerValue(e.OverriddenUser.UserID)
			entry.OverriddenUserEmail = types.StringPointerValue(e.OverriddenUser.UserEmail)
		}
		entries = append(entries, entry)
	}
	list, d := types.ListValueFrom(ctx, timeScheduleEntryType(), entries)
	if d.HasError() {
		return errBuildingList("entries")
	}
	m.Entries = list
	return nil
}

func (m *timeScheduleModel) input(ctx context.Context, forUpdate bool) map[string]any {
	in := map[string]any{"name": m.Name.ValueString()}
	putString(in, "externalId", m.ExternalID, false)
	putString(in, "externalUrl", m.ExternalURL, false)

	// entries is required on create and replaces the whole rota on update, so it
	// always goes over in full.
	var entries []timeScheduleEntryModel
	if !m.Entries.IsNull() && !m.Entries.IsUnknown() {
		_ = m.Entries.ElementsAs(ctx, &entries, false)
	}
	out := make([]map[string]any, 0, len(entries))
	for _, e := range entries {
		entry := map[string]any{
			"startsAt": e.StartsAt.ValueString(),
			"endsAt":   e.EndsAt.ValueString(),
		}
		putString(entry, "userId", e.UserID, false)
		putString(entry, "userEmail", e.UserEmail, false)
		overridden := map[string]any{}
		putString(overridden, "userId", e.OverriddenUserID, false)
		putString(overridden, "userEmail", e.OverriddenUserEmail, false)
		if len(overridden) != 0 {
			entry["overriddenUser"] = overridden
		}
		out = append(out, entry)
	}
	in["entries"] = out
	config := map[string]any{}
	_ = putJSON(config, "nextShiftByUserId", m.NextShiftByUserIDJSON, false)
	if len(config) > 0 {
		in["config"] = config
	}
	return in
}

func timeScheduleSchema() schema.Schema {
	return schema.Schema{
		MarkdownDescription: "Manages a Linear time schedule — the on-call rota a " +
			"`linear_triage_responsibility` rotates through.\n\n" +
			"Entries are absolute time windows, not a recurrence rule: Linear stores who is on call between two " +
			"instants. A rota that repeats has to be generated, which is what the external schedule integrations " +
			"do — point `external_id` and `external_url` at one to keep the provenance visible.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "UUID of the schedule.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Name of the schedule.",
				Required:            true,
			},
			"external_id": schema.StringAttribute{
				MarkdownDescription: "Identifier of the schedule in the external system it mirrors.",
				Optional:            true,
				Computed:            true,
				PlanModifiers:       keepString(),
			},
			"external_url": schema.StringAttribute{
				MarkdownDescription: "URL of the schedule in the external system it mirrors.",
				Optional:            true,
				Computed:            true,
				PlanModifiers:       keepString(),
			},
			"next_shift_by_user_id_json": schema.StringAttribute{
				MarkdownDescription: "Alpha configuration. JSON object keyed by Linear user UUID. Each value describes that user's next on-call shift with `startsAt` and `endsAt`. Compared semantically.",
				Optional:            true, Computed: true, CustomType: jsontypes.NormalizedType{},
				Validators: []validator.String{jsonObjectValidator{}}, PlanModifiers: keepJSON(),
			},
			"entries": schema.ListNestedAttribute{
				MarkdownDescription: "Up to 200 non-overlapping shifts. Combine adjacent shifts for the same user and override. A change replaces all entries. An empty list leaves nobody scheduled.",
				Required:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"starts_at": schema.StringAttribute{
							MarkdownDescription: "When the shift starts, as an RFC 3339 timestamp.",
							Validators:          []validator.String{dateTimeValidator{}},
							Required:            true,
						},
						"ends_at": schema.StringAttribute{
							MarkdownDescription: "When the shift ends, as an RFC 3339 timestamp.",
							Validators:          []validator.String{dateTimeValidator{}},
							Required:            true,
						},
						"overridden_user_id": schema.StringAttribute{
							MarkdownDescription: "UUID of the user replaced by this shift override. Linear marks shift overrides as alpha.",
							Optional:            true,
						},
						"overridden_user_email": schema.StringAttribute{
							MarkdownDescription: "External email or reference for the replaced user when no Linear UUID is available.",
							Optional:            true,
						},
						"user_id": schema.StringAttribute{
							MarkdownDescription: "UUID of the user on call. Set either this or `user_email`.",
							Optional:            true,
						},
						"user_email": schema.StringAttribute{
							MarkdownDescription: "Email of the user on call — useful when the person is not yet a " +
								"workspace member. Set either this or `user_id`.",
							Optional: true,
						},
					},
				},
			},
		},
	}
}
