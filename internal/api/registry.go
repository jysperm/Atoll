// Package api defines everything the owner can do with their instance, once.
// Each operation is served both as an MCP tool and as an HTTP endpoint, so
// the web interface, the mobile app and the owner's agent all have exactly
// the same abilities.
package api

import (
	"context"
	"encoding/json"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type Op struct {
	Name string
	// Public operations need no login. They serve the site's visitors and are
	// not offered as MCP tools.
	Public bool
	// Proactive operations are for what agents do on their own. Agents are
	// offered them only while the owner wants that.
	Proactive bool

	call     func(ctx context.Context, input json.RawMessage) (any, error)
	register func(server *mcp.Server)
}

func (o *Op) Call(ctx context.Context, input json.RawMessage) (any, error) {
	return o.call(ctx, input)
}

type Registry struct {
	ops   map[string]*Op
	order []*Op
}

func (r *Registry) Get(name string) *Op { return r.ops[name] }

func (r *Registry) RegisterTools(server *mcp.Server, proactive bool) {
	for _, op := range r.order {
		if !op.Public && (proactive || !op.Proactive) {
			op.register(server)
		}
	}
}

type opOption func(*Op, *mcp.Tool)

func public() opOption {
	return func(o *Op, _ *mcp.Tool) { o.Public = true }
}

func proactive() opOption {
	return func(o *Op, _ *mcp.Tool) { o.Proactive = true }
}

// readOnly marks an operation that changes nothing, so MCP clients need not
// ask before calling it.
func readOnly() opOption {
	return func(_ *Op, t *mcp.Tool) {
		t.Annotations.ReadOnlyHint = true
	}
}

func destructive() opOption {
	return func(_ *Op, t *mcp.Tool) {
		yes := true
		t.Annotations.DestructiveHint = &yes
	}
}

type OK struct {
	OK bool `json:"ok"`
}

var ok = OK{OK: true}

// add registers an operation. The input and output types double as the
// schema MCP clients are given, with descriptions read from jsonschema tags.
func add[In, Out any](r *Registry, name, description string, fn func(ctx context.Context, in In) (Out, error), opts ...opOption) {
	no := false
	tool := &mcp.Tool{Name: name, Description: description, Annotations: &mcp.ToolAnnotations{DestructiveHint: &no}}
	op := &Op{Name: name}
	for _, opt := range opts {
		opt(op, tool)
	}
	op.call = func(ctx context.Context, input json.RawMessage) (any, error) {
		var in In
		if len(input) > 0 && string(input) != "null" {
			if err := json.Unmarshal(input, &in); err != nil {
				return nil, &inputError{err}
			}
		}
		return fn(ctx, in)
	}
	op.register = func(server *mcp.Server) {
		mcp.AddTool(server, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
			out, err := fn(mcpContext(ctx), in)
			return nil, out, err
		})
	}
	if r.ops == nil {
		r.ops = map[string]*Op{}
	}
	if r.ops[name] != nil {
		panic("duplicate operation " + name)
	}
	r.ops[name] = op
	r.order = append(r.order, op)
}

type inputError struct{ err error }

func (e *inputError) Error() string { return "invalid input: " + e.err.Error() }

func IsInputError(err error) bool {
	_, ok := err.(*inputError)
	return ok
}
