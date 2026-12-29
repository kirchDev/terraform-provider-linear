package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/kirchDev/terraform-provider-linear/internal/client"
)

// Linear's mutations are strikingly regular: for an entity `x` there is
// xCreate(input: XCreateInput!), xUpdate(id: String!, input: XUpdateInput!) and
// xDelete(id: String!) (or xArchive where Linear soft-deletes), each returning
// an XPayload whose `x` field carries the entity. Reads go through the top-level
// x(id: String!) query. entity captures that regularity so a resource file only
// has to declare its selection set and its input mapping.

// entity is the GraphQL surface of one Linear entity.
type entity struct {
	// name is the query field and mutation prefix, e.g. "issueLabel".
	name string
	// payloadField defaults to name. Some mutations wrap the returned
	// entity under a shorter name, such as ProjectStatusPayload.status.
	payloadField string
	// typePrefix is the PascalCase input-type prefix, e.g. "IssueLabel" for
	// IssueLabelCreateInput. Derived from name when empty.
	typePrefix string
	// fields is the selection set every read uses.
	fields string
	// deleteVerb is the mutation suffix that removes the entity — "Delete" by
	// default, "Archive" for the entities Linear only soft-deletes.
	deleteVerb string
	// deleteOptions is a fixed GraphQL argument list for resources whose
	// deletion can otherwise affect other objects, such as parent teams.
	deleteOptions string
	// extraCreateArgs are additional create-mutation arguments beyond `input`,
	// keyed by argument name and holding the GraphQL type, e.g.
	// {"replaceTeamLabels": "Boolean"}.
	extraCreateArgs map[string]string
}

func (e entity) resultField() string {
	if e.payloadField != "" {
		return e.payloadField
	}
	return e.name
}

func (e entity) prefix() string {
	if e.typePrefix != "" {
		return e.typePrefix
	}
	return strings.ToUpper(e.name[:1]) + e.name[1:]
}

func (e entity) removeVerb() string {
	if e.deleteVerb != "" {
		return e.deleteVerb
	}
	return "Delete"
}

// create runs xCreate and decodes the created entity into out. extraArgs holds
// values for the arguments declared in extraCreateArgs.
func (e entity) create(ctx context.Context, c *client.Client, in map[string]any, extraArgs map[string]any, out any) error {
	op := e.name + "Create"

	params := []string{"$input: " + e.prefix() + "CreateInput!"}
	args := []string{"input: $input"}
	vars := map[string]any{"input": in}
	for arg, typ := range e.extraCreateArgs {
		v, ok := extraArgs[arg]
		if !ok {
			continue
		}
		params = append(params, "$"+arg+": "+typ)
		args = append(args, arg+": $"+arg)
		vars[arg] = v
	}

	doc := fmt.Sprintf("mutation %s(%s) {\n  %s(%s) {\n    success\n    %s { %s }\n  }\n}",
		op, strings.Join(params, ", "), op, strings.Join(args, ", "), e.resultField(), e.fields)
	return e.mutateInto(ctx, c, doc, vars, op, out)
}

// update runs xUpdate and decodes the updated entity into out. Callers pass nil
// and read the entity back instead, because an xUpdate payload does not always
// reflect the write it is answering. The document still selects the full field
// set even so: that is what keeps the mutation's selection set under the same
// validation the read's is, and Linear returns the payload either way.
func (e entity) update(ctx context.Context, c *client.Client, id string, in map[string]any, out any) error {
	op := e.name + "Update"
	doc := fmt.Sprintf("mutation %s($id: String!, $input: %sUpdateInput!) {\n  %s(id: $id, input: $input) {\n    success\n    %s { %s }\n  }\n}",
		op, e.prefix(), op, e.resultField(), e.fields)
	return e.mutateInto(ctx, c, doc, map[string]any{"id": id, "input": in}, op, out)
}

// read requires the requested entity. A failed direct lookup never proves deletion.
func (e entity) read(ctx context.Context, c *client.Client, id string, out any) error {
	doc := fmt.Sprintf("query %s($id: String!) {\n  %s(id: $id) { %s }\n}", e.name, e.name, e.fields)

	var data map[string]json.RawMessage
	if err := c.Query(ctx, doc, map[string]any{"id": id}, &data); err != nil {
		return err
	}
	return decodeField(data, e.name, out)
}

// remove requires positive confirmation even if the server reports a missing entity.
func (e entity) remove(ctx context.Context, c *client.Client, id string) error {
	op := e.name + e.removeVerb()
	args := "id: $id"
	if e.deleteOptions != "" {
		args += ", " + e.deleteOptions
	}
	doc := fmt.Sprintf("mutation %s($id: String!) {\n  %s(%s) { success }\n}", op, op, args)
	_, err := mutationPayload(ctx, c, doc, map[string]any{"id": id}, op)
	return err
}

