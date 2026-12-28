package integration_test

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gbytes"
	"github.com/onsi/gomega/gexec"
)

// copySite is a site that alloy dev or alloy serve runs on.
type copySite struct{ binary, root, base string }

func newCopySite(config string) *copySite {
	GinkgoHelper()
	binary, err := gexec.Build("github.com/zeroedin/alloy")
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(gexec.CleanupBuildArtifacts)
	s := &copySite{binary: binary, root: GinkgoT().TempDir()}
	s.write("alloy.config.yaml", "title: X\nbaseURL: http://localhost\n"+config)
	s.write("layouts/default.liquid", "<html><body>{{ content }}</body></html>")
	s.write("content/index.md", "---\ntitle: Home\nlayout: default\n---\nhome\n")
	s.write("static/ready.txt", "0")
	return s
}

func (s *copySite) write(rel, body string) {
	GinkgoHelper()
	path := filepath.Join(s.root, rel)
	Expect(os.MkdirAll(filepath.Dir(path), 0755)).To(Succeed())
	Expect(os.WriteFile(path, []byte(body), 0644)).To(Succeed())
}

func (s *copySite) read(rel string) string {
	b, err := os.ReadFile(filepath.Join(s.root, rel))
	if err != nil {
		return "none"
	}
	return string(b)
}

// start runs command until its watcher copies a changed file: "Serving at"
// prints before that. output is the output directory.
func (s *copySite) start(command, output string) {
	GinkgoHelper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	Expect(err).NotTo(HaveOccurred())
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	s.base = fmt.Sprintf("http://localhost:%d", port)
	out := gbytes.NewBuffer()
	cmd := exec.Command(s.binary, command, "--port", fmt.Sprint(port))
	cmd.Dir = s.root
	session, err := gexec.Start(cmd, out, out)
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(func() {
		session.Interrupt()
		Eventually(session, 10*time.Second).Should(gexec.Exit())
	})
	Eventually(out, 30*time.Second).Should(gbytes.Say(`Serving at http://localhost:\d+`))
	n := 0
	Eventually(func() string {
		n++
		s.write("static/ready.txt", fmt.Sprintf("ready %d", n))
		time.Sleep(200 * time.Millisecond)
		return s.read(output + "/ready.txt")
	}, 15*time.Second, 200*time.Millisecond).Should(HavePrefix("ready"), "the watcher never copied a file")
}
