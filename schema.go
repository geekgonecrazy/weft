package weft

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
)

// SchemaID is the only accepted value of Definition.Schema.
const SchemaID = "weft.workflow.v1"

// ValueType is the color of a place / token / declared input. Token values are
// ordinary JSON values; the type is the color annotation that arcs and guards
// are checked against.
type ValueType string

const (
	TypeAny    ValueType = "any"
	TypeString ValueType = "string"
	TypeNumber ValueType = "number"
	TypeBool   ValueType = "bool"
	TypeObject ValueType = "object"
	TypeArray  ValueType = "array"
)

// EffectKind enumerates the only effect kinds a transition may have. The
// capability requirement of a tool transition derives from the TRANSITION
// (Effect.Tool), never from runtime model args.
type EffectKind string

const (
	EffectTool        EffectKind = "tool"        // calls an injected tool; capability = the named tool
	EffectGate        EffectKind = "gate"        // human approval gate; parks until approved
	EffectSubworkflow EffectKind = "subworkflow" // references another workflow by CID
	EffectNoop        EffectKind = "noop"        // pure data movement / transform
)

// InputDef is a named run input: at NewRun each input is deposited as one
// token into the place with the same name. Inputs are therefore the colored
// token types the caller must supply.
type InputDef struct {
	Name     string    `json:"name"`
	Type     ValueType `json:"type"`
	Required bool      `json:"required,omitempty"`
}

// Place is a typed place in the net. A place with no outgoing arcs from any
// transition is a SINK (implicit terminal place — the validator requires at
// least one reachable sink). Large payloads are referenced by CID string by
// convention; the kernel never inspects value contents except through guards
// and output transforms.
type Place struct {
	ID   string    `json:"id"`
	Type ValueType `json:"type"`
}

// InputArc consumes one token from a place. Label names the binding the token
// value is bound to for guards and output arcs (defaults to the place id).
// Pattern is an optional GuardExpr evaluated against the candidate token bound
// under the arc's label: only tokens passing the pattern are consumable.
type InputArc struct {
	Place   string     `json:"place"`
	Label   string     `json:"label,omitempty"`
	Pattern *GuardExpr `json:"pattern,omitempty"`
}

// Binding returns the effective binding label of the arc.
func (a InputArc) Binding() string {
	if a.Label != "" {
		return a.Label
	}
	return a.Place
}

// OutputArc produces one token into a place. The value comes from exactly one
// of:
//
//   - From (+ optional Path): copy the value bound under From (an input arc
//     label), optionally extracting a dot path out of it;
//   - Value: a literal JSON constant;
//   - neither: only on tool/subworkflow transitions, where the arc carries the
//     effect's result value.
//
// Type optionally narrows the produced token's color (defaults to the place's
// type; "any" places infer the color from the value).
type OutputArc struct {
	Place string    `json:"place"`
	Type  ValueType `json:"type,omitempty"`
	From  string    `json:"from,omitempty"`
	Path  string    `json:"path,omitempty"`
	Value any       `json:"value,omitempty"`
}

// Effect is what a transition does to the outside world (or nothing).
type Effect struct {
	Kind           EffectKind `json:"kind"`
	Tool           string     `json:"tool,omitempty"`            // kind=tool: the capability requirement
	Gate           string     `json:"gate,omitempty"`            // kind=gate: approval gate identifier
	SubworkflowCID string     `json:"subworkflow_cid,omitempty"` // kind=subworkflow
}

// Budget bounds a run. All fields optional; zero means unset.
type Budget struct {
	MaxFirings     int `json:"max_firings,omitempty"`      // firing attempts (incl. failed/parked)
	MaxWallSeconds int `json:"max_wall_seconds,omitempty"` // via the injected clock
	MaxTokens      int `json:"max_tokens,omitempty"`       // tokens created, initial inputs included
}

// Definition is the LLM-authored workflow document. Author it as JSON, parse
// with ParseDefinition (strict: unknown fields rejected), validate with
// Validate, then store immutable under DefinitionCID.
type Definition struct {
	Schema      string       `json:"schema"`
	Name        string       `json:"name,omitempty"`
	CID         string       `json:"cid,omitempty"` // filled by the store step; VerifyCID checks it
	Inputs      []InputDef   `json:"inputs,omitempty"`
	Places      []Place      `json:"places"`
	Transitions []Transition `json:"transitions"`
	Budget      *Budget      `json:"budget,omitempty"`
}

