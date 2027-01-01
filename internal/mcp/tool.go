package mcp

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/MartinSimango/ticketer/internal/service"
)

// tool is an MCP tool.
type tool struct {
	name        string
	description string
	effect      effect
	params      []param
	run         func(ctx context.Context, svc Services, args jsontext.Value) (output, error)
}

// effect is what a tool does to the data.
type effect int

const (
	reads    effect = iota // changes nothing
	adds                   // creates something each time
	changes                // overwrites; the same call again changes nothing more
	destroys               // deletes; the same call again changes nothing more
	runs                   // up to a plugin, also outside Ticketer; the same call again does it again
)

// output is what a tool answers with.
type output struct {
	data any
	// note is told to the agent separately, so that data keeps its shape.
	note string
}

// param is a tool's parameter.
type param struct {
	name        string
	kind        kind
	required    bool
	description string
	enum        []string
}

// kind is a parameter's type: its JSON schema, and its name for people.
type kind struct {
	schema map[string]any
	name   string
}

var (
	text    = kind{map[string]any{"type": "string"}, "a string"}
	integer = kind{map[string]any{"type": "integer", "minimum": 0}, "a whole number"}
	boolean = kind{map[string]any{"type": "boolean"}, "true or false"}
	object  = kind{map[string]any{"type": "object"}, "an object"}
	asked   = kind{map[string]any{"type": "array", "minItems": 1, "maxItems": service.MaxOpenQuestions, "items": map[string]any{
		"type": "object", "required": []string{"question"}, "additionalProperties": false,
		"properties": map[string]any{
			"question":   map[string]any{"type": "string", "description": "One question, which makes sense to someone who reads it weeks later without this conversation"},
			"choices":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Answers to choose from, if there are a few; the user can also write another one"},
			"suggestion": map[string]any{"type": "string", "description": "What you would pick, and why in a few words"},
		},
	}}, "an array of objects with question, and optionally choices and suggestion"}
	texts = kind{map[string]any{"type": "array", "items": map[string]any{"type": "string"}}, "an array of strings"}
)

// define builds a tool whose arguments are decoded into an A.
func define[A any](t tool, run func(ctx context.Context, svc Services, args A) (output, error)) tool {
	t.run = func(ctx context.Context, svc Services, raw jsontext.Value) (output, error) {
		var args A
		if err := json.Unmarshal(raw, &args); err != nil {
			return output{}, err // arguments has checked the types
		}
		return run(ctx, svc, args)
	}
	return t
}

func (t tool) definition() *sdk.Tool {
	properties := make(map[string]any, len(t.params))
	required := []string{}
	for _, p := range t.params {
		schema := map[string]any{"description": p.description}
		for k, v := range p.kind.schema {
			schema[k] = v
		}
		if p.enum != nil {
			schema["enum"] = p.enum
		}
		properties[p.name] = schema
		if p.required {
			required = append(required, p.name)
		}
	}
	schema := map[string]any{"type": "object", "properties": properties}
	if len(properties) > 0 {
		schema["additionalProperties"] = false
	}
	if len(required) > 0 {
		schema["required"] = required
	}
	return &sdk.Tool{
		Name:        t.name,
		Description: t.description,
		InputSchema: schema,
		Annotations: &sdk.ToolAnnotations{
			ReadOnlyHint:    t.effect == reads,
			DestructiveHint: new(t.effect == changes || t.effect == destroys || t.effect == runs),
			IdempotentHint:  t.effect != adds && t.effect != runs,
			OpenWorldHint:   new(t.effect == runs),
		},
	}
}

// arguments checks that raw has the required parameters and that all have the
// right type; the services check the values. null counts as left out, and
// unknown arguments are ignored.
func (t tool) arguments(raw []byte) (jsontext.Value, error) {
	if len(raw) == 0 {
		raw = []byte("{}")
	}
	var given map[string]jsontext.Value
	if err := json.Unmarshal(raw, &given); err != nil {
		return nil, errors.New("arguments must be a JSON object")
	}
	for _, p := range t.params {
		v, ok := given[p.name]
		if !ok || v.Kind() == jsontext.KindNull {
			if p.required {
				return nil, fmt.Errorf("%s is required", p.name)
			}
			continue
		}
		if !p.kind.accepts(v) {
			return nil, fmt.Errorf("%s must be %s", p.name, p.kind.name)
		}
	}
	return raw, nil
}

func (k kind) accepts(v jsontext.Value) bool {
	switch k.name {
	case text.name:
		return v.Kind() == jsontext.KindString
	case boolean.name:
		return v.Kind() == jsontext.KindTrue || v.Kind() == jsontext.KindFalse
	case object.name:
		return v.Kind() == jsontext.KindBeginObject
	case asked.name:
		var list []*service.Question
		return json.Unmarshal(v, &list) == nil && !slices.Contains(list, nil)
	case integer.name:
		var n int
		return json.Unmarshal(v, &n) == nil && n >= 0
	default:
		var list []*string
		if json.Unmarshal(v, &list) != nil {
			return false
		}
		for _, s := range list {
			if s == nil {
				return false
			}
		}
		return true
	}
}

// oneOf lists values for a description.
func oneOf(values []string) string { return strings.Join(values, ", ") }
