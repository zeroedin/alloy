// Package sitetime holds the site's time zone, set by the top-level
// `timezone` config key (issue #1553). A date written without an offset is
// read in that zone, and every date is shown in it. Without the key the
// zone is UTC, and every reader keeps the behavior it had before.
//
// Alloy builds one site per process, so the zone is held here rather than
// passed to each reader: front matter, data files, the date filter and
// permalink tokens. pipeline.Build sets it at the start of every build.
package sitetime

import (
	"strings"
	"sync/atomic"
	"time"

	"gopkg.in/yaml.v3"
)

// current is the site's zone, nil when the site sets none.
var current atomic.Pointer[time.Location]

// Set makes loc the site's zone. nil means the site sets none: dates are
// read and shown in UTC, as before the key existed. A site that sets
// `timezone: UTC` passes time.UTC, and its dates are shown in UTC.
func Set(loc *time.Location) {
	current.Store(loc)
}

// Location returns the site's zone: UTC when it sets none.
func Location() *time.Location {
	if loc := current.Load(); loc != nil {
		return loc
	}
	return time.UTC
}

// moment is the time the site is shown at, nil for the current time.
var moment atomic.Pointer[time.Time]

// SetNow makes t the time the site is shown at, for alloy dev --datetime
// (issue #1554). The zero time means the current time.
func SetNow(t time.Time) {
	if t.IsZero() {
		moment.Store(nil)
		return
	}
	moment.Store(&t)
}

// Now returns the time the site is shown at: the one SetNow set, which
// doesn't move on, else the current time.
func Now() time.Time {
	if t := moment.Load(); t != nil {
		return *t
	}
	return time.Now()
}

// NowSet reports whether the site is shown at a time SetNow set.
func NowSet() bool {
	return moment.Load() != nil
}

// Zoned reports whether the site sets a zone, UTC included. Readers leave
// their values as they were when it's false.
func Zoned() bool {
	return current.Load() != nil
}

// In returns t shown in the site's zone: the same moment.
func In(t time.Time) time.Time {
	if !Zoned() || t.IsZero() {
		return t
	}
	return t.In(Location())
}

// WallClock returns the wall-clock date and time of t, read in the site's
// zone. It's for a date that was written without an offset and decoded as
// UTC or as a "local" zone.
func WallClock(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), Location())
}

// HasOffset reports whether a YAML timestamp, as written, gives its zone:
// a Z or a numeric offset after the date. "2026-05-01" and
// "2026-05-01 09:00:00" have none.
func HasOffset(raw string) bool {
	raw = strings.TrimSpace(raw)
	if len(raw) <= len("2006-01-02") {
		return false
	}
	return strings.ContainsAny(raw[len("2006-01-02"):], "Zz+-")
}

// FromYAML returns a YAML timestamp in the site's zone. raw is the scalar
// as written and t is what yaml.v3 decoded it to: in UTC whether or not it
// had an offset.
func FromYAML(raw string, t time.Time) time.Time {
	if !Zoned() {
		return t
	}
	if HasOffset(raw) {
		return t.In(Location())
	}
	return WallClock(t)
}

// RelocateYAML rewrites, in place, each timestamp scalar under n that has
// no offset, so that it decodes to the same wall-clock time in the site's
// zone. Decode the node afterwards, then pass the result to InZone to
// show every date in the zone. It does nothing without a zone.
func RelocateYAML(n *yaml.Node) {
	if !Zoned() || n == nil {
		return
	}
	relocateYAML(n, map[*yaml.Node]bool{})
}

func relocateYAML(n *yaml.Node, seen map[*yaml.Node]bool) {
	if seen[n] {
		return
	}
	seen[n] = true
	if n.Kind == yaml.ScalarNode && n.ShortTag() == "!!timestamp" && !HasOffset(n.Value) {
		var t time.Time
		if err := n.Decode(&t); err == nil {
			// Written in UTC, so the moment is exact: RFC 3339 has no
			// seconds in an offset, and a zone's old local mean time can
			// have them (Los Angeles in 1880 was -07:52:58).
			n.Value = WallClock(t).UTC().Format(time.RFC3339Nano)
		}
		return
	}
	if n.Kind == yaml.MappingNode {
		// Only the values: a key such as 2026-05-01 decodes to the text
		// written, and rewriting it would change the key.
		for i := 1; i < len(n.Content); i += 2 {
			n.Content[i] = ownTimestamp(n.Content[i])
			relocateYAML(n.Content[i], seen)
		}
		return
	}
	for i, c := range n.Content {
		n.Content[i] = ownTimestamp(c)
		relocateYAML(n.Content[i], seen)
	}
}

// ownTimestamp returns, for an alias to a timestamp, a copy of the
// timestamp to put in the alias's place, so it can be relocated on its own.
// The anchor can be a key ("&release 2026-05-01: release"), which keeps its
// text, so the alias can't rely on the anchor being rewritten. Anything
// else comes back as it is.
func ownTimestamp(n *yaml.Node) *yaml.Node {
	if n.Kind != yaml.AliasNode || n.Alias == nil {
		return n
	}
	target := n.Alias
	if target.Kind != yaml.ScalarNode || target.ShortTag() != "!!timestamp" {
		return n
	}
	own := *target
	own.Anchor = ""
	return &own
}

// UnmarshalYAML is yaml.Unmarshal, with each timestamp that has no offset
// read in the site's zone. Without a zone it is yaml.Unmarshal. Pass the
// result to InZone to show every date in the zone.
func UnmarshalYAML(b []byte, out interface{}) error {
	if !Zoned() {
		return yaml.Unmarshal(b, out)
	}
	var node yaml.Node
	if err := yaml.Unmarshal(b, &node); err != nil {
		return err
	}
	// A document with nothing in it (only comments, say): yaml.Unmarshal
	// leaves out as it was, and so does this.
	if node.Kind == 0 {
		return nil
	}
	RelocateYAML(&node)
	return node.Decode(out)
}

// InZone returns v with every time.Time in it, in maps and slices at any
// depth, shown in the site's zone. A TOML local date or date-time, which
// has no offset, is read in the zone. Maps and slices are changed in
// place. It does nothing without a zone.
func InZone(v interface{}) interface{} {
	if !Zoned() {
		return v
	}
	return inZone(v)
}

func inZone(v interface{}) interface{} {
	switch val := v.(type) {
	case time.Time:
		return fromDecoded(val)
	case map[string]interface{}:
		for k, item := range val {
			val[k] = inZone(item)
		}
		return val
	case map[interface{}]interface{}:
		// yaml.v3 decodes a nested map with a key that isn't a string,
		// such as 1 or a date, to this. Only its values change.
		for k, item := range val {
			val[k] = inZone(item)
		}
		return val
	case []interface{}:
		for i, item := range val {
			val[i] = inZone(item)
		}
		return val
	case []map[string]interface{}:
		for _, m := range val {
			inZone(m)
		}
		return val
	}
	return v
}

// fromDecoded returns a decoded date in the site's zone. BurntSushi/toml
// marks a local date or date-time, written without an offset, with a zone
// of its own by name; its wall clock is read in the site's zone. A local
// time of day has no date, so it's left as it is.
func fromDecoded(t time.Time) time.Time {
	switch t.Location().String() {
	case "datetime-local", "date-local":
		return WallClock(t)
	case "time-local":
		return t
	}
	return In(t)
}
