package template_test

import (
	"fmt"
	"math"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	tmpl "github.com/zeroedin/alloy/internal/template"
)

// ── sort puts numbers before text (issue #1418) ─────────────────────────
// The sort filter compares values in one order, with or without a key:
//  1. numbers, smallest first: ints and floats, negatives and fractions
//     included, and strings of digits only, however long;
//  2. everything else, as text;
//  3. missing or nil values, last.
//
// Equal values keep their input order.
//
// Before, a number and a text value compared as two strings. So 2 < 10
// (numbers), "10" < "1a" and "1a" < "2" (strings) made a loop, and the
// result depended on the input order.
//
// See PLAN.md → "How the sort filter compares values".
var _ = Describe("sort puts numbers before text (issue #1418)", func() {
	// perms returns every order of vals.
	var perms func(vals []interface{}) [][]interface{}
	perms = func(vals []interface{}) [][]interface{} {
		if len(vals) <= 1 {
			return [][]interface{}{append([]interface{}{}, vals...)}
		}
		var out [][]interface{}
		for i := range vals {
			rest := append(append([]interface{}{}, vals[:i]...), vals[i+1:]...)
			for _, p := range perms(rest) {
				out = append(out, append([]interface{}{vals[i]}, p...))
			}
		}
		return out
	}

	// items wraps each value as {"v": value}, or {} for a missing value.
	items := func(vals []interface{}) []interface{} {
		out := make([]interface{}, len(vals))
		for i, v := range vals {
			if v == absent {
				out[i] = map[string]interface{}{}
				continue
			}
			out[i] = map[string]interface{}{"v": v}
		}
		return out
	}

	// show prints a sorted list as 2;10;1a;, with - for a missing value.
	show := func(result interface{}, byKey bool) string {
		var b strings.Builder
		for _, item := range result.([]interface{}) {
			v := item
			if byKey {
				m := item.(map[string]interface{})
				var ok bool
				if v, ok = m["v"]; !ok {
					b.WriteString("-;")
					continue
				}
			}
			fmt.Fprintf(&b, "%v;", v)
		}
		return b.String()
	}

	Describe(`with "2", "10" and "1a"`, func() {
		for _, p := range perms([]interface{}{"2", "10", "1a"}) {
			in := p
			It(fmt.Sprintf("sorts %v as 2, 10, 1a by key", in), func() {
				Expect(show(tmpl.Sort(items(in), "v"), true)).To(Equal("2;10;1a;"))
			})
			It(fmt.Sprintf("sorts %v as 2, 10, 1a with no key", in), func() {
				Expect(show(tmpl.Sort(in), false)).To(Equal("2;10;1a;"))
			})
		}
	})

	Describe("with every kind of value", func() {
		// -3 and 10 are ints, 1.5 a float, "2" a digit-only string. "1a",
		// "b" and "-1" are text: "-1" has a sign, so it isn't digits only.
		want := "-3;1.5;2;10;-1;1a;b;-;"
		for _, in := range [][]interface{}{
			{"b", 10, absent, "1a", 1.5, "-1", "2", -3},
			{absent, "1a", "2", "b", -3, 10, "-1", 1.5},
			{"2", "-1", 1.5, absent, 10, "b", -3, "1a"},
		} {
			in := in
			It(fmt.Sprintf("sorts %v as numbers, then text, then missing", in), func() {
				Expect(show(tmpl.Sort(items(in), "v"), true)).To(Equal(want))
			})
		}
	})

	// A digit-only string too long for a float64 (400 digits) is still a
	// number (issue #1443). strconv.ParseFloat gives +Inf and an error for it.
	It("sorts a 400-digit string as a number, before text and after smaller numbers", func() {
		huge := strings.Repeat("9", 400)
		for _, in := range [][]interface{}{
			{"!", huge, 5},
			{huge, 5, "!"},
		} {
			Expect(show(tmpl.Sort(items(in), "v"), true)).To(Equal("5;" + huge + ";!;"))
			Expect(show(tmpl.Sort(in), false)).To(Equal("5;" + huge + ";!;"))
		}
	})

	// Issue #1443: a digit-only string is a number however long it is, as in
	// a collection's sortBy. 9223372036854775808 is one past the largest
	// int64.
	for _, in := range [][]interface{}{
		{"9223372036854775808", "!"},
		{"!", "9223372036854775808"},
	} {
		in := in
		It(fmt.Sprintf("sorts %v as a number, then text, when the digits don't fit in an int", in), func() {
			Expect(show(tmpl.Sort(items(in), "v"), true)).To(Equal("9223372036854775808;!;"))
			Expect(show(tmpl.Sort(in), false)).To(Equal("9223372036854775808;!;"))
		})
	}

	// Issue #1443: two whole numbers compare exactly, however large. A
	// float64 holds whole numbers exactly only up to 2^53, so 2^53 + 1 and
	// 2^53 came out equal and kept their input order.
	Describe("with whole numbers above 2^53", func() {
		for _, c := range []struct {
			name string
			in   []interface{}
			want string
		}{
			{"ints", []interface{}{int64(9007199254740993), int64(9007199254740992)},
				"9007199254740992;9007199254740993;"},
			// YAML front matter gives a plain int, not an int64.
			{"plain ints", []interface{}{int(9007199254740993), int(9007199254740992)},
				"9007199254740992;9007199254740993;"},
			{"digit-only strings", []interface{}{"9007199254740993", "9007199254740992"},
				"9007199254740992;9007199254740993;"},
			{"an int and a digit-only string", []interface{}{int64(9007199254740993), "9007199254740992"},
				"9007199254740992;9007199254740993;"},
			{"digit-only strings too long for an int", []interface{}{"100000000000000000001", "100000000000000000000"},
				"100000000000000000000;100000000000000000001;"},
			// As text, "1000…" comes before "9999…"; as float64, both are 1e20.
			{"digit-only strings of different lengths", []interface{}{"100000000000000000000", "99999999999999999999"},
				"99999999999999999999;100000000000000000000;"},
		} {
			c := c
			It("sorts "+c.name+" exactly", func() {
				Expect(show(tmpl.Sort(items(c.in), "v"), true)).To(Equal(c.want))
				Expect(show(tmpl.Sort(c.in), false)).To(Equal(c.want))
			})
		}
		It("keeps equal whole numbers in their input order (guard)", func() {
			in := []interface{}{
				map[string]interface{}{"v": "0007", "t": "first"},
				map[string]interface{}{"v": int64(7), "t": "second"},
			}
			out := tmpl.Sort(in, "v").([]interface{})
			Expect(out[0].(map[string]interface{})["t"]).To(Equal("first"))
		})
	})

	// labelled wraps each value as {"v": value, "t": label}.
	type lv struct {
		label string
		v     interface{}
	}
	labelled := func(vals []lv) []interface{} {
		out := make([]interface{}, len(vals))
		for i, x := range vals {
			out[i] = map[string]interface{}{"v": x.v, "t": x.label}
		}
		return out
	}
	labels := func(result interface{}) string {
		var b strings.Builder
		for _, item := range result.([]interface{}) {
			fmt.Fprintf(&b, "%v;", item.(map[string]interface{})["t"])
		}
		return b.String()
	}

	// Issue #1443: every number compares by its exact value, floats
	// included. Every finite float64 is an exact value too: F below is
	// exactly 2^53. Before, a whole number and a float compared as float64,
	// so 2^53 + 1 came out equal to F, F equal to 2^53, and 2^53 less than
	// 2^53 + 1. That isn't an order, and [H, F, L] came out unchanged.
	Describe("with whole numbers and floats near 2^53", func() {
		const (
			H = int64(9007199254740993) // 2^53 + 1
			L = int64(9007199254740992) // 2^53
		)
		F := float64(9007199254740992) // 2^53, exactly

		// order lists the labels: the ones in first, in their input order,
		// then last.
		order := func(in []lv, first map[string]bool, last string) string {
			var b strings.Builder
			for _, x := range in {
				if first[x.label] {
					b.WriteString(x.label + ";")
				}
			}
			return b.String() + last + ";"
		}

		var hfl [][]lv
		for _, p := range perms([]interface{}{"H", "F", "L"}) {
			row := make([]lv, len(p))
			for i, name := range p {
				row[i] = lv{name.(string), map[string]interface{}{"H": H, "F": F, "L": L}[name.(string)]}
			}
			hfl = append(hfl, row)
		}
		for _, in := range hfl {
			in := in
			names := make([]string, len(in))
			for i, x := range in {
				names[i] = x.label
			}
			It(fmt.Sprintf("sorts %v as 2^53 and 2^53.0 in their input order, then 2^53 + 1", names), func() {
				want := order(in, map[string]bool{"F": true, "L": true}, "H")
				Expect(labels(tmpl.Sort(labelled(in), "v"))).To(Equal(want), "by key")

				// With no key, the values themselves: H must come last.
				vals := make([]interface{}, len(in))
				for i, x := range in {
					vals[i] = x.v
				}
				out := tmpl.Sort(vals).([]interface{})
				Expect(out[2]).To(Equal(H), "with no key: %v", out)
			})
		}

		for _, c := range []struct {
			name string
			in   []lv
			want string
		}{
			// 9007199254740994 is a float64 exactly; 2^53 + 1 is not.
			{"a float above 2^53 and a whole number just below it (guard)",
				[]lv{{"F2", float64(9007199254740994)}, {"H", H}}, "H;F2;"},
			{"a digit-only string and a float just below it",
				[]lv{{"S", "9007199254740993"}, {"F", F}}, "F;S;"},
			{"a negative whole number and a negative float",
				[]lv{{"NF", float64(-9007199254740992)}, {"NH", int64(-9007199254740993)}}, "NH;NF;"},
			// math.MaxFloat64 has 309 digits; the 400-digit string is
			// larger, and still smaller than +Inf.
			{"infinities, a 400-digit string and the largest float",
				[]lv{{"INF", math.Inf(1)}, {"VAST", strings.Repeat("9", 400)}, {"MAX", math.MaxFloat64}, {"MINF", math.Inf(-1)}, {"NEG", -5}},
				"MINF;NEG;MAX;VAST;INF;"},
			// NaN has no value to compare. It comes after every other
			// number, and before text.
			{"NaN",
				[]lv{{"NAN", math.NaN()}, {"BANG", "!"}, {"INF", math.Inf(1)}, {"ONE", 1}},
				"ONE;INF;NAN;BANG;"},
		} {
			c := c
			It("sorts "+c.name+" by exact value", func() {
				Expect(labels(tmpl.Sort(labelled(c.in), "v"))).To(Equal(c.want))
			})
		}

		It("keeps 7, \"0007\" and 7.0 in their input order, as equal values (guard)", func() {
			for _, p := range perms([]interface{}{"I", "S", "F"}) {
				in := make([]lv, len(p))
				for i, name := range p {
					in[i] = lv{name.(string), map[string]interface{}{"I": 7, "S": "0007", "F": 7.0}[name.(string)]}
				}
				want := ""
				for _, x := range in {
					want += x.label + ";"
				}
				Expect(labels(tmpl.Sort(labelled(in), "v"))).To(Equal(want), "%v", p)
			}
		})
	})

	// Issue #1443: YAML reads an unquoted integer from 2^63 to 2^64 - 1 as a
	// uint64. It is a number like any other, compared by its exact value.
	// Before #1452, it sorted as text: after "1" and .inf, and in byte order
	// against another uint64.
	Describe("with uint64 values", func() {
		const big63 = uint64(9223372036854775808) // 2^63

		for _, c := range []struct {
			name string
			in   []lv
			want string
		}{
			{"a uint64 between a small number and +Inf",
				[]lv{{"BIG", big63}, {"INF", math.Inf(1)}, {"ONE", 1}}, "ONE;BIG;INF;"},
			// As text, "1000…" comes before "9999…".
			{"two uint64 values of different lengths",
				[]lv{{"TEN19", uint64(10000000000000000000)}, {"NINES", uint64(9999999999999999999)}}, "NINES;TEN19;"},
			{"a uint64 before text",
				[]lv{{"BANG", "!"}, {"BIG", big63}}, "BIG;BANG;"},
			{"a uint64 and the largest int64 (guard)",
				[]lv{{"BIG", big63}, {"MAX", int64(9223372036854775807)}}, "MAX;BIG;"},
			{"a uint64 and a float just above it",
				[]lv{{"F", float64(9223372036854777856)}, {"BIG", big63}}, "BIG;F;"},
		} {
			c := c
			It("sorts "+c.name+" by exact value", func() {
				Expect(labels(tmpl.Sort(labelled(c.in), "v"))).To(Equal(c.want), "by key")
				// With no key, the values themselves, in the same order.
				vals := make([]interface{}, len(c.in))
				byLabel := map[string]interface{}{}
				for i, x := range c.in {
					vals[i] = x.v
					byLabel[x.label] = x.v
				}
				var want []interface{}
				for _, label := range strings.Split(strings.TrimSuffix(c.want, ";"), ";") {
					want = append(want, byLabel[label])
				}
				Expect(tmpl.Sort(vals)).To(Equal(want), "with no key")
			})
		}

		It("keeps a uint64 and the same digits as a string in their input order, as equal values", func() {
			for _, in := range [][]lv{
				{{"U", big63}, {"S", "9223372036854775808"}},
				{{"S", "9223372036854775808"}, {"U", big63}},
			} {
				Expect(labels(tmpl.Sort(labelled(in), "v"))).To(Equal(in[0].label + ";" + in[1].label + ";"))
			}
		})
	})

	It("compares fractions as numbers (guard)", func() {
		in := []interface{}{2, 1.5, "10", 1.25}
		Expect(show(tmpl.Sort(items(in), "v"), true)).To(Equal("1.25;1.5;2;10;"))
	})

	It("keeps equal values in their input order (guard)", func() {
		in := []interface{}{
			map[string]interface{}{"v": "2", "t": "first"},
			map[string]interface{}{"v": 1},
			map[string]interface{}{"v": 2, "t": "second"},
		}
		out := tmpl.Sort(in, "v").([]interface{})
		Expect(out[1].(map[string]interface{})["t"]).To(Equal("first"))
		Expect(out[2].(map[string]interface{})["t"]).To(Equal("second"))
	})
})

// absent marks a value the item doesn't have. It prints as "missing" in
// spec names.
type absentValue struct{}

func (absentValue) String() string { return "missing" }

var absent = absentValue{}
