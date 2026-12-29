package integration_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
)

// ── Tag pages come in a fixed order (issue #1814) ─────────────────────────
// Alloy walked the taxonomies and their terms in no particular order, so two
// builds of the same site gave a different sitemap.xml.
//
// See PLAN.md → "Order of taxonomy pages (issue #1814)".

var _ = Describe("the order of tag pages (issue #1814)", func() {
	const builds = 3

	var dir, alloy string

	write := func(name, text string) {
		GinkgoHelper()
		path := filepath.Join(dir, name)
		Expect(os.MkdirAll(filepath.Dir(path), 0o755)).To(Succeed())
		Expect(os.WriteFile(path, []byte(text), 0o644)).To(Succeed())
	}

	build := func() *gexec.Session {
		GinkgoHelper()
		cmd := exec.Command(alloy, "build", "--no-update-check")
		cmd.Dir = dir
		session, err := gexec.Start(cmd, GinkgoWriter, GinkgoWriter)
		Expect(err).NotTo(HaveOccurred())
		Eventually(session, 30*time.Second).Should(gexec.Exit())
		return session
	}

	// addresses lists the sitemap's addresses, without the site's own.
	addresses := func() []string {
		GinkgoHelper()
		xml, err := os.ReadFile(filepath.Join(dir, "_site", "sitemap.xml"))
		Expect(err).NotTo(HaveOccurred())
		var paths []string
		for _, m := range regexp.MustCompile(`<loc>https://example\.com([^<]*)</loc>`).FindAllStringSubmatch(string(xml), -1) {
			paths = append(paths, m[1])
		}
		return paths
	}

	BeforeEach(func() {
		dir = GinkgoT().TempDir()
		alloy = buildAlloy()
	})

	It("is by taxonomy and then by term, in every build", func() {
		write("alloy.config.yaml", "title: T\nbaseURL: https://example.com\n"+
			"taxonomies:\n  topics: {}\n  authors: {}\n  tags: {}\n")
		write("content/index.md", "---\ntitle: Home\n"+
			"topics: [web, api, cli, docs]\nauthors: [mia, ana, leo, kai]\ntags: [go, css, zsh, bash, html]\n---\nHi\n")
		for _, name := range []string{"topics", "authors", "tags"} {
			write("layouts/"+name+".liquid", "{{ taxonomy.term }}")
		}

		for range builds {
			Expect(build()).To(gexec.Exit(0))
			Expect(addresses()).To(Equal([]string{
				"/",
				"/authors/", "/authors/ana/", "/authors/kai/", "/authors/leo/", "/authors/mia/",
				"/tags/", "/tags/bash/", "/tags/css/", "/tags/go/", "/tags/html/", "/tags/zsh/",
				"/topics/", "/topics/api/", "/topics/cli/", "/topics/docs/", "/topics/web/",
			}))
		}
	})

	It("is the same for each language", func() {
		write("alloy.config.yaml", "title: T\nbaseURL: https://example.com\n"+
			"languages:\n  en: {title: E, weight: 1, root: true}\n  fr: {title: F, weight: 2}\n"+
			"taxonomies:\n  topics: {}\n  tags: {}\n")
		for _, lang := range []string{"en", "fr"} {
			write("content/"+lang+"/index.md", "---\ntitle: Home\ntopics: [web, api, cli]\ntags: [go, css, zsh, bash]\n---\nHi\n")
		}
		write("layouts/topics.liquid", "{{ taxonomy.term }}")
		write("layouts/tags.liquid", "{{ taxonomy.term }}")

		for range builds {
			Expect(build()).To(gexec.Exit(0))
			var en, fr []string
			for _, path := range addresses() {
				if rest, ok := strings.CutPrefix(path, "/fr/"); ok {
					fr = append(fr, "/"+rest)
				} else {
					en = append(en, path)
				}
			}
			want := []string{
				"/", "/tags/", "/tags/bash/", "/tags/css/", "/tags/go/", "/tags/zsh/",
				"/topics/", "/topics/api/", "/topics/cli/", "/topics/web/",
			}
			Expect(en).To(Equal(want), "English")
			Expect(fr).To(Equal(want), "French")
		}
	})

	It("decides which taxonomy without a layout the error names", func() {
		names := []string{"topics", "authors", "tags", "series", "kinds", "years"}
		config := "title: T\nbaseURL: https://example.com\ntaxonomies:\n"
		page := "---\ntitle: Home\n"
		for _, name := range names {
			config += fmt.Sprintf("  %s: {}\n", name)
			page += fmt.Sprintf("%s: [a]\n", name)
		}
		write("alloy.config.yaml", config)
		write("content/index.md", page+"---\nHi\n")

		for range builds {
			session := build()
			Expect(session).NotTo(gexec.Exit(0))
			Expect(string(session.Err.Contents())).To(ContainSubstring(`no layout found for taxonomy "authors"`))
		}
	})
})
