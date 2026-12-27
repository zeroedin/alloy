package output_test

import (
	"os"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/zeroedin/alloy/internal/output"
)

var _ = Describe("Output Writer", func() {

	Describe("File writing", func() {
		It("writes content to the correct output path", func() {
			tmpDir := GinkgoT().TempDir()
			content := []byte("<html><body>Hello</body></html>")

			err := output.WriteFile(tmpDir, "index.html", content)
			Expect(err).NotTo(HaveOccurred())

			written, err := os.ReadFile(filepath.Join(tmpDir, "index.html"))
			Expect(err).NotTo(HaveOccurred())
			Expect(written).To(Equal(content))
		})

		It("creates intermediate directories as needed", func() {
			tmpDir := GinkgoT().TempDir()
			content := []byte("<html><body>Post</body></html>")

			err := output.WriteFile(tmpDir, "blog/2024/my-post/index.html", content)
			Expect(err).NotTo(HaveOccurred())

			written, err := os.ReadFile(filepath.Join(tmpDir, "blog", "2024", "my-post", "index.html"))
			Expect(err).NotTo(HaveOccurred())
			Expect(written).To(Equal(content))
		})
	})

	// ── The last guard (issue #1773) ──────────────────────────────────

	// The build checks every URL before it writes. These two write the files,
	// so they refuse what a check missed.
	Describe("Paths outside the output directory (issue #1773)", func() {
		writers := map[string]func(dir, rel string) error{
			"WriteFile": func(dir, rel string) error { return output.WriteFile(dir, rel, []byte("x")) },
			"WriteFileCached": func(dir, rel string) error {
				return output.WriteFileCached(dir, rel, []byte("x"), output.NewDirectoryCache())
			},
		}

		DescribeTable("are refused", func(rel string) {
			for name, write := range writers {
				top := GinkgoT().TempDir()
				dir := filepath.Join(top, "a", "_site")
				Expect(write(dir, rel)).To(HaveOccurred(), name)
				Expect(os.ReadDir(top)).To(BeEmpty(), "%s may not even make a folder", name)
			}
		},
			Entry("one folder up", "../out/index.html"),
			Entry("with a slash first", "/../out/index.html"),
			Entry("with a folder first", "x/../../out/index.html"),
			Entry("a folder that starts like the output directory", "../_site-old/index.html"),
		)

		// Guard: an alias such as //old/ gives a path with a slash first.
		DescribeTable("aren't mixed up with paths inside", func(rel, file string) {
			for name, write := range writers {
				dir := GinkgoT().TempDir()
				Expect(write(dir, rel)).To(Succeed(), name)
				Expect(filepath.Join(dir, file)).To(BeAnExistingFile(), name)
			}
		},
			Entry("with a slash first", "/old/index.html", "old/index.html"),
			Entry("with .. that stays inside", "x/../old/index.html", "old/index.html"),
			Entry("with dots in a name", "v1..v2/index.html", "v1..v2/index.html"),
		)
	})

	// ── Pretty URL generation ─────────────────────────────────────────

	Describe("Pretty URL generation", func() {
		It("converts /about/ to about/index.html", func() {
			result := output.ComputeOutputPath("/about/")
			Expect(result).To(Equal("about/index.html"))
		})

		It("converts root / to index.html", func() {
			result := output.ComputeOutputPath("/")
			Expect(result).To(Equal("index.html"))
		})

		It("converts /blog/my-post/ to blog/my-post/index.html", func() {
			result := output.ComputeOutputPath("/blog/my-post/")
			Expect(result).To(Equal("blog/my-post/index.html"))
		})
	})

	// ── Multi-format output ───────────────────────────────────────────

	Describe("Multi-format output", func() {
		It("writes same page in multiple formats (html + json)", func() {
			tmpDir := GinkgoT().TempDir()
			formats := map[string][]byte{
				"html": []byte("<html><body>Hello</body></html>"),
				"json": []byte(`{"title":"Hello"}`),
			}

			err := output.WritePageFormats(tmpDir, "/about/", formats)
			Expect(err).NotTo(HaveOccurred())

			htmlContent, err := os.ReadFile(filepath.Join(tmpDir, "about", "index.html"))
			Expect(err).NotTo(HaveOccurred())
			Expect(htmlContent).To(Equal(formats["html"]))

			jsonContent, err := os.ReadFile(filepath.Join(tmpDir, "about", "index.json"))
			Expect(err).NotTo(HaveOccurred())
			Expect(jsonContent).To(Equal(formats["json"]))
		})
	})

	// ── permalink: false (no output) ──────────────────────────────────

	Describe("permalink: false pages", func() {
		It("ShouldWrite returns false for empty permalink", func() {
			// Guard: non-empty permalink must return true
			Expect(output.ShouldWrite("/about/")).To(BeTrue(),
				"guard: non-empty permalink must be writable")

			Expect(output.ShouldWrite("")).To(BeFalse(),
				"empty permalink (permalink: false) must not be written")
		})
	})

	// ── Alias output ──────────────────────────────────────────────────

	Describe("Alias output", func() {
		It("writes same content to all alias paths", func() {
			tmpDir := GinkgoT().TempDir()
			content := []byte("<html><body>About Us</body></html>")
			aliases := []string{"/about-us/", "/team/"}

			err := output.WriteAliases(tmpDir, aliases, content)
			Expect(err).NotTo(HaveOccurred())

			aboutUs, err := os.ReadFile(filepath.Join(tmpDir, "about-us", "index.html"))
			Expect(err).NotTo(HaveOccurred())
			Expect(aboutUs).To(Equal(content))

			team, err := os.ReadFile(filepath.Join(tmpDir, "team", "index.html"))
			Expect(err).NotTo(HaveOccurred())
			Expect(team).To(Equal(content))
		})
	})

	Describe("Output directory management", func() {
		It("cleans output directory when requested", func() {
			tmpDir := GinkgoT().TempDir()

			// Seed the directory with some files
			subDir := filepath.Join(tmpDir, "sub")
			Expect(os.MkdirAll(subDir, 0o755)).To(Succeed())
			Expect(os.WriteFile(filepath.Join(tmpDir, "old.html"), []byte("old"), 0o644)).To(Succeed())
			Expect(os.WriteFile(filepath.Join(subDir, "nested.html"), []byte("nested"), 0o644)).To(Succeed())

			err := output.CleanOutputDir(tmpDir)
			Expect(err).NotTo(HaveOccurred())

			entries, err := os.ReadDir(tmpDir)
			Expect(err).NotTo(HaveOccurred())
			Expect(entries).To(BeEmpty())
		})
	})

	// ── Directory cache (issue #365) ─────────────────────────────────
	// WriteFile calls os.MkdirAll per file. DirectoryCache tracks which
	// directories have been created so subsequent calls are a map lookup.

	Describe("DirectoryCache", func() {
		It("EnsureDir creates a directory that does not exist (issue #365)", func() {
			tmp := GinkgoT().TempDir()
			dc := output.NewDirectoryCache()
			dir := filepath.Join(tmp, "blog", "2024", "posts")
			err := dc.EnsureDir(dir)
			Expect(err).NotTo(HaveOccurred())
			info, statErr := os.Stat(dir)
			Expect(statErr).NotTo(HaveOccurred(),
				"EnsureDir must create the full directory tree including "+
					"intermediate directories (issue #365)")
			Expect(info.IsDir()).To(BeTrue())
		})

		It("EnsureDir skips already-created directories on subsequent calls (issue #365)", func() {
			tmp := GinkgoT().TempDir()
			dc := output.NewDirectoryCache()
			dir := filepath.Join(tmp, "about")
			Expect(dc.EnsureDir(dir)).To(Succeed())
			Expect(dc.EnsureDir(dir)).To(Succeed(),
				"EnsureDir must be idempotent — the second call for the same "+
					"directory must succeed without error (issue #365)")
		})

		It("EnsureDir creates deeply nested directory trees (issue #365)", func() {
			tmp := GinkgoT().TempDir()
			dc := output.NewDirectoryCache()
			dir := filepath.Join(tmp, "docs", "api", "v2", "endpoints", "users")
			Expect(dc.EnsureDir(dir)).To(Succeed())
			_, statErr := os.Stat(dir)
			Expect(statErr).NotTo(HaveOccurred(),
				"EnsureDir must handle deeply nested paths — os.MkdirAll "+
					"creates all intermediate components in one call")
		})
	})

	// ── Cached file writing (issue #678) ─────────────────────────────
	// WriteFileCached and WriteAliasesCached compose DirectoryCache with
	// os.WriteFile to skip redundant MkdirAll calls during output.

	Describe("WriteFileCached", func() {
		It("creates intermediate directories and writes file content (issue #678)", func() {
			tmp := GinkgoT().TempDir()
			dc := output.NewDirectoryCache()
			body := []byte("<html><body>Cached Write</body></html>")

			err := output.WriteFileCached(tmp, "blog/2024/post/index.html", body, dc)
			Expect(err).NotTo(HaveOccurred())

			written, readErr := os.ReadFile(filepath.Join(tmp, "blog", "2024", "post", "index.html"))
			Expect(readErr).NotTo(HaveOccurred())
			Expect(written).To(Equal(body),
				"WriteFileCached must create directories and write content "+
					"identically to WriteFile (issue #678)")
		})

		It("reuses DirectoryCache across multiple writes to the same directory (issue #678)", func() {
			tmp := GinkgoT().TempDir()
			dc := output.NewDirectoryCache()

			Expect(output.WriteFileCached(tmp, "docs/page-1.html", []byte("one"), dc)).To(Succeed())
			Expect(output.WriteFileCached(tmp, "docs/page-2.html", []byte("two"), dc)).To(Succeed())
			Expect(output.WriteFileCached(tmp, "docs/page-3.html", []byte("three"), dc)).To(Succeed())

			written1, _ := os.ReadFile(filepath.Join(tmp, "docs", "page-1.html"))
			written2, _ := os.ReadFile(filepath.Join(tmp, "docs", "page-2.html"))
			written3, _ := os.ReadFile(filepath.Join(tmp, "docs", "page-3.html"))
			Expect(string(written1)).To(Equal("one"))
			Expect(string(written2)).To(Equal("two"))
			Expect(string(written3)).To(Equal("three"),
				"WriteFileCached must write all files correctly when sharing "+
					"a DirectoryCache — the second and third writes skip MkdirAll "+
					"via the cache (issue #678)")
		})
	})

	Describe("WriteAliasesCached", func() {
		It("writes content to all alias output paths using the cache (issue #678)", func() {
			tmp := GinkgoT().TempDir()
			dc := output.NewDirectoryCache()
			body := []byte("<html><body>Alias Content</body></html>")
			aliases := []string{"/old-url/", "/legacy/path/"}

			err := output.WriteAliasesCached(tmp, aliases, body, dc)
			Expect(err).NotTo(HaveOccurred())

			oldURL, readErr := os.ReadFile(filepath.Join(tmp, "old-url", "index.html"))
			Expect(readErr).NotTo(HaveOccurred())
			Expect(oldURL).To(Equal(body))

			legacy, readErr := os.ReadFile(filepath.Join(tmp, "legacy", "path", "index.html"))
			Expect(readErr).NotTo(HaveOccurred())
			Expect(legacy).To(Equal(body),
				"WriteAliasesCached must write identical content to all alias "+
					"paths, using DirectoryCache to skip redundant MkdirAll (issue #678)")
		})
	})
})
