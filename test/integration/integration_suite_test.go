package integration_test

import (
	"os"
	"strings"
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"

	// The specs run a compiled alloy, which `go test` doesn't know about. With
	// this import, a change in Alloy's code runs them again instead of
	// repeating the last result.
	_ "github.com/zeroedin/alloy/cmd"
)

func TestIntegration(t *testing.T) {
	RegisterFailHandler(Fail)
	// The same for main.go, which can't be imported: `go test` runs the specs
	// again when a file they looked at has changed.
	_, err := os.Stat("../../main.go")
	NewWithT(t).Expect(err).NotTo(HaveOccurred())
	RunSpecs(t, "Integration Suite")
}

// builtAlloys holds the path of each compiled alloy, by its build arguments.
var builtAlloys = map[string]string{}

// buildAlloy returns the path of an alloy binary. The first call with the same
// arguments for `go build` compiles it, and later calls share that copy, so a
// spec must not change or delete it.
func buildAlloy(args ...string) string {
	GinkgoHelper()
	key := strings.Join(args, " ")
	if path, ok := builtAlloys[key]; ok {
		return path
	}
	path, err := gexec.Build("github.com/zeroedin/alloy", args...)
	Expect(err).NotTo(HaveOccurred())
	builtAlloys[key] = path
	return path
}

var _ = AfterSuite(func() {
	gexec.CleanupBuildArtifacts()
})
