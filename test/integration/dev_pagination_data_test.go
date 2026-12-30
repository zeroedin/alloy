package integration_test

import (
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gbytes"
	"github.com/onsi/gomega/gexec"
)

// ── alloy dev: pages made from a data file, after edits to it (#1823, #1833) ──
// A page that gets its "pagination" from a _data.yaml showed only the first
// edit to its data file after a start. With languages, the translation of a
// page that pagination makes kept its old title and link.
//
// After each edit, the pages have to be those alloy build makes from the same
// files.
//
// See PLAN.md → "Rebuilds on a multilingual site (issues #1625, #1823)" and
// "Pagination from a _data.yaml in alloy dev (issue #1833)".

var _ = Describe("alloy dev: pages made from a data file, after edits to it (issues #1823, #1833)", func() {
	const (
		languages  = "languages:\n  en:\n    root: true\n  fr: {}\n"
		pagination = "pagination:\n  data: site.data.products\n  perPage: 1\n  as: product\npermalink: \"/shop/{{ product.slug }}/\"\n"
		mug        = "- slug: mug\n  price: 8\n"
		pen        = "- slug: pen\n  price: 2\n"
	)
	var binary string

	BeforeEach(func() {
		binary = buildAlloy()
	})

	write := func(root, rel, body string) {
		GinkgoHelper()
		path := filepath.Join(root, rel)
		Expect(os.MkdirAll(filepath.Dir(path), 0755)).To(Succeed())
		Expect(os.WriteFile(path, []byte(body), 0644)).To(Succeed())
	}

	newSite := func(files map[string]string) string {
		GinkgoHelper()
		root := GinkgoT().TempDir()
		write(root, "layouts/default.liquid", "{{ content }}{% for t in page.translations %}{{ t.lang }} {{ t.url }};{% endfor %}\n")
		write(root, "data/products.yaml", mug+pen)
		for rel, body := range files {
			write(root, rel, body)
		}
		return root
	}

	// pages is every page in root's output.
	pages := func(root string) map[string]string {
		files := map[string]string{}
		filepath.WalkDir(filepath.Join(root, "_site"), func(path string, d fs.DirEntry, err error) error {
			if err == nil && strings.HasSuffix(path, ".html") {
				rel, _ := filepath.Rel(root, path)
				b, _ := os.ReadFile(path) // a rebuild can be writing it
				files[filepath.ToSlash(rel)] = string(b)
			}
			return nil
		})
		return files
	}

	DescribeTable("shows every edit, as alloy build does", func(files map[string]string) {
		root, want := newSite(files), newSite(files)
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		Expect(err).NotTo(HaveOccurred())
		port := ln.Addr().(*net.TCPAddr).Port
		ln.Close()
		out := gbytes.NewBuffer()
		cmd := exec.Command(binary, "dev", "--port", fmt.Sprint(port))
		cmd.Dir = root
		session, err := gexec.Start(cmd, out, out)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(func() {
			session.Interrupt()
			Eventually(session, 10*time.Second).Should(gexec.Exit())
		})
		Eventually(out, 30*time.Second).Should(gbytes.Say(`Serving at http://localhost:\d+`))

		before := pages(root)
		for _, edit := range []struct{ name, products string }{
			{"a new price", strings.Replace(mug, "8", "9", 1) + pen},
			{"another new price", strings.Replace(mug, "8", "10", 1) + pen},
			{"a new slug", strings.Replace(mug, "mug", "cup", 1) + pen},
			{"another order", pen + mug},
			{"no products", "[]\n"},
		} {
			write(want, "data/products.yaml", edit.products)
			build := exec.Command(binary, "build")
			build.Dir = want
			output, err := build.CombinedOutput()
			Expect(err).NotTo(HaveOccurred(), string(output))
			after := pages(want)
			Expect(after).NotTo(Equal(before), edit.name)

			write(root, "data/products.yaml", edit.products)
			Eventually(func() map[string]string { return pages(root) }, 5*time.Second, 100*time.Millisecond).Should(Equal(after), "after "+edit.name)
			before = after
		}
	},
		Entry("with the pagination in a _data.yaml (issue #1833)", map[string]string{
			"alloy.config.yaml":       "title: X\nbaseURL: http://localhost\n",
			"content/shop/_data.yaml": pagination,
			"content/shop/product.md": "---\nlayout: default\n---\n{{ product.price }}\n",
		}),
		Entry("with the pagination in a _data.yaml, on a site with languages (issue #1833)", map[string]string{
			"alloy.config.yaml":          "title: X\nbaseURL: http://localhost\n" + languages,
			"content/en/about.md":        "---\nlayout: default\n---\nAbout\n",
			"content/fr/shop/_data.yaml": pagination,
			"content/fr/shop/product.md": "---\nlayout: default\n---\n{{ product.price }}\n",
		}),
		Entry("on the translation of a page with pagination (issue #1823)", map[string]string{
			"alloy.config.yaml":          "title: X\nbaseURL: http://localhost\n" + languages,
			"content/en/shop/product.md": "---\nlayout: default\n---\nOur shop\n",
			"content/fr/shop/product.md": "---\nlayout: default\n" + pagination + "---\n{{ product.price }}\n",
		}),
	)
})
