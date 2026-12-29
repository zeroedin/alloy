package template_test

import (
	"context"
	"os"
	"path/filepath"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/Notifuse/liquidgo/v5/liquid"
	"github.com/Notifuse/liquidgo/v5/liquid/tags"

	"github.com/zeroedin/alloy/internal/template"
)

// ── Alloy's own assign tag (issue #1811) ───────────────────────────────
// liquidgo's {% assign %} walks the whole value to score it, for a limit
// that Alloy doesn't set. A layout that assigns a collection then walks
// every page of it, for every page of the site. Alloy uses its own tag,
// which assigns and doesn't score.
//
// The other specs compare the tag with liquidgo's own, so a liquidgo update
// that changes what assign does fails here.
//
// See PLAN.md → "Liquid library: liquidgo v5".

var _ = Describe("Alloy's assign tag (issue #1811)", func() {
	// ── The value isn't walked ──────────────────────────────────────
	// Each level holds the level below twice, so the value is 36 small lists
	// in memory, and walking it takes 2^36 steps: minutes on any computer.
	// Assigning it without a walk takes microseconds, so the time limit
	// doesn't depend on how fast the computer is.
	Describe("doesn't walk the value it assigns", func() {
		const levels = 36
		const limit = 10 * time.Second

		deep := func() map[string]interface{} {
			var value interface{} = "leaf"
			for i := 0; i < levels; i++ {
				value = []interface{}{value, value}
			}
			return map[string]interface{}{"deep": value}
		}

		// finishes fails when render takes longer than the limit. The render
		// can't be stopped: it goes on until the test process ends.
		finishes := func(render func() (string, error)) {
			GinkgoHelper()
			type result struct {
				out string
				err error
			}
			done := make(chan result, 1)
			go func() {
				out, err := render()
				done <- result{out, err}
			}()
			select {
			case r := <-done:
				Expect(r.err).NotTo(HaveOccurred())
				Expect(r.out).To(Equal("size 2"))
			case <-time.After(limit):
				Fail("assign walked the whole value: is liquidgo's own assign tag in use?")
			}
		}

		const source = `{% assign v = deep %}size {{ v.size }}`

		DescribeTable("in a template of the site",
			func(page string) {
				dir := GinkgoT().TempDir()
				Expect(os.WriteFile(filepath.Join(dir, "part.liquid"), []byte(source), 0o644)).To(Succeed())
				engine := template.NewLiquidEngineWithIncludes(dir)
				Expect(template.RegisterBuiltinFilters(engine)).To(Succeed())
				tpl, err := engine.Parse("page", []byte(page))
				Expect(err).NotTo(HaveOccurred())
				finishes(func() (string, error) {
					out, err := tpl.Render(deep())
					return string(out), err
				})
			},
			Entry("in the template itself", source),
			Entry("in a partial used with include", `{% include "part" %}`),
			Entry("in a partial used with render", `{% render "part", deep: deep %}`),
		)

		It("in RenderTemplate, which has an environment of its own", func() {
			finishes(func() (string, error) {
				return template.RenderTemplate(source, "page.liquid", deep())
			})
		})
	})

	// ── Otherwise it's liquidgo's assign ────────────────────────────
	Describe("does what liquidgo's own tag does", func() {
		values := func() map[string]interface{} {
			return map[string]interface{}{
				"word": "hi",
				"n":    7,
				"list": []interface{}{"b", "a", "c"},
				"post": map[string]interface{}{"title": "Hello", "tags": []interface{}{"x", "y"}},
			}
		}

		// own renders source with liquidgo's standard tags and filters.
		own := func(source string) (string, error) {
			GinkgoHelper()
			env, err := liquid.NewEnvironment(liquid.EnvironmentConfig{
				ErrorMode: liquid.ErrorModeStrict,
				Tags:      tags.Standard(),
			})
			Expect(err).NotTo(HaveOccurred())
			tpl, err := liquid.ParseTemplate(source, &liquid.TemplateOptions{Environment: env})
			if err != nil {
				return "", err
			}
			res, err := tpl.Render(context.Background(), values(), liquid.WithStrictFilters())
			if err != nil {
				return "", err
			}
			return res.Output, nil
		}

		alloy := func(source string) (string, error) {
			engine := template.NewLiquidEngine()
			tpl, err := engine.Parse("page", []byte(source))
			if err != nil {
				return "", err
			}
			out, err := tpl.Render(values())
			return string(out), err
		}

		DescribeTable("gives the same output",
			func(source, expected string) {
				want, err := own(source)
				Expect(err).NotTo(HaveOccurred())
				Expect(want).To(Equal(expected), "liquidgo's own tag")

				got, err := alloy(source)
				Expect(err).NotTo(HaveOccurred())
				Expect(got).To(Equal(expected), "Alloy's tag")
			},
			Entry("a string", `{% assign x = "a" %}{{ x }}`, "a"),
			Entry("a value with filters",
				`{% assign x = word | upcase | append: "!" %}{{ x }}`, "HI!"),
			Entry("a list from a filter, by index and size",
				`{% assign x = "a,b,c" | split: "," %}{{ x[1] }}{{ x.size }}`, "b3"),
			Entry("a list from the data",
				`{% assign x = list %}{% for i in x %}{{ i }}{% endfor %}`, "bac"),
			Entry("an object",
				`{% assign x = post %}{{ x.title }} {{ x.tags | join: "+" }}`, "Hello x+y"),
			Entry("a name that is already set",
				`{% assign word = word | append: "?" %}{{ word }}`, "hi?"),
			Entry("a value that isn't there",
				`{% assign x = nope %}[{{ x }}]`, "[]"),
			Entry("a name with a dash",
				`{% assign my-x = n %}{{ my-x }}`, "7"),
			Entry("a name set in a loop, read after it",
				`{% for i in list %}{% assign last = i %}{% endfor %}{{ last }}`, "c"),
			Entry("whitespace control",
				`a {%- assign x = 1 -%} b {{- x }}`, "ab1"),
			Entry("a block with nothing but an assign writes nothing",
				`[{% if true %}  {% assign x = 1 %}  {% endif %}]{{ x }}`, "[]1"),
			Entry("the liquid tag",
				"{% liquid\nassign x = n | times: 2\necho x\n%}", "14"),
			Entry("inside a capture",
				`{% capture c %}{% assign x = "in" %}{{ x }}{% endcapture %}{{ c }}{{ x }}`, "inin"),
		)

		DescribeTable("rejects the same markup, with liquidgo's message",
			func(source string) {
				const message = "Syntax Error in 'assign' - Valid syntax: assign [var] = [source]"
				_, err := own(source)
				Expect(err).To(MatchError(ContainSubstring(message)), "liquidgo's own tag")
				_, err = alloy(source)
				Expect(err).To(MatchError(ContainSubstring(message)), "Alloy's tag")
			},
			Entry("no value", `{% assign x %}`),
			Entry("no name", `{% assign = 1 %}`),
			Entry("nothing at all", `{% assign %}`),
		)
	})
})
