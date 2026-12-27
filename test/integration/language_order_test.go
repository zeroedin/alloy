package integration_test

import (
	"os"
	"os/exec"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
)

// ── Languages with the same weight (issue #1671) ────────────────────────
// Languages with the same weight, or none, came out in a random order, so
// page.translations changed from build to build. They're now in the order of
// their codes.
//
// See PLAN.md → "Languages with the same weight (issue #1671)".

var _ = Describe("Languages with the same weight (issue #1671)", func() {
	var binary, root string

	BeforeEach(func() {
		var err error
		binary, err = gexec.Build("github.com/zeroedin/alloy")
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(gexec.CleanupBuildArtifacts)
		root = GinkgoT().TempDir()
	})

	write := func(rel, body string) {
		GinkgoHelper()
		path := filepath.Join(root, rel)
		Expect(os.MkdirAll(filepath.Dir(path), 0755)).To(Succeed())
		Expect(os.WriteFile(path, []byte(body), 0644)).To(Succeed())
	}

	// translations builds a site with one page in each of 7 languages, and
	// returns the translations of the English one. A random order gives the
	// right one in less than 1 of 100 builds.
	translations := func(languages string) string {
		GinkgoHelper()
		write("alloy.config.yaml", "title: X\nbaseURL: http://localhost\nlanguages: "+languages+"\n")
		write("layouts/default.liquid", "{% for t in page.translations %}{{ t.lang }} {% endfor %}")
		for _, lang := range []string{"en", "fr", "de", "nl", "it", "es", "pt"} {
			write("content/"+lang+"/about.md", "---\ntitle: About\nlayout: default\n---\nx\n")
		}
		cmd := exec.Command(binary, "build")
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		Expect(err).NotTo(HaveOccurred(), string(out))
		b, err := os.ReadFile(filepath.Join(root, "_site/en/about/index.html"))
		Expect(err).NotTo(HaveOccurred())
		return string(b)
	}

	It("puts them in the order of their codes", func() {
		Expect(translations("{en: {}, fr: {}, de: {}, nl: {}, it: {}, es: {}, pt: {}}")).
			To(Equal("de es fr it nl pt "))
	})

	It("puts the weight first", func() {
		w := func(n string) string { return "{weight: " + n + "}" }
		Expect(translations("{en: " + w("1") + ", fr: " + w("2") + ", pt: " + w("2") + ", nl: " + w("3") +
			", de: " + w("3") + ", it: " + w("3") + ", es: " + w("3") + "}")).
			To(Equal("fr pt de es it nl "))
	})
})
