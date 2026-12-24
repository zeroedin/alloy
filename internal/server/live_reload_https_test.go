package server_test

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/fastschema/qjs"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/zeroedin/alloy/internal/config"
	"github.com/zeroedin/alloy/internal/server"
)

// ── Live reload works when alloy dev is reached over HTTPS (issue #1556) ──
// alloy dev serves plain HTTP, but a reverse proxy, a tunnel or a hosted
// development environment can put HTTPS in front of it. The page is then
// https://, and browsers block a ws:// WebSocket from it: the constructor
// throws, so the page never reloads after a rebuild. The injected script has
// to connect with wss:// on an https: page, and ws:// otherwise.
//
// The specs run the script the server injects in QuickJS, with stand-ins for
// the browser's location and WebSocket. Like a browser, the WebSocket
// stand-in refuses ws:// from an https: page.
//
// See PLAN.md → "Live reload behind an HTTPS proxy (issue #1556)".

// reloadRun is what the live-reload script did on a stand-in page.
type reloadRun struct {
	Opened           []string `json:"opened"`           // addresses it opened a WebSocket to
	Error            string   `json:"error"`            // what the script threw, if anything
	HasOnMessage     bool     `json:"hasOnMessage"`     // it listens for reload messages
	HasOnClose       bool     `json:"hasOnClose"`       // it reloads after a dropped connection
	ReloadsOnMessage int      `json:"reloadsOnMessage"` // reloads after a {"type":"reload"} message
	ReloadsOnClose   int      `json:"reloadsOnClose"`   // reloads after the connection drops
}

// runReloadScript runs script on a stand-in page at protocol ("https:" or
// "http:") and host, then sends the socket a reload message and closes it.
func runReloadScript(script, protocol, host string) reloadRun {
	GinkgoHelper()
	rt, err := qjs.New()
	Expect(err).NotTo(HaveOccurred())
	defer rt.Close()

	page := fmt.Sprintf(`
var run = {opened: [], error: "", hasOnMessage: false, hasOnClose: false, reloadsOnMessage: 0, reloadsOnClose: 0};
var reloads = 0, socket = null;
var location = {protocol: %q, host: %q, reload: function () { reloads++; }};
function setTimeout(fn) { fn(); }
function WebSocket(url) {
  if (location.protocol === "https:" && url.indexOf("ws://") === 0) {
    throw new Error("An insecure WebSocket connection may not be initiated from a page loaded over HTTPS.");
  }
  run.opened.push(url);
  socket = this;
}
try {
%s
} catch (e) { run.error = String(e); }
if (socket) {
  run.hasOnMessage = typeof socket.onmessage === "function";
  run.hasOnClose = typeof socket.onclose === "function";
  if (run.hasOnMessage) socket.onmessage({data: JSON.stringify({type: "reload"})});
  run.reloadsOnMessage = reloads;
  if (run.hasOnClose) socket.onclose();
  run.reloadsOnClose = reloads - run.reloadsOnMessage;
}
JSON.stringify(run);
`, protocol, host, script)

	result, err := rt.Context().Eval("live-reload.js", qjs.Code(page))
	Expect(err).NotTo(HaveOccurred())
	defer result.Free()
	var run reloadRun
	Expect(json.Unmarshal([]byte(result.String()), &run)).To(Succeed())
	return run
}

var _ = Describe("Live reload behind an HTTPS proxy (issue #1556)", func() {
	// injectedScript serves a page from alloy dev and returns the body of
	// the live-reload <script> the server added to it.
	injectedScript := func() string {
		GinkgoHelper()
		root := GinkgoT().TempDir()
		Expect(os.MkdirAll(filepath.Join(root, "_site"), 0755)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(root, "_site", "index.html"),
			[]byte("<html><body>Home</body></html>"), 0644)).To(Succeed())
		srv := server.NewWithMode(&config.Config{
			Title:       "Test Site",
			ProjectRoot: root,
			Build:       config.BuildConfig{Output: "_site"},
		}, server.ModeDev)
		Expect(srv.Start(0)).To(Succeed())
		DeferCleanup(srv.Stop)

		resp, err := httpClient.Get(fmt.Sprintf("http://localhost:%d/", srv.Port()))
		Expect(err).NotTo(HaveOccurred())
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		Expect(err).NotTo(HaveOccurred())

		html := string(body)
		end := strings.LastIndex(html, "</script>")
		Expect(end).To(BeNumerically(">=", 0), "alloy dev must inject the live-reload script")
		start := strings.LastIndex(html[:end], "<script>")
		Expect(start).To(BeNumerically(">=", 0), "alloy dev must inject the live-reload script")
		script := html[start+len("<script>") : end]
		Expect(script).To(ContainSubstring("/_alloy/ws"), "this must be the live-reload script")
		return script
	}

	Context("on an https: page", func() {
		It("connects with wss:// to the page's own host", func() {
			run := runReloadScript(injectedScript(), "https:", "dev.example.test")

			Expect(run.Error).To(BeEmpty(),
				"the browser blocks ws:// from an https: page, so the script must not try it")
			Expect(run.Opened).To(Equal([]string{"wss://dev.example.test/_alloy/ws"}),
				"the proxy in front of alloy dev takes the wss:// connection and passes it on")
		})

		It("keeps the host's port", func() {
			run := runReloadScript(injectedScript(), "https:", "dev.example.test:8443")

			Expect(run.Opened).To(Equal([]string{"wss://dev.example.test:8443/_alloy/ws"}))
		})

		It("reloads the page after a rebuild", func() {
			run := runReloadScript(injectedScript(), "https:", "dev.example.test")

			Expect(run.HasOnMessage).To(BeTrue(), "the script must listen for reload messages")
			Expect(run.ReloadsOnMessage).To(Equal(1),
				`a {"type":"reload"} message reloads the page`)
		})

		It("reloads the page after the connection drops", func() {
			run := runReloadScript(injectedScript(), "https:", "dev.example.test")

			Expect(run.HasOnClose).To(BeTrue(),
				"the script must reload after a dropped connection, as when alloy dev restarts")
			Expect(run.ReloadsOnClose).To(Equal(1))
		})
	})

	// Guard: on http:// nothing changes.
	Context("on an http: page", func() {
		It("connects with ws:// to the page's own host, as before", func() {
			run := runReloadScript(injectedScript(), "http:", "localhost:3000")

			Expect(run.Error).To(BeEmpty())
			Expect(run.Opened).To(Equal([]string{"ws://localhost:3000/_alloy/ws"}))
			Expect(run.ReloadsOnMessage).To(Equal(1))
			Expect(run.ReloadsOnClose).To(Equal(1))
		})
	})
})
