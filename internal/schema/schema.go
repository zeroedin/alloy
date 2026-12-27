// Package schema holds what Alloy's JSON Schemas are made of (issue #1548).
// The config's is in internal/config, and front matter's in internal/content,
// each beside the code that reads the values.
package schema

import (
	"encoding/json"
	"fmt"
	"io"
)

// Node is a JSON Schema (draft 2020-12), or a part of one: what a value can
// be. It has only the keywords Alloy's schemas use.
type Node struct {
	Schema      string           `json:"$schema,omitempty"`
	ID          string           `json:"$id,omitempty"`
	Title       string           `json:"title,omitempty"`
	Description string           `json:"description,omitempty"`
	Type        interface{}      `json:"type,omitempty"` // a type's name, or a list of them
	Const       interface{}      `json:"const,omitempty"`
	Enum        []string         `json:"enum,omitempty"`
	OneOf       []*Node          `json:"oneOf,omitempty"`
	Default     interface{}      `json:"default,omitempty"`
	Minimum     *float64         `json:"minimum,omitempty"`
	Maximum     *float64         `json:"maximum,omitempty"`
	Pattern     string           `json:"pattern,omitempty"`
	Items       *Node            `json:"items,omitempty"`
	Required    []string         `json:"required,omitempty"`
	Properties  map[string]*Node `json:"properties,omitempty"`
	// PatternProperties is for a key that isn't one of Alloy's own.
	PatternProperties map[string]*Node `json:"patternProperties,omitempty"`
	// AdditionalProperties is false when an object has only the keys in
	// Properties, or a Node for the values of the keys a site names itself.
	AdditionalProperties interface{} `json:"additionalProperties,omitempty"`
	// Experimental marks a feature that can still change.
	Experimental bool `json:"x-alloy-experimental,omitempty"`
}

// Number returns a pointer to n, for Minimum and Maximum.
func Number(n float64) *float64 {
	return &n
}

// ChangeFreqs are the values the sitemap protocol has for changefreq.
var ChangeFreqs = []string{"always", "hourly", "daily", "weekly", "monthly", "yearly", "never"}

// Publish makes n the whole schema that Alloy publishes as name.json with
// version, about subject.
func (n *Node) Publish(version, name, subject string) *Node {
	n.Schema = "https://json-schema.org/draft/2020-12/schema"
	n.ID = fmt.Sprintf("https://alloyssg.dev/schema/v%s/%s.json", version, name)
	n.Title = fmt.Sprintf("Alloy %s (v%s)", subject, version)
	return n
}

// Write writes n to w as indented JSON.
func (n *Node) Write(w io.Writer) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(n)
}
