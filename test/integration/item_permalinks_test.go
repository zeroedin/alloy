package integration_test

import (
	"os"
	"os/exec"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
)

// ── A permalink that comes from the item alone (issue #1675) ─────────────
// permalink: "{{ product.url }}" stopped the build. Alloy also works out a URL
// for the source page itself, which has no product, so that one was empty.
//
// See PLAN.md → "A permalink from the item alone (issue #1675)".

var _ = Describe("A permalink that comes from the item alone (issue #1675)", func() {
	var binary, root string

	BeforeEach(func() {
		var err error
		binary, err = gexec.Build("github.com/zeroedin/alloy")
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(gexec.CleanupBuildArtifacts)
		root = GinkgoT().TempDir()
	})

	// build builds a site with one page per product.
	build := func(products string) (string, error) {
		GinkgoHelper()
		for rel, body := range map[string]string{
			"alloy.config.yaml":      "title: X\nbaseURL: http://localhost\n",
			"layouts/default.liquid": "[{{ page.url }}] [{{ pagination.nextPage }}]",
			"data/products.yaml":     products,
			"content/products.md": "---\ntitle: Products\nlayout: default\npagination:\n  data: site.data.products\n" +
				"  perPage: 1\n  as: product\npermalink: \"{{ product.url }}\"\n---\nx\n",
		} {
			path := filepath.Join(root, rel)
			Expect(os.MkdirAll(filepath.Dir(path), 0755)).To(Succeed())
			Expect(os.WriteFile(path, []byte(body), 0644)).To(Succeed())
		}
		cmd := exec.Command(binary, "build")
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	It("puts each page at its item's URL", func() {
		out, err := build("- url: /shoes/\n- url: /hats/red/\n")
		Expect(err).NotTo(HaveOccurred(), out)
		b, err := os.ReadFile(filepath.Join(root, "_site/shoes/index.html"))
		Expect(err).NotTo(HaveOccurred())
		Expect(string(b)).To(Equal("[/shoes/] [/hats/red/]"))
		Expect(filepath.Join(root, "_site/hats/red/index.html")).To(BeAnExistingFile())
	})

	It("stops the build for an item without one", func() {
		out, err := build("- url: /shoes/\n- name: Hats\n")
		Expect(err).To(HaveOccurred())
		Expect(out).To(And(ContainSubstring("content/products.md"), ContainSubstring("rendered to empty string")))
	})
})