// A successful transport with no GraphQL errors can still report success=false.
// Never commit Terraform state for a rejected or incomplete write.
func mutationPayload(ctx context.Context, c *client.Client, doc string, vars map[string]any, op string) (map[string]json.RawMessage, error) {
	var data map[string]json.RawMessage
	if err := c.Mutate(ctx, doc, vars, &data); err != nil {
		return nil, explainCompatibilityError(err, op, vars)
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(data[op], &payload); err != nil {
		return nil, fmt.Errorf("decoding %s payload: %w", op, err)
	}
	if string(payload["success"]) != "true" {
		return nil, fmt.Errorf("the Linear API did not confirm success for %s", op)
	}
	return payload, nil
}

func (e entity) mutateInto(ctx context.Context, c *client.Client, doc string, vars map[string]any, op string, out any) error {
	payload, err := mutationPayload(ctx, c, doc, vars, op)
	if err != nil {
		return err
	}
	// The remaining attributes can lag behind a successful write, but the
	// receipt must identify the object even when we plan a separate read.
	var receipt ref
	if err := decodeField(payload, e.resultField(), &receipt); err != nil {
		return err
	}
	if expected, ok := vars["id"].(string); receipt.ID == "" || (ok && !strings.EqualFold(receipt.ID, expected)) {
		return fmt.Errorf("the Linear API returned a missing or unexpected %s ID", e.name)
	}
	return decodeField(payload, e.resultField(), out)
}

// Required roots and payloads must be present. Callers handle legitimately
// nullable relationships only after verifying the parent they belong to.
func decodeField(obj map[string]json.RawMessage, field string, out any) error {
	raw, ok := obj[field]
	if !ok {
		return fmt.Errorf("the Linear API response omitted %s", field)
	}
	if string(raw) == "null" {
		return fmt.Errorf("the Linear API returned null for %s", field)
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("decoding %s: %w", field, err)
	}
	return nil
}

// Only a provider read with positive evidence of absence may return this
// sentinel. API errors cannot distinguish deletion from lost access.
var errConfirmedAbsent = errors.New("absent from the verified Linear scope")

func confirmedAbsence(field string) error {
	return fmt.Errorf("%s: %w", field, errConfirmedAbsent)
}

type pageInfo struct {
	HasNextPage *bool   `json:"hasNextPage"`
	EndCursor   *string `json:"endCursor"`
}

// A bad cursor must fail the read. Stopping early reports false deletions,
// while following a cursor twice can keep a refresh running forever.
func (p pageInfo) next(seen map[string]bool) (*string, error) {
	if p.HasNextPage == nil {
		return nil, fmt.Errorf("the Linear API omitted hasNextPage")
	}
	if !*p.HasNextPage {
		return nil, nil
	}
	if p.EndCursor == nil || *p.EndCursor == "" || seen[*p.EndCursor] {
		return nil, fmt.Errorf("the Linear API returned a missing or repeated pagination cursor")
	}
	seen[*p.EndCursor] = true
	return p.EndCursor, nil
}

// connection runs a paginated collection query and decodes every node into out
// (a pointer to a slice). params declares the query variables (e.g.
// "$filter: WorkflowStateFilter"), args the arguments passed to the collection
// field (e.g. "filter: $filter"); both may be empty.
//
// Pagination is followed to the end rather than capped: a workspace with more
// than one page of labels must not silently read half of them. Linear's page
// maximum is 250.
func connection[T any](ctx context.Context, c *client.Client, field, params, args, fields string, vars map[string]any, out *[]T) error {
	paramDecl := "$after: String"
	if params != "" {
		paramDecl = params + ", " + paramDecl
	}
	argList := "first: 250, after: $after"
	if args != "" {
		argList = args + ", " + argList
	}
	doc := fmt.Sprintf("query %s(%s) {\n  %s(%s) {\n    nodes { %s }\n    pageInfo { hasNextPage endCursor }\n  }\n}",
		field, paramDecl, field, argList, fields)

	return readConnection(ctx, c, doc, vars, out, field)
}

// readConnection follows the same cursor contract at the query root and on
// nested connections such as Team.gitAutomationStates and Organization.loops.
func readConnection[T any](ctx context.Context, c *client.Client, doc string, vars map[string]any, out *[]T, fields ...string) error {
	field := fields[len(fields)-1]
	seen := map[string]bool{}
	var after *string
	for {
		pageVars := map[string]any{"after": after}
		for k, v := range vars {
			pageVars[k] = v
		}

		var data map[string]json.RawMessage
		if err := c.Query(ctx, doc, pageVars, &data); err != nil {
			return err
		}
		for i, parent := range fields[:len(fields)-1] {
			var nested map[string]json.RawMessage
			if err := decodeField(data, parent, &nested); err != nil {
				return err
			}
			// A nested connection selected by parent UUID must belong to
			// that exact parent. A mismatched page can otherwise appear empty.
			if expected, ok := vars["id"].(string); i == 0 && ok {
				var actual string
				if expected == "" || json.Unmarshal(nested["id"], &actual) != nil || !strings.EqualFold(actual, expected) {
					return fmt.Errorf("the Linear API returned a different or missing %s UUID", parent)
				}
			}
			data = nested
		}
		if string(data[field]) == "null" {
			return fmt.Errorf("the Linear API returned a null %s connection", field)
		}
		var conn struct {
			Nodes    []T       `json:"nodes"`
			PageInfo *pageInfo `json:"pageInfo"`
		}
		if err := decodeField(data, field, &conn); err != nil {
			return err
		}
		if conn.PageInfo == nil || conn.Nodes == nil {
			return fmt.Errorf("the Linear API returned an incomplete %s connection", field)
		}
		*out = append(*out, conn.Nodes...)

		next, err := conn.PageInfo.next(seen)
		if err != nil || next == nil {
			return err
		}
		after = next
	}
}

// An empty settings collection alone may simply reflect a change in access.
// Check the current caller's authority for the exact team, including archives.
func confirmTeamAdministration(ctx context.Context, c *client.Client, teamID string) error {
	if teamID == "" {
		return fmt.Errorf("a team UUID is required to verify access")
	}
	filter := map[string]any{"id": map[string]any{"eq": teamID}}
	var teams []ref
	if err := connection(ctx, c, "administrableTeams", "$filter: TeamFilter!", "filter: $filter, includeArchived: true",
		"id", map[string]any{"filter": filter}, &teams); err != nil {
		return fmt.Errorf("unable to verify team administration access: %w", err)
	}
	if len(teams) != 1 || !strings.EqualFold(teams[0].ID, teamID) {
		return fmt.Errorf("cannot confirm administration access for team %q. Check the API key and team permissions", teamID)
	}
	return nil
}
