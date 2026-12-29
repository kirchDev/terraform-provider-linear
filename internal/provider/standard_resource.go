package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"

	"github.com/kirchDev/terraform-provider-linear/internal/client"
)

// Most Linear entities are CRUD-identical: create with an input object, read by
// id, update by id with a partial input, delete (or archive) by id, import by
// id. Writing that out per resource would be ~150 lines of the same code twenty
// times over, so standardResource implements it once and each resource file
// contributes only what actually differs — its schema, its state model, and how
// that model maps to and from the GraphQL shape.
//
// Resources that do not fit — the workspace_settings singleton, anything with a
// composite import id or a non-standard mutation — implement resource.Resource
// directly. Bending them into this type would cost more than it saves.

// crudModel is the state model of a standardResource.
type crudModel interface {
	// id returns the entity UUID currently in state.
	id() string
	// input builds the GraphQL create or update input from the model. forUpdate
	// selects the update input, where an attribute the user removed has to be
	// sent as an explicit null rather than omitted.
	input(ctx context.Context, forUpdate bool) map[string]any
	// decode fills the model from an entity as the API returned it.
	decode(ctx context.Context, raw json.RawMessage) error
}

// createThenUpdate is implemented by models of entities whose create input is
// narrower than their update input — Linear's TeamCreateInput, for instance,
// omits a dozen fields TeamUpdateInput accepts. Without the follow-up update
// those attributes would be silently dropped on the first apply and only take
// effect on the second.
type createThenUpdate interface {
	// needsUpdateAfterCreate reports whether the plan sets any attribute that
	// only exists on the update input.
	needsUpdateAfterCreate() bool
}

var (
	_ resource.Resource                = (*standardResource)(nil)
	_ resource.ResourceWithConfigure   = (*standardResource)(nil)
	_ resource.ResourceWithImportState = (*standardResource)(nil)
)

type standardResource struct {
	client *client.Client

	// entity is the GraphQL surface: name, selection set, delete verb.
	entity entity
	// typeName is the resource type without the provider prefix, e.g.
	// "workflow_state" for linear_workflow_state.
	typeName string
	// kind names the entity in diagnostics, e.g. "workflow state".
	kind string
	// schema returns the resource schema.
	schema func() schema.Schema
	// newModel returns a zero state model to decode plan and state into.
	newModel func() crudModel
	// readFn replaces the x(id:) read for an entity Linear exposes no root query
	// for. Such an entity is only reachable through a parent, so this takes the
	// state model rather than the bare id — the parent's id is in there too. Nil
	// means the standard read.
	readFn func(ctx context.Context, c *client.Client, m crudModel) (json.RawMessage, error)
	// completeFn finishes paginated nested fields on create and refresh.
	completeFn func(context.Context, *client.Client, json.RawMessage) (json.RawMessage, error)
	// updateFn is for APIs that require a change in a separate request.
	updateFn func(context.Context, *client.Client, string, map[string]any) error
	// deleteMsg overrides the delete diagnostic summary for entities Linear
	// archives rather than deletes.
	deleteMsg string
}

func (r *standardResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + r.typeName
}

func (r *standardResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = r.schema()
}

// Only models with constraints spanning several attributes need to
// inspect the whole configuration.
func (r *standardResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	model := r.newModel()
	validator, ok := model.(interface {
		validate(context.Context) diag.Diagnostics
	})
	if !ok {
		return
	}
	resp.Diagnostics.Append(req.Config.Get(ctx, model)...)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(validator.validate(ctx)...)
	}
}

func (r *standardResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if c, ok := resourceClient(req, resp); ok {
		r.client = c
	}
}

func (r *standardResource) decode(ctx context.Context, model crudModel, raw json.RawMessage) error {
	if r.completeFn != nil {
		var err error
		raw, err = r.completeFn(ctx, r.client, raw)
		if err != nil {
			return err
		}
	}
	return model.decode(ctx, raw)
}

