package content_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/zeroedin/alloy/internal/content"
	tmpl "github.com/zeroedin/alloy/internal/template"
)

// ── Render hooks keep the author's HTML in markup.inner (issue #1524) ─────
// A heading, blockquote or table render hook gets the element's rendered
// content as markup.inner. HTML the author wrote inside the element used to
// come out escaped there, whatever the site's setting: with a table hook, a
// <br> in a cell showed as text (issues #951 and #955 did that on purpose).
//
// The rule: markup.inner holds the same HTML the element has without the
// hook. It follows content.markdown.goldmark.unsafe, as the rest of the page
// does: HTML passes through when it is true, the default, and is left out
// when it is false.
//
// See PLAN.md → "Render hooks keep the author's HTML in markup.inner
// (issue #1524)".
var _ = Describe("Render hooks keep the author's HTML in markup.inner (issue #1524)", func() {
	hookRenderer := func(templateSrc string, ctx map[string]interface{}) (string, error) {
		engine := tmpl.NewLiquidEngine()
		tpl, err := engine.Parse("hook", []byte(templateSrc))
		if err != nil {
			return "", err
		}
		result, err := tpl.Render(ctx)
		if err != nil {
			return "", err
		}
		return string(result), nil
	}

	// Each hook wraps markup.inner, as a site's hook does.
	hooks := map[string]string{
		"heading":    `<h{{ markup.level }} id="{{ markup.id }}" class="hooked">{{ markup.inner }}</h{{ markup.level }}>`,
		"blockquote": `<aside class="hooked">{{ markup.inner }}</aside>`,
		"table":      `<div class="hooked">{{ markup.inner }}</div>`,
	}

	// render renders md with the hook for kind, or with no hook when kind
	// is empty.
	render := func(md, kind string, unsafe bool) string {
		GinkgoHelper()
		opts := content.MarkdownOptions{
			Unsafe: unsafe, Typographer: true, TemplateTags: true, AutoHeadingID: true,
		}
		if kind != "" {
			opts.Hooks = map[string]string{kind: hooks[kind]}
			opts.HookRenderer = hookRenderer
		}
		out, _, err := content.RenderMarkdown([]byte(md), content.CreateGoldmark(opts))
		Expect(err).NotTo(HaveOccurred())
		return string(out)
	}

	// Each case: Markdown with HTML inside the element, the HTML it must
	// come out with, and the tags that HTML is made of.
	cases := []struct {
		name, kind, md string
		want           []string
		tags           []string
	}{
		{"a heading", "heading", "## Press <kbd>Ctrl</kbd> now\n",
			[]string{"Press <kbd>Ctrl</kbd> now"}, []string{"kbd"}},
		{"a blockquote", "blockquote", "> Quote with <kbd>Esc</kbd> and **bold**\n",
			[]string{"Quote with <kbd>Esc</kbd> and <strong>bold</strong>"}, []string{"kbd"}},
		{"a blockquote that holds an HTML block", "blockquote", "> <div class=\"note\">a note</div>\n",
			[]string{`<div class="note">a note</div>`}, []string{"div"}},
		{"a blockquote that holds an HTML block of several lines", "blockquote",
			"> <div class=\"box\">\n>   <p>inside</p>\n> </div>\n",
			[]string{`<div class="box">`, "<p>inside</p>", "</div>"}, []string{"div"}},
		{"a table cell", "table", "| A |\n|---|\n| one<br>two |\n",
			[]string{"<td>one<br>two</td>"}, []string{"br"}},
	}

	for _, c := range cases {
		c := c
		It("keeps HTML in "+c.name, func() {
			plain := render(c.md, "", true)
			for _, w := range c.want {
				Expect(plain).To(ContainSubstring(w), "sanity: without a hook the HTML passes through")
			}

			hooked := render(c.md, c.kind, true)
			Expect(hooked).To(ContainSubstring(`class="hooked"`), "sanity: the hook ran")
			for _, w := range c.want {
				Expect(hooked).To(ContainSubstring(w),
					"markup.inner must hold the HTML the element has without the hook")
			}
			for _, tag := range c.tags {
				Expect(hooked).NotTo(ContainSubstring("&lt;"+tag),
					"the author's <%s> must not show as text", tag)
			}
		})

		// With unsafe: false, Goldmark leaves raw HTML out and puts a
		// comment in its place. A hook must not bring it back as text.
		It("leaves HTML out of "+c.name+" when unsafe is false", func() {
			plain := render(c.md, "", false)
			Expect(plain).To(ContainSubstring("<!-- raw HTML omitted -->"),
				"sanity: without a hook the HTML is left out")

			hooked := render(c.md, c.kind, false)
			Expect(hooked).To(ContainSubstring(`class="hooked"`), "sanity: the hook ran")
			Expect(hooked).To(ContainSubstring("<!-- raw HTML omitted -->"),
				"markup.inner must leave the HTML out, as the element does without the hook")
			for _, tag := range c.tags {
				Expect(hooked).NotTo(ContainSubstring("<"+tag), "the author's <%s> must be left out", tag)
				Expect(hooked).NotTo(ContainSubstring("&lt;"+tag), "the author's <%s> must not show as text", tag)
			}
		})
	}

	// markup.text is plain text for attributes, and a code block's
	// markup.inner is code to show. Both stay escaped.
	It("still escapes a heading's markup.text (guard)", func() {
		opts := content.MarkdownOptions{
			Unsafe: true, Typographer: true, TemplateTags: true, AutoHeadingID: true,
			Hooks:        map[string]string{"heading": `<h{{ markup.level }} aria-label="{{ markup.text }}"></h{{ markup.level }}>`},
			HookRenderer: hookRenderer,
		}
		out, _, err := content.RenderMarkdown([]byte("## Config <beta>\n"), content.CreateGoldmark(opts))
		Expect(err).NotTo(HaveOccurred())
		Expect(string(out)).To(ContainSubstring(`aria-label="Config &lt;beta&gt;"`))
	})

	It("still escapes a code block's markup.inner (guard)", func() {
		opts := content.MarkdownOptions{
			Unsafe: true, Typographer: true, TemplateTags: true,
			Hooks:        map[string]string{"codeblock": `<pre class="hooked">{{ markup.inner }}</pre>`},
			HookRenderer: hookRenderer,
		}
		out, _, err := content.RenderMarkdown([]byte("```html\none<br>two\n```\n"), content.CreateGoldmark(opts))
		Expect(err).NotTo(HaveOccurred())
		Expect(string(out)).To(ContainSubstring("one&lt;br&gt;two"))
	})
})
