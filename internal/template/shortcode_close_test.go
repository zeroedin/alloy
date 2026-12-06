package template_test

import (
	"fmt"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/zeroedin/alloy/internal/template"
)

// ── Shortcodes next to raw, comment and doc (issue #1373) ───────────────
// Before a template is parsed, Alloy adds an {% endname %} after each
// inline use of a shortcode, so that every use parses as a block (issue
// #1367). It must leave {% raw %}, {% comment %} and {% doc %} regions as
// they are: a shortcode inside one is text, not a use.
//
// The cases below broke during review of #1372 and were fixed there, with
// no test. Each gives the output main gave before #1372.
//
// See PLAN.md → "Layouts, Partials, Shortcodes".
var _ = Describe("Shortcodes next to raw, comment and doc (issue #1373)", func() {
	// newEngine returns an engine with the shortcodes box and card, which
	// print <box [args]>body</box> and <card [args]>body</card>.
	newEngine := func() template.TemplateEngine {
		GinkgoHelper()
		engine := template.NewLiquidEngine()
		Expect(template.RegisterBuiltinFilters(engine)).To(Succeed())
		for _, name := range []string{"box", "card"} {
			name := name
			Expect(engine.AddTag(name, func(args []string, content string) string {
				return fmt.Sprintf("<%s %v>%s</%s>", name, args, content, name)
			})).To(Succeed())
		}
		return engine
	}

	check := func(src, want string) {
		GinkgoHelper()
		tpl, err := newEngine().Parse("page", []byte(src))
		Expect(err).NotTo(HaveOccurred())
		out, err := tpl.Render(map[string]interface{}{})
		Expect(err).NotTo(HaveOccurred())
		Expect(string(out)).To(Equal(want))
	}

	DescribeTable("a shortcode inside raw, comment or doc is text, not a use", check,
		Entry("raw",
			`{% raw %}{% box "r" %}{% endraw %}|{% box "a" %}`,
			`{% box "r" %}|<box [a]></box>`),
		Entry("comment",
			`{% comment %}{% box "r" %}{% endcomment %}|{% box "a" %}`,
			`|<box [a]></box>`),
		Entry("doc",
			`{% doc %}{% box "r" %}{% enddoc %}|{% box "a" %}`,
			`|<box [a]></box>`),
	)

	DescribeTable("templates that broke during review of #1372 give main's output", check,
		Entry("a raw region inside a block holds a use of the same shortcode",
			`{% box "a" %}{% raw %}{% box "r" %}{% endraw %}x{% endbox %}`,
			`<box [a]>{% raw %}{% box "r" %}{% endraw %}x</box>`),
		Entry("a raw region holds an unfinished tag",
			`{% raw %}{% unfinished {% endraw %}{% box "a" %}`,
			`{% unfinished <box [a]></box>`),
		Entry("a use inside {% liquid %}",
			"{% liquid\nbox \"a\"\n%}",
			`<box [a]></box>`),
		Entry("a block's end tag after a raw with no endraw",
			`{% box "a" %}{% raw %}{% endbox %}`,
			`<box [a]>{% raw %}</box>`),
		Entry(`an argument holds "{%"`,
			`{% box "{%" %}|after`,
			`<box [{%]></box>|after`),
		Entry("a raw region after a block whose body opens a raw",
			`{% box "a" %}{% raw %}{% endbox %}{% raw %}text{% endraw %}`,
			`<box [a]>{% raw %}</box>text`),
		Entry("an endraw with text after its name",
			`{% raw %}{% box "r" %}{% endraw ignored %}|{% box "a" %}`,
			`{% box "r" %}|<box [a]></box>`),
		Entry("a block's body holds nested comments with a use in them",
			`{% box "a" %}{% comment %}{% comment %}{% endcomment %}{% box "b" %}{% endcomment %}body{% endbox %}`,
			`<box [a]>{% comment %}{% comment %}{% endcomment %}{% box "b" %}{% endcomment %}body</box>`),
		Entry("nested comments hold a use, then a raw holds its end tag",
			`{% comment %}{% comment %}{% endcomment %}{% box "r" %}{% endcomment %}{% card "c" %}{% raw %}{% endbox %}{% endraw %}`,
			`<card [c]></card>{% endbox %}`),
	)

	// Three earlier versions of the step that closes inline shortcodes did
	// work that grew with the square of the number of tags: from 3.4s to
	// 36.6s on templates like these, which now parse in a few milliseconds.
	// Each check runs a template and one with 4 times as many tags. Work
	// that grows in step with the tags is about 4 times as much; work that
	// grows with the square is about 16 times as much.
	//
	// The step count is the main guard. It is exact, so it can't fail by
	// chance (issue #1483). The parse time is a backstop for work the count
	// doesn't cover: a loop added later without a count, or liquidgo's own
	// parse.
	Describe("work grows in step with the number of tags", func() {
		const size = 500

		templates := []struct {
			name  string
			build func(n int) string
		}{
			{"raw tags, then one endraw", func(n int) string {
				return strings.Repeat("{% raw %}", n) + `{% endraw %}{% box "a" %}`
			}},
			// Its slow versions (02868e1, 8656a97) took 23 times as long
			// with no more allocations than normal: they only re-read text.
			{"raw tags with no endraw", func(n int) string {
				return strings.Repeat("{% raw %}", n) + `{% box "a" %}`
			}},
			{"a comment holding comment and raw pairs, then an endraw, then uses", func(n int) string {
				return "{% comment %}" + strings.Repeat("{% comment %}{% raw %}", n) +
					"{% endraw %}" + strings.Repeat(`{% box "a" %}`, n)
			}},
		}

		// One step for each pass of any of the closer's loops, plus one for
		// each byte of text its searches read. 4 is exact linear growth.
		const maxStepGrowth = 6.0
		for _, tc := range templates {
			tc := tc
			It("closes a template with 4 times the tags in under 6 times the steps: "+tc.name, func() {
				small := template.CloseSteps(tc.build(size), "box", "card")
				large := template.CloseSteps(tc.build(4*size), "box", "card")
				Expect(small).To(BeNumerically(">", 0), "sanity: the closer's steps are counted")
				Expect(float64(large)/float64(small)).To(BeNumerically("<", maxStepGrowth),
					"%d tags: %d steps, %d tags: %d steps. A higher ratio means the work grows "+
						"with the square of the number of tags", size, small, 4*size, large)
			})
		}

		// parseTime returns how long one parse of src takes. Some of these
		// templates don't parse: only the time matters.
		parseTime := func(src string) time.Duration {
			engine := newEngine()
			start := time.Now()
			_, _ = engine.Parse("page", []byte(src))
			return time.Since(start)
		}

		// Normal growth measured 3.4 to 6.5; the slow versions 13 to 23. A
		// busy -race runner measured 8.33 on today's code, so the limit
		// leaves room for that and still catches the square's 16.
		const maxTimeGrowth = 12.0
		// The small and large templates are parsed in turn, five times each,
		// so that a busy stretch on the machine falls on both sizes, not
		// only one. The fastest parse of each size counts, so one slow parse
		// of either size is dropped.
		for _, tc := range templates {
			tc := tc
			It("parses a template with 4 times the tags in under 12 times as long: "+tc.name, func() {
				small, large := tc.build(size), tc.build(4*size)
				var bestSmall, bestLarge time.Duration
				for range 5 {
					if d := parseTime(small); bestSmall == 0 || d < bestSmall {
						bestSmall = d
					}
					if d := parseTime(large); bestLarge == 0 || d < bestLarge {
						bestLarge = d
					}
				}
				Expect(float64(bestLarge)/float64(bestSmall)).To(BeNumerically("<", maxTimeGrowth),
					"%d tags: %v, %d tags: %v. A higher ratio means parse time grows "+
						"with the square of the number of tags", size, bestSmall, 4*size, bestLarge)
			})
		}
	})
})
