package provider

import (
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestTimeScheduleConstraints(t *testing.T) {
	value := types.StringValue
	first := timeScheduleEntryModel{StartsAt: value("2026-03-01T10:00:00+01:00"), EndsAt: value("2026-03-01T11:00:00+01:00"), UserID: value("one")}
	second := timeScheduleEntryModel{StartsAt: value("2026-03-01T10:00:00Z"), EndsAt: value("2026-03-01T11:00:00Z"), UserEmail: value("external")}
	same := second
	same.UserEmail = types.StringNull()
	same.UserID = first.UserID
	override := same
	override.OverriddenUserID = value("two")
	overlap := second
	overlap.StartsAt = value("2026-03-01T09:59:59Z")
	negative := second
	negative.EndsAt = negative.StartsAt
	missing := second
	missing.UserEmail = types.StringNull()
	unknown := missing
	unknown.UserID = types.StringUnknown()

	for _, test := range []struct {
		name   string
		shifts []timeScheduleEntryModel
		want   string
	}{
		{"empty", []timeScheduleEntryModel{}, ""},
		{"adjacent", []timeScheduleEntryModel{first, second}, ""},
		{"override", []timeScheduleEntryModel{first, override}, ""},
		{"unresolved", []timeScheduleEntryModel{first, unknown}, ""},
		{"missing", []timeScheduleEntryModel{missing}, "Missing on-call user"},
		{"nonpositive", []timeScheduleEntryModel{negative}, "Invalid shift duration"},
		{"overlap", []timeScheduleEntryModel{overlap, first}, "Overlapping shifts"},
		{"coalesce", []timeScheduleEntryModel{same, first}, "Adjacent shifts for the same user"},
		{"too many", slices.Repeat([]timeScheduleEntryModel{first}, 201), "Too many schedule entries"},
	} {
		t.Run(test.name, func(t *testing.T) {
			entries, d := types.ListValueFrom(t.Context(), timeScheduleEntryType(), test.shifts)
			if d.HasError() {
				t.Fatal(d)
			}
			m := timeScheduleModel{Entries: entries}
			errs := m.validate(t.Context())
			if test.want == "" {
				if errs.HasError() {
					t.Fatalf("unexpected validation failure: %v", errs)
				}
			} else if len(errs) != 1 || errs[0].Summary() != test.want {
				t.Fatalf("want %q, got %v", test.want, errs)
			}
		})
	}
}
