package integration_test

import (
	"os"
	"os/exec"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
)

// ── An unknown filter in a rendered partial fails the build (#1607) ────
// An unknown filter fails the build in a layout, in content and in a partial
// used with {% include %}. In a partial used with {% render %}, which gets a
// context of its own, it was ignored: the build passed and the value was
// printed unfiltered.
//
// See PLAN.md → "Unknown filters in partials (issue #1607)".

var _ = Describe("an unknown filter in a partial fails the build (issue #1607)", func() {
	var binary string

	BeforeEach(func() {
		var err error
		binary, err = gexec.Build("github.com/zeroedin/alloy")
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(gexec.CleanupBuildArtifacts)
	})

	// build makes a site with the given layout and partials, and builds it.
	build := func(layout string, partials map[string]string) (string, string, error) {
		GinkgoHelper()
		root := GinkgoT().TempDir()
		files := map[string]string{
			"alloy.config.yaml":      "title: X\nbaseURL: http://localhost\n",
			"layouts/default.liquid": layout,
			"content/index.md":       "---\ntitle: Home\nlayout: default\nitems: [a, b]\n---\nHome\n",
			"plugins/shout.js":       "export default function(alloy) { alloy.filter('shout', (s) => s + '!'); }\n",
		}
		for name, body := range partials {
			files["layouts/partials/"+name+".liquid"] = body
		}
		for rel, body := range files {
			path := filepath.Join(root, rel)
			Expect(os.MkdirAll(filepath.Dir(path), 0755)).To(Succeed())
			Expect(os.WriteFile(path, []byte(body), 0644)).To(Succeed())
		}
		cmd := exec.Command(binary, "build")
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		page, _ := os.ReadFile(filepath.Join(root, "_site", "index.html"))
		return string(out), string(page), err
	}

	fails := func(layout string, partials map[string]string) {
		GinkgoHelper()
		out, page, err := build(layout, partials)
		Expect(err).To(HaveOccurred(), "the build must fail, not print %q:\n%s", page, out)
		Expect(out).To(ContainSubstring("undefined filter upcse"))
		Expect(out).To(MatchRegexp(`file: +layouts/partials/card\.liquid:1\n`), "the error names the partial and its line")
	}

	It("fails with {% render %}", func() {
		fails(`{% render "partials/card", title: "hello" %}`,
			map[string]string{"card": "{{ title | upcse }}"})
	})

	It("fails with {% render %} for each item", func() {
		fails(`{% render "partials/card" for page.items as item %}`,
			map[string]string{"card": "{{ item | upcse }}"})
	})

	It("fails in a partial that a rendered partial renders", func() {
		fails(`{% render "partials/outer" %}`, map[string]string{
			"outer": `{% render "partials/card", title: "hello" %}`,
			"card":  "{{ title | upcse }}",
		})
	})

	It("fails with {% include %} (guard)", func() {
		fails(`{% include "partials/card", title: "hello" %}`,
			map[string]string{"card": "{{ title | upcse }}"})
	})

	It("still finds built-in and plugin filters in a rendered partial (guard)", func() {
		out, page, err := build(`{% render "partials/card", title: "hello" %}`,
			map[string]string{"card": "{{ title | upcase | shout }}"})
		Expect(err).NotTo(HaveOccurred(), out)
		Expect(page).To(ContainSubstring("HELLO!"))
	})
})