func (r *standardResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	plan := r.newModel()
	resp.Diagnostics.Append(req.Plan.Get(ctx, plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var raw json.RawMessage
	var unavailable unavailableFields
	createInput := plan.input(ctx, false)
	if err := r.entity.create(ctx, r.client, createInput, nil, &raw); err != nil {
		resp.Diagnostics.AddError("Unable to create Linear "+r.kind, err.Error())
		return
	}

	// The mutation has already committed. Keep the ID even if a nested
	// connection fails during decoding or a follow-up read cannot complete.
	var receipt ref
	if err := json.Unmarshal(raw, &receipt); err != nil || receipt.ID == "" {
		resp.Diagnostics.AddError("Missing Linear "+r.kind+" ID", "The create response did not contain a valid ID.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), receipt.ID)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Inspect the configuration before decoding defaults over it. In particular,
	// an update-only setting may be absent from the creation response.
	if m, ok := plan.(createThenUpdate); ok && m.needsUpdateAfterCreate() {
		created := r.newModel()
		if err := r.decode(ctx, created, raw); err != nil {
			resp.Diagnostics.AddError("Unable to read Linear "+r.kind+" after create", err.Error())
			return
		}
		if created.id() != receipt.ID {
			resp.Diagnostics.AddError("Unexpected Linear "+r.kind+" ID", "The decoded ID differs from the create response.")
			return
		}
		// Avoid replaying an input already sent to Create, including settings
		// Linear never includes in a response.
		in := changedInput(plan.input(ctx, true), created.input(ctx, true))
		in = changedInput(in, createInput)
		if len(in) > 0 {
			// Preserve the created ID if the follow-up fails.
			resp.Diagnostics.Append(resp.State.Set(ctx, created)...)
			if resp.Diagnostics.HasError() {
				return
			}
			if err := r.update(ctx, created.id(), in); err != nil {
				resp.Diagnostics.AddError("Unable to apply Linear "+r.kind+" settings after create", err.Error())
				return
			}
			var err error
			raw, unavailable, err = r.read(ctx, created, &resp.Diagnostics)
			if err != nil {
				resp.Diagnostics.AddError("Unable to read Linear "+r.kind+" after create", err.Error())
				return
			}
		}
	}
	if err := r.decode(ctx, plan, raw); err != nil {
		resp.Diagnostics.AddError("Unable to read Linear "+r.kind+" after create", err.Error())
		return
	}
	if plan.id() != receipt.ID {
		resp.Diagnostics.AddError("Unexpected Linear "+r.kind+" ID", "The read-back ID differs from the create response.")
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	if resp.Private != nil {
		unavailable.save(ctx, resp.Private, &resp.Diagnostics)
	}
}

func (r *standardResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	resp.State = req.State
	state := r.newModel()
	resp.Diagnostics.Append(req.State.Get(ctx, state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	unavailable := r.refresh(ctx, state, true, &resp.State, &resp.Diagnostics)
	if resp.Private != nil {
		unavailable.save(ctx, resp.Private, &resp.Diagnostics)
	}
}

// An object can exist without a public path to read it, such as a target
// branch before its first rule. Preserve a known ID and report that limitation.
type unobservableError struct{ reason string }

func (e *unobservableError) Error() string { return e.reason }

func (r *standardResource) refresh(ctx context.Context, model crudModel, allowRemoval bool, state *tfsdk.State, diags *diag.Diagnostics) unavailableFields {
	return r.refreshFields(ctx, model, legacyFields(model), allowRemoval, state, diags)
}

func (r *standardResource) refreshFields(ctx context.Context, model crudModel, extra string, allowRemoval bool, state *tfsdk.State, diags *diag.Diagnostics) (unavailable unavailableFields) {
	raw, unavailable, err := r.readFields(ctx, model, extra, diags)
	var unobservable *unobservableError
	switch {
	case allowRemoval && errors.Is(err, errConfirmedAbsent):
		state.RemoveResource(ctx)
		return
	case errors.As(err, &unobservable):
		diags.AddWarning("Unable to verify Linear "+r.kind, unobservable.Error())
	case err != nil:
		diags.AddError("Unable to read Linear "+r.kind, err.Error())
		return
	default:
		id := model.id()
		if err := r.decode(ctx, model, raw); err != nil {
			diags.AddError("Unable to read Linear "+r.kind, err.Error())
			return
		}
		if model.id() == "" || !strings.EqualFold(model.id(), id) {
			diags.AddError("Unexpected Linear "+r.kind+" ID", fmt.Sprintf("Expected %q, got %q.", id, model.id()))
			return
		}
	}
	diags.Append(state.Set(ctx, model)...)
	return unavailable
}

// read fetches the entity behind a state model — through readFn where the entity
// has one, and through the top-level x(id:) query otherwise.
func (r *standardResource) read(ctx context.Context, state crudModel, diags *diag.Diagnostics) (json.RawMessage, unavailableFields, error) {
	return r.readFields(ctx, state, legacyFields(state), diags)
}

func (r *standardResource) readFields(ctx context.Context, state crudModel, extra string, diags *diag.Diagnostics) (json.RawMessage, unavailableFields, error) {
	if r.readFn != nil {
		raw, err := r.readFn(ctx, r.client, state)
		return raw, "", err
	}
	return readCompatible(r.client, r.entity.fields, extra, func(fields string) (json.RawMessage, error) {
		e := r.entity
		e.fields = fields
		var raw json.RawMessage
		err := e.read(ctx, r.client, state.id(), &raw)
		return raw, err
	}, diags)
}

func (r *standardResource) update(ctx context.Context, id string, in map[string]any) error {
	if r.updateFn != nil {
		return r.updateFn(ctx, r.client, id, in)
	}
	return r.entity.update(ctx, r.client, id, in, nil)
}

func (r *standardResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	plan := r.newModel()
	resp.Diagnostics.Append(req.Plan.Get(ctx, plan)...)
	prior := r.newModel()
	resp.Diagnostics.Append(req.State.Get(ctx, prior)...)
	if resp.Diagnostics.HasError() {
		return
	}

	extra := updateLegacyFields(ctx, req.Private, prior, plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	in := changedInput(plan.input(ctx, true), prior.input(ctx, true))

	// Nothing moved that the mutation could carry — a write-only attribute
	// dropped from the configuration is the plainest way here, since it plans as
	// a change the input has no way to express. There is then nothing to send,
	// and the read below is the whole of the update.
	if len(in) > 0 {
		// The mutation answers with the entity and that answer is deliberately
		// discarded: see the read below.
		if err := r.update(ctx, plan.id(), in); err != nil {
			resp.Diagnostics.AddError("Unable to update Linear "+r.kind, err.Error())
			return
		}
	}

	// State comes from a read, never from what the mutation reported back. An
	// xUpdate payload is not always caught up with the write it is answering:
	// `organizationUpdate` has replied `customersEnabled: true` to the very
	// mutation that set it to false, with `query organization` beside it already
	// reporting false. Decoding that reply into state hands Terraform a value
	// that is not the one it planned, and the apply dies with "provider produced
	// inconsistent result after apply" — on a change that in fact landed, so the
	// write is done and the state write is the only thing lost. One extra query
	// per update is what it costs to have state hold what is live either way.
	unavailable := r.refreshFields(ctx, plan, extra, false, &resp.State, &resp.Diagnostics)
	if resp.Private != nil {
		unavailable.save(ctx, resp.Private, &resp.Diagnostics)
	}
}

func (r *standardResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	state := r.newModel()
	resp.Diagnostics.Append(req.State.Get(ctx, state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.entity.remove(ctx, r.client, state.id()); err != nil {
		msg := r.deleteMsg
		if msg == "" {
			msg = "Unable to delete Linear " + r.kind
		}
		resp.Diagnostics.AddError(msg, err.Error())
	}
}

// ImportState takes the entity UUID; every other attribute comes from the read
// the framework runs straight afterwards.
func (r *standardResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// changedInput drops from a mutation input every field whose value has not
// moved, comparing against the same input built from the value the change
// starts out at — prior state on an update, the create response on the
// follow-up update after a create.
//
// Almost every attribute this provider models is Optional + Computed, which is
// what makes "an attribute the configuration leaves out keeps its live value"
// true. The cost is that the plan is full of live values the configuration never
// mentioned, and putting all of them back into the mutation echoes the whole
// entity on every apply. Linear rejects at least one such echo outright —
// `teamUpdate` answers `invalid input: team owners not available` when it
// receives a team's own unchanged `securitySettings` on a workspace whose plan
// has no team owners — which made every in-place update of a team fail
// regardless of what the configuration had changed. Diffing keeps the promise
// while sending nothing Linear can object to.
//
// A key `before` does not carry is always sent: that is an attribute with no
// comparison value rather than an unchanged one, which is what the write-only
// attributes are on the create path — Linear accepts them and never returns
// them, so the response they would be compared against cannot hold them.
//
// Both sides are built by the same code, so a JSON attribute is compared as
// decoded values rather than as text and a reformatted but equivalent document
// is correctly seen as unchanged.
func changedInput(in, before map[string]any) map[string]any {
	for key, was := range before {
		if reflect.DeepEqual(in[key], was) {
			delete(in, key)
		}
	}
	return in
}
