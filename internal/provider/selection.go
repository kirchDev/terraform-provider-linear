package provider

import (
	"encoding/json"
	"fmt"
	"strings"
)

// These are the provider's fixed resource field lists, not user input. They
// contain field names, nested selections and constant pagination arguments.
// GraphQL.js checks the complete documents against the SDK in the test suite.
// A selected nullable field must still have a response key. Treating an
// omitted field as a zero value would turn a partial read into a state change.
func checkResourceFields(raw json.RawMessage, fields string) error {
	var values map[string]json.RawMessage
	if err := json.Unmarshal(raw, &values); err != nil {
		return fmt.Errorf("invalid Linear resource response: %w", err)
	}
	for _, field := range selectedFields(fields) {
		value, ok := values[field.name]
		if !ok {
			return fmt.Errorf("the Linear API omitted the selected field %s", field.name)
		}
		if field.children == "id" && !validNullableRef(value) {
			return fmt.Errorf("the Linear API returned an incomplete %s reference", field.name)
		}
	}
	return nil
}

func validNullableRef(raw json.RawMessage) bool {
	var relation ref
	return string(raw) == "null" || (json.Unmarshal(raw, &relation) == nil && relation.ID != "")
}

// selectedField is one field a selection block asks for.
type selectedField struct {
	name string
	// selection reports whether the field brought a selection set of its own —
	// `x { … }` rather than a bare `x`. A composite field must; a scalar cannot.
	selection bool
	children  string
}

// selectedFields returns the fields a selection block asks for at its own level.
// A nested selection contributes its own name only — `parent { id }` selects
// `parent` on this type and `id` on another one, which belongs to the child object.
func selectedFields(block string) []selectedField {
	var fields []selectedField
	for i := 0; i < len(block); {
		switch c := block[i]; {
		case c == '{':
			i = skipBalanced(block, i, '{', '}')
		case c == '(':
			i = skipBalanced(block, i, '(', ')')
		case identStart(c):
			j := i + 1
			for j < len(block) && identPart(block[j]) {
				j++
			}
			// Arguments sit between the name and its selection set —
			// `labels(first: 50) { … }` — so step over them before looking.
			k := skipSpace(block, j)
			if k < len(block) && block[k] == '(' {
				k = skipSpace(block, skipBalanced(block, k, '(', ')'))
			}
			field := selectedField{name: block[i:j]}
			i = k
			if k < len(block) && block[k] == '{' {
				field.selection = true
				i = skipBalanced(block, k, '{', '}')
				if i > k+1 {
					field.children = strings.TrimSpace(block[k+1 : i-1])
				}
			}
			fields = append(fields, field)
		default:
			i++
		}
	}
	return fields
}

func identStart(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func identPart(c byte) bool { return identStart(c) || (c >= '0' && c <= '9') }

func skipSpace(s string, i int) int {
	for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n' || s[i] == '\r' || s[i] == ',') {
		i++
	}
	return i
}

// skipBalanced returns the index just past the delimiter closing the one at i.
func skipBalanced(s string, i int, opener, closer byte) int {
	depth := 0
	for ; i < len(s); i++ {
		switch s[i] {
		case opener:
			depth++
		case closer:
			depth--
			if depth == 0 {
				return i + 1
			}
		}
	}
	return len(s)
}
