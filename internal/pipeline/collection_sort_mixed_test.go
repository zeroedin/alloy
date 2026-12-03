package pipeline_test

import (
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/zeroedin/alloy/internal/config"
	"github.com/zeroedin/alloy/internal/pipeline"
)

// ── A collection's sortBy puts numbers before text (issue #1418) ─────────
// A collection sorted by a front matter key compares values as the sort
// filter does: numbers first, in numeric order, then everything else as
// text. Missing values go last. order: "desc" reverses the numbers and the
// text, and missing values stay last.
//
// Before, a number and a text value compared as two strings. With weights
// "2", 10 and "1a", that made a loop (2 < 10, "10" < "1a", "1a" < "2"), so
// the order depended on the pages' paths.
//
// See PLAN.md → "How the sort filter compares values".
var _ = Describe("A collection's sortBy puts numbers before text (issue #1418)", Ordered, ContinueOnFailure, func() {
	titles := func(list string) string {
		return "{% for p in " + list + " %}{{ p.title }};{% endfor %}"
	}
	page := func(title, weight string) string {
		fm := "---\ntitle: " + title + "\n"
		if weight != "" {
			fm += "weight: " + weight + "\n"
		}
		return fm + "---\n" + strings.ToLower(title)
	}

	var out map[string]string
	BeforeAll(func() {
		files := map[string]string{
			"content/index.md": "---\ntitle: Home\nlayout: home\n---\nhome",

			// The same weights, "2", 10 and "1a", in three path orders.
			"content/mixa/a1.md": page("T2", `"2"`),
			"content/mixa/a2.md": page("T10", "10"),
			"content/mixa/a3.md": page("T1A", `"1a"`),
			"content/mixb/b1.md": page("T1A", `"1a"`),
			"content/mixb/b2.md": page("T10", "10"),
			"content/mixb/b3.md": page("T2", `"2"`),
			"content/mixc/c1.md": page("T2", `"2"`),
			"content/mixc/c2.md": page("T1A", `"1a"`),
			"content/mixc/c3.md": page("T10", "10"),

			// Every kind of value: ints (-3, 10), a float (1.5), a
			// digit-only string ("2"), text ("-1", "1a", "b") and none.
			"content/kinds/k1.md": page("B", `"b"`),
			"content/kinds/k2.md": page("TEN", "10"),
			"content/kinds/k3.md": page("NONE", ""),
			"content/kinds/k4.md": page("ONEA", `"1a"`),
			"content/kinds/k5.md": page("HALF", "1.5"),
			"content/kinds/k6.md": page("MINUSONE", `"-1"`),
			"content/kinds/k7.md": page("TWO", `"2"`),
			"content/kinds/k8.md": page("MINUSTHREE", "-3"),

			// A digit-only string too long for an int is still a number
			// (issue #1443). BANG's "!" sorts before digits as text.
			"content/big/b1.md": page("BANG", `"!"`),
			"content/big/b2.md": page("HUGE", `"9223372036854775808"`),

			// Whole numbers above 2^53 compare exactly (issue #1443).
			// Path order puts the larger first.
			"content/exact/e1.md": page("PLUSONE", "9007199254740993"),
			"content/exact/e2.md": page("TWO53", "9007199254740992"),
			"content/exact/e3.md": page("LONGPLUS", `"100000000000000000001"`),
			"content/exact/e4.md": page("LONG", `"100000000000000000000"`),

			// A 400-digit weight is still a number (issue #1443).
			"content/vast/v1.md": page("BANG", `"!"`),
			"content/vast/v2.md": page("VAST", `"`+strings.Repeat("9", 400)+`"`),
			"content/vast/v3.md": page("FIVE", "5"),

			// Every number compares by its exact value, floats included
			// (issue #1443). 9007199254740992.0 is a float, exactly 2^53:
			// equal to 2^53, less than 2^53 + 1. Equal values go by path.
			// Three path orders.
			"content/neara/a1.md": page("PLUSONE", "9007199254740993"),
			"content/neara/a2.md": page("FLOAT", "9007199254740992.0"),
			"content/neara/a3.md": page("TWO53", "9007199254740992"),
			"content/nearb/b1.md": page("TWO53", "9007199254740992"),
			"content/nearb/b2.md": page("PLUSONE", "9007199254740993"),
			"content/nearb/b3.md": page("FLOAT", "9007199254740992.0"),
			"content/nearc/c1.md": page("FLOAT", "9007199254740992.0"),
			"content/nearc/c2.md": page("TWO53", "9007199254740992"),
			"content/nearc/c3.md": page("PLUSONE", "9007199254740993"),

			// YAML's .inf and -.inf are floats. A 400-digit string is
			// finite: larger than the largest float, smaller than .inf.
			"content/inf/i1.md": page("INF", ".inf"),
			"content/inf/i2.md": page("VAST", `"`+strings.Repeat("9", 400)+`"`),
			"content/inf/i3.md": page("MINF", "-.inf"),
			"content/inf/i4.md": page("NEG", "-5"),

			// YAML reads an unquoted integer from 2^63 to 2^64 - 1 as a
			// uint64 (issue #1443). It is a number: after 1, before .inf
			// and text, and "1000…" after "9999…".
			"content/uint/u1.md": page("BANG", `"!"`),
			"content/uint/u2.md": page("TEN19", "10000000000000000000"),
			"content/uint/u3.md": page("INF", ".inf"),
			"content/uint/u4.md": page("NINES", "9999999999999999999"),
			"content/uint/u5.md": page("BIG", "9223372036854775808"),
			"content/uint/u6.md": page("ONE", "1"),

			// YAML's .nan comes after every other number, before text.
			"content/nan/n1.md": page("NAN", ".nan"),
			"content/nan/n2.md": page("BANG", `"!"`),
			"content/nan/n3.md": page("INF", ".inf"),
			"content/nan/n4.md": page("ONE", "1"),

			"layouts/home.liquid": "VAST[" + titles("collections.vast") + "] " +
				"NEARA[" + titles("collections.neara") + "] " +
				"NEARB[" + titles("collections.nearb") + "] " +
				"NEARC[" + titles("collections.nearc") + "] " +
				"INF[" + titles("collections.inf") + "] " +
				"NAN[" + titles("collections.nan") + "] " +
				"UINT[" + titles("collections.uint") + "] " +
				"EXACT[" + titles("collections.exact") + "] " +
				"BIG[" + titles("collections.big") + "] " +
				"MIXA[" + titles("collections.mixa") + "] " +
				"MIXB[" + titles("collections.mixb") + "] " +
				"MIXC[" + titles("collections.mixc") + "] " +
				"KINDS[" + titles("collections.kinds") + "] " +
				"KINDSDESC[" + titles("collections.kindsdesc") + "]",
		}
		// kindsdesc: the same pages as kinds, sorted desc.
		desc := map[string]string{}
		for rel, body := range files {
			if name, ok := strings.CutPrefix(rel, "content/kinds/"); ok {
				desc["content/kindsdesc/"+name] = body
			}
		}
		for rel, body := range desc {
			files[rel] = body
		}
		asc := &config.CollectionConfig{SortBy: "weight", Order: "asc"}
		cfg := &config.Config{
			Title:   "Collection Sort Mixed",
			BaseURL: "https://example.com",
			Build:   config.BuildConfig{Output: "_site"},
			Collections: map[string]*config.CollectionConfig{
				"big":       asc,
				"exact":     asc,
				"vast":      asc,
				"neara":     asc,
				"nearb":     asc,
				"nearc":     asc,
				"inf":       asc,
				"nan":       asc,
				"uint":      asc,
				"mixa":      asc,
				"mixb":      asc,
				"mixc":      asc,
				"kinds":     asc,
				"kindsdesc": {SortBy: "weight", Order: "desc"},
			},
		}
		result, err := pipeline.BuildWithContent(cfg, files, pipeline.BuildOptions{CaptureRenderedContent: true})
		Expect(err).NotTo(HaveOccurred())
		out = result.RenderedContent
	})

	It(`sorts "2", 10 and "1a" as 2, 10, 1a whatever the pages' paths`, func() {
		Expect(out["index.md"]).To(ContainSubstring("MIXA[T2;T10;T1A;]"))
		Expect(out["index.md"]).To(ContainSubstring("MIXB[T2;T10;T1A;]"))
		Expect(out["index.md"]).To(ContainSubstring("MIXC[T2;T10;T1A;]"))
	})
	It("sorts a digit-only string too long for an int as a number (guard)", func() {
		Expect(out["index.md"]).To(ContainSubstring("BIG[HUGE;BANG;]"))
	})
	It("sorts a 400-digit weight as a number, before text and after smaller numbers", func() {
		Expect(out["index.md"]).To(ContainSubstring("VAST[FIVE;VAST;BANG;]"))
	})
	It("sorts whole numbers above 2^53 exactly", func() {
		Expect(out["index.md"]).To(ContainSubstring("EXACT[TWO53;PLUSONE;LONG;LONGPLUS;]"))
	})
	It("sorts 2^53, 2^53 as a float and 2^53 + 1 by exact value, whatever the pages' paths", func() {
		Expect(out["index.md"]).To(ContainSubstring("NEARA[FLOAT;TWO53;PLUSONE;]"))
		Expect(out["index.md"]).To(ContainSubstring("NEARB[TWO53;FLOAT;PLUSONE;]"))
		Expect(out["index.md"]).To(ContainSubstring("NEARC[FLOAT;TWO53;PLUSONE;]"))
	})
	It("sorts -.inf first and .inf after a 400-digit weight", func() {
		Expect(out["index.md"]).To(ContainSubstring("INF[MINF;NEG;VAST;INF;]"))
	})
	It("sorts .nan after every other number, before text", func() {
		Expect(out["index.md"]).To(ContainSubstring("NAN[ONE;INF;NAN;BANG;]"))
	})
	It("sorts unquoted weights from 2^63 to 2^64 - 1 as numbers", func() {
		Expect(out["index.md"]).To(ContainSubstring("UINT[ONE;BIG;NINES;TEN19;INF;BANG;]"))
	})
	It("sorts numbers first, then text, then pages without the key", func() {
		Expect(out["index.md"]).To(ContainSubstring("KINDS[MINUSTHREE;HALF;TWO;TEN;MINUSONE;ONEA;B;NONE;]"))
	})
	It("reverses numbers and text with order: desc, and still puts pages without the key last", func() {
		Expect(out["index.md"]).To(ContainSubstring("KINDSDESC[B;ONEA;MINUSONE;TEN;TWO;HALF;MINUSTHREE;NONE;]"))
	})
})