// Transition is a guarded, budgeted node of the net. Priority orders conflict
// resolution: lower fires first; ties break on transition id.
type Transition struct {
	ID       string      `json:"id"`
	Priority int         `json:"priority,omitempty"`
	In       []InputArc  `json:"in"`            // >= 1 input arc required
	Out      []OutputArc `json:"out,omitempty"` // zero arcs = pure consumer
	Guard    *GuardExpr  `json:"guard,omitempty"`
	Effect   Effect      `json:"effect"`
}

// ParseDefinition parses the JSON document strictly: unknown fields anywhere
// in the tree are rejected (the author is an LLM — typos must not silently
// vanish), and numbers decode as json.Number so literals are preserved
// byte-exact for hashing.
func ParseDefinition(data []byte) (*Definition, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	dec.UseNumber()
	var def Definition
	if err := dec.Decode(&def); err != nil {
		return nil, fmt.Errorf("workflow: definition does not parse: %w", err)
	}
	return &def, nil
}

// DefinitionCID computes the CID of def with its CID field cleared: hash of
// the canonical encoding (see CanonicalBytes). This is the identity the store
// step persists the definition under.
func DefinitionCID(def *Definition) (string, error) {
	if def == nil {
		return "", errors.New("workflow: nil definition")
	}
	cp := *def
	cp.CID = ""
	b, err := CanonicalBytes(&cp)
	if err != nil {
		return "", err
	}
	return CIDOf(b), nil
}

// VerifyCID checks the CID field (when set) against the content. A definition
// is immutable once stored; a mismatch means it was tampered with.
func (d *Definition) VerifyCID() error {
	if d == nil || d.CID == "" {
		return nil
	}
	got, err := DefinitionCID(d)
	if err != nil {
		return err
	}
	if got != d.CID {
		return fmt.Errorf("workflow: definition cid mismatch: field says %s, content hashes to %s", d.CID, got)
	}
	return nil
}

// Place returns the place with the given id, or nil.
func (d *Definition) Place(id string) *Place {
	for i := range d.Places {
		if d.Places[i].ID == id {
			return &d.Places[i]
		}
	}
	return nil
}

// Transition returns the transition with the given id, or nil.
func (d *Definition) Transition(id string) *Transition {
	for i := range d.Transitions {
		if d.Transitions[i].ID == id {
			return &d.Transitions[i]
		}
	}
	return nil
}

// Input returns the input definition with the given name, or nil.
func (d *Definition) Input(name string) *InputDef {
	for i := range d.Inputs {
		if d.Inputs[i].Name == name {
			return &d.Inputs[i]
		}
	}
	return nil
}

// TypeOf infers the color of a decoded JSON value. Unknown Go types and nil
// map to TypeAny.
func TypeOf(v any) ValueType {
	switch v.(type) {
	case nil:
		return TypeAny
	case string:
		return TypeString
	case bool:
		return TypeBool
	case json.Number, float64, float32, int, int32, int64:
		return TypeNumber
	case map[string]any:
		return TypeObject
	case []any:
		return TypeArray
	default:
		return TypeAny
	}
}

// ValueMatchesType reports whether value v fits declared color t. Only
// generic JSON shapes (map[string]any, []any, json.Number / float64 / ints)
// are recognized; anything else only fits TypeAny.
func ValueMatchesType(v any, t ValueType) bool {
	switch t {
	case TypeAny:
		return true
	case TypeString:
		_, ok := v.(string)
		return ok
	case TypeBool:
		_, ok := v.(bool)
		return ok
	case TypeNumber:
		_, ok := asNum(v)
		return ok
	case TypeObject:
		_, ok := v.(map[string]any)
		return ok
	case TypeArray:
		_, ok := v.([]any)
		return ok
	default:
		return false
	}
}

// ValidType reports whether s is a known ValueType spelling.
func ValidType(s string) bool {
	switch ValueType(s) {
	case TypeAny, TypeString, TypeNumber, TypeBool, TypeObject, TypeArray:
		return true
	}
	return false
}
