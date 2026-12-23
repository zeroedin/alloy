package cmd_test

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"gopkg.in/yaml.v3"

	"github.com/zeroedin/alloy/cmd"
	"github.com/zeroedin/alloy/internal/config"
)

// ── alloy schema prints a JSON Schema for the config and front matter (issue #1548) ──
// `alloy schema config` and `alloy schema front-matter` print JSON Schemas
// (draft 2020-12) for the installed version. Each release also publishes them
// on the docs site at https://alloyssg.dev/schema/v<version>/config.json and
// front-matter.json, which is each schema's $id.
//
//   - The config schema is generated from the config structs, so it can't
//     drift: every key has an entry and a description. Objects with fixed
//     keys reject unknown keys, so an editor flags a typo such as
//     plugins.timout. Experimental features carry x-alloy-experimental.
//   - The front matter schema describes the built-in fields and allows any
//     other field.
//   - CI checks both with Ajv, a validator outside Go.
//
// See PLAN.md → "JSON Schema for the config and front matter (issue #1548)".

var _ = Describe("alloy schema (issue #1548)", func() {
	run := func(args ...string) (string, error) {
		root := cmd.NewRootCommand()
		root.SilenceErrors = true
		root.SilenceUsage = true
		var out bytes.Buffer
		root.SetOut(&out)
		root.SetErr(&out)
		root.SetArgs(args)
		err := root.Execute()
		return out.String(), err
	}

	schema := func(which string) map[string]interface{} {
		GinkgoHelper()
		out, err := run("schema", which)
		Expect(err).NotTo(HaveOccurred(), out)
		var s map[string]interface{}
		Expect(json.Unmarshal([]byte(out), &s)).To(Succeed(), "alloy schema %s prints JSON:\n%s", which, out)
		return s
	}

	obj := func(v interface{}) map[string]interface{} {
		m, _ := v.(map[string]interface{})
		return m
	}

	// branch finds key on node, or on one of its oneOf/anyOf branches, as
	// for a value that takes more than one form (sitemap: false or an
	// object).
	var branch func(node map[string]interface{}, key string) interface{}
	branch = func(node map[string]interface{}, key string) interface{} {
		if v, ok := node[key]; ok {
			return v
		}
		for _, k := range []string{"oneOf", "anyOf"} {
			list, _ := node[k].([]interface{})
			for _, b := range list {
				if v := branch(obj(b), key); v != nil {
					return v
				}
			}
		}
		return nil
	}

	prop := func(node map[string]interface{}, name string) map[string]interface{} {
		return obj(obj(branch(node, "properties"))[name])
	}

	Context("alloy schema config", func() {
		It("prints a draft 2020-12 schema for this version", func() {
			s := schema("config")

			Expect(s["$schema"]).To(Equal("https://json-schema.org/draft/2020-12/schema"))
			Expect(s["$id"]).To(Equal("https://alloyssg.dev/schema/v" + cmd.Version + "/config.json"))
			Expect(s["title"]).To(Equal("Alloy config (v" + cmd.Version + ")"))
			Expect(s["type"]).To(Equal("object"))
		})

		It("has an entry with a description for every config key", func() {
			s := schema("config")
			var missing []string
			var walk func(t reflect.Type, node map[string]interface{}, path string)
			walk = func(t reflect.Type, node map[string]interface{}, path string) {
				for t.Kind() == reflect.Ptr {
					t = t.Elem()
				}
				switch t.Kind() {
				case reflect.Struct:
					for i := 0; i < t.NumField(); i++ {
						f := t.Field(i)
						name := strings.Split(f.Tag.Get("yaml"), ",")[0]
						if !f.IsExported() || name == "" || name == "-" {
							continue
						}
						child := prop(node, name)
						if child == nil {
							missing = append(missing, path+name+" (no entry)")
							continue
						}
						if d, _ := child["description"].(string); d == "" {
							missing = append(missing, path+name+" (no description)")
						}
						walk(f.Type, child, path+name+".")
					}
				case reflect.Map:
					if v := obj(branch(node, "additionalProperties")); v != nil {
						walk(t.Elem(), v, path+"<name>.")
					} else if t.Elem().Kind() != reflect.Interface {
						missing = append(missing, strings.TrimSuffix(path, ".")+" (no additionalProperties for its entries)")
					}
				case reflect.Slice:
					if v := obj(branch(node, "items")); v != nil {
						walk(t.Elem(), v, path+"[].")
					}
				}
			}
			walk(reflect.TypeOf(config.Config{}), s, "")

			Expect(missing).To(BeEmpty(), "the schema is generated from the config structs, so no key can be left out")
		})

		It("gives types, defaults and the forms a value can take", func() {
			plugins := prop(schema("config"), "plugins")

			timeout := prop(plugins, "timeout")
			Expect(timeout["type"]).To(Equal("integer"))
			Expect(timeout["default"]).To(BeNumerically("==", 5000))

			workers := prop(plugins, "workers")
			Expect(workers["default"]).To(Equal("auto"))
			Expect(workers["oneOf"]).To(ConsistOf(
				HaveKeyWithValue("type", "integer"),
				HaveKeyWithValue("const", "auto"),
			))
		})

		It("rejects unknown keys in objects with fixed keys", func() {
			s := schema("config")

			Expect(s["additionalProperties"]).To(Equal(false), "a misspelled top-level key is flagged")
			Expect(prop(s, "plugins")["additionalProperties"]).To(Equal(false), "plugins.timout is flagged")
		})

		It("marks experimental features", func() {
			s := schema("config")

			Expect(prop(s, "ssr")["x-alloy-experimental"]).To(Equal(true))
			Expect(prop(prop(s, "structure"), "components")["x-alloy-experimental"]).To(Equal(true))
			Expect(prop(s, "title")).NotTo(HaveKey("x-alloy-experimental"))
		})

		It("names every top-level key in the configuration docs", func() {
			docs, err := os.ReadFile(filepath.Join("..", "docs", "content", "configuration", "index.md"))
			Expect(err).NotTo(HaveOccurred())
			for name := range obj(schema("config")["properties"]) {
				Expect(string(docs)).To(ContainSubstring("`"+name+"`"),
					"the docs and the schema describe the same keys: %s is missing from the docs", name)
			}
		})
	})

	Context("alloy schema front-matter", func() {
		It("describes the built-in fields and allows any other", func() {
			s := schema("front-matter")

			Expect(s["$schema"]).To(Equal("https://json-schema.org/draft/2020-12/schema"))
			Expect(s["$id"]).To(Equal("https://alloyssg.dev/schema/v" + cmd.Version + "/front-matter.json"))
			for _, f := range []string{"title", "date", "layout", "permalink", "slug", "description", "summary",
				"tags", "draft", "publishDate", "expiryDate", "aliases", "outputs", "sitemap", "pagination"} {
				Expect(prop(s, f)).NotTo(BeNil(), "%s is a built-in field", f)
				Expect(prop(s, f)["description"]).NotTo(BeEmpty(), "%s needs a description", f)
			}
			Expect(s["additionalProperties"]).NotTo(Equal(false), "custom front matter fields stay allowed")
		})
	})

	It("names the schemas when given something else", func() {
		out, err := run("schema", "nope")

		Expect(err).To(HaveOccurred())
		Expect(out + err.Error()).To(ContainSubstring("config"))
		Expect(out + err.Error()).To(ContainSubstring("front-matter"))
	})

	// Ajv is a JSON Schema validator outside Go, as editors and tools use.
	// It needs Node and the repo's node_modules (npm ci). Without them the
	// spec skips, except in CI, which must run it.
	It("passes Ajv, which accepts a real config and rejects a typo", func() {
		_, nodeErr := exec.LookPath("node")
		_, ajvErr := os.Stat(filepath.Join("..", "node_modules", "ajv", "dist", "2020.js"))
		if nodeErr != nil || ajvErr != nil {
			if os.Getenv("CI") != "" {
				Fail("CI must check the schemas with Ajv: install Node and run npm ci before go test")
			}
			Skip("needs Node and node_modules/ajv (npm ci)")
		}

		cfgOut, err := run("schema", "config")
		Expect(err).NotTo(HaveOccurred())
		fmOut, err := run("schema", "front-matter")
		Expect(err).NotTo(HaveOccurred())

		// The repo's own config, as JSON.
		raw, err := os.ReadFile(filepath.Join("..", "alloy.config.yaml"))
		Expect(err).NotTo(HaveOccurred())
		var site map[string]interface{}
		Expect(yaml.Unmarshal(raw, &site)).To(Succeed())
		siteJSON, err := json.Marshal(site)
		Expect(err).NotTo(HaveOccurred())

		dir := GinkgoT().TempDir()
		files := map[string]string{
			"config.json":       cfgOut,
			"front-matter.json": fmOut,
			"site.json":         string(siteJSON),
			"typo.json":         `{"title": "X", "baseURL": "https://example.com", "plugins": {"timout": 5000}}`,
			"page.json":         `{"title": "Hi", "date": "2026-05-01", "tags": ["a"], "pagination": {"data": "collections.blog", "perPage": 10, "as": "posts"}, "anything": 1}`,
			"bad-page.json":     `{"title": "Hi", "tags": 5}`,
		}
		for name, body := range files {
			Expect(os.WriteFile(filepath.Join(dir, name), []byte(body), 0644)).To(Succeed())
		}
		script := `
const Ajv2020 = require(process.argv[1] + "/node_modules/ajv/dist/2020").default;
const fs = require("fs"), path = require("path");
const read = (n) => JSON.parse(fs.readFileSync(path.join(process.argv[2], n), "utf8"));
const ajv = new Ajv2020({ strict: true, allErrors: true });
ajv.addKeyword("x-alloy-experimental");
const config = ajv.compile(read("config.json"));
const page = ajv.compile(read("front-matter.json"));
console.log(JSON.stringify({
  site: config(read("site.json")) || config.errors,
  typo: config(read("typo.json")),
  page: page(read("page.json")) || page.errors,
  badPage: page(read("bad-page.json")),
}));`
		repo, err := filepath.Abs("..")
		Expect(err).NotTo(HaveOccurred())
		out, err := exec.Command("node", "-e", script, repo, dir).CombinedOutput()
		Expect(err).NotTo(HaveOccurred(), "Ajv must compile both schemas in strict mode:\n%s", out)

		var result map[string]interface{}
		Expect(json.Unmarshal(out, &result)).To(Succeed(), string(out))
		Expect(result["site"]).To(Equal(true), "the docs site's own alloy.config.yaml is valid: %v", result["site"])
		Expect(result["typo"]).To(Equal(false), "plugins.timout is flagged")
		Expect(result["page"]).To(Equal(true), "built-in and custom fields are valid: %v", result["page"])
		Expect(result["badPage"]).To(Equal(false), "tags must be a list")
	})
})
