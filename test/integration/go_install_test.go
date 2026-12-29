package integration_test

import (
	"encoding/json"
	"os"
	"os/exec"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// ── go install works (issues #1804 and #1811) ──────────────────────────
// `go install github.com/zeroedin/alloy@latest`, which the docs give as a way
// to install Alloy, refuses a module whose go.mod has a replace or an exclude
// directive.
//
// See PLAN.md → "Liquid library: liquidgo v5".

var _ = Describe("go install (issue #1811)", func() {
	It("accepts Alloy's go.mod", func() {
		// Read here too, so that `go test` runs this again when go.mod changes.
		_, err := os.ReadFile("../../go.mod")
		Expect(err).NotTo(HaveOccurred())
		out, err := exec.Command("go", "mod", "edit", "-json", "../../go.mod").Output()
		Expect(err).NotTo(HaveOccurred())

		var mod struct {
			Module           struct{ Path string }
			Replace, Exclude []json.RawMessage
		}
		Expect(json.Unmarshal(out, &mod)).To(Succeed())
		Expect(mod.Module.Path).To(Equal("github.com/zeroedin/alloy"), "sanity: Alloy's go.mod was read")
		Expect(mod.Replace).To(BeEmpty(), "go install refuses a module with a replace directive")
		Expect(mod.Exclude).To(BeEmpty(), "go install refuses a module with an exclude directive")
	})
})
