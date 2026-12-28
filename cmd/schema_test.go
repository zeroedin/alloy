package cmd_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/santhosh-tekuri/jsonschema/v6"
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
//   - A standard draft 2020-12 validator reads both, in every go test.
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

	// A standard draft 2020-12 validator reads both schemas, accepts a real
	// config and front matter, and rejects a typo.
	It("passes a draft 2020-12 validator, which accepts a real config and rejects a typo", func() {
		compile := func(which string) *jsonschema.Schema {
			GinkgoHelper()
			out, err := run("schema", which)
			Expect(err).NotTo(HaveOccurred())
			doc, err := jsonschema.UnmarshalJSON(strings.NewReader(out))
			Expect(err).NotTo(HaveOccurred())
			id, _ := obj(doc)["$id"].(string)
			c := jsonschema.NewCompiler()
			c.DefaultDraft(jsonschema.Draft2020)
			Expect(c.AddResource(id, doc)).To(Succeed())
			sch, err := c.Compile(id)
			Expect(err).NotTo(HaveOccurred(), "the %s schema must compile as draft 2020-12", which)
			return sch
		}
		instance := func(body string) interface{} {
			GinkgoHelper()
			v, err := jsonschema.UnmarshalJSON(strings.NewReader(body))
			Expect(err).NotTo(HaveOccurred())
			return v
		}
		configSchema := compile("config")
		pageSchema := compile("front-matter")

		// The repo's own config, as JSON.
		raw, err := os.ReadFile(filepath.Join("..", "alloy.config.yaml"))
		Expect(err).NotTo(HaveOccurred())
		var site map[string]interface{}
		Expect(yaml.Unmarshal(raw, &site)).To(Succeed())
		siteJSON, err := json.Marshal(site)
		Expect(err).NotTo(HaveOccurred())

		Expect(configSchema.Validate(instance(string(siteJSON)))).To(Succeed(),
			"the docs site's own alloy.config.yaml is valid")
		Expect(configSchema.Validate(instance(`{"title": "X", "baseURL": "https://example.com", "plugins": {"timout": 5000}}`))).NotTo(Succeed(),
			"plugins.timout is flagged")
		Expect(pageSchema.Validate(instance(`{"title": "Hi", "date": "2026-05-01", "tags": ["a"], "pagination": {"data": "collections.blog", "perPage": 10, "as": "posts"}, "anything": 1}`))).To(Succeed(),
			"built-in and custom fields are valid")
		Expect(pageSchema.Validate(instance(`{"title": "Hi", "tags": 5}`))).NotTo(Succeed(), "tags must be a list")
	})

	// The build stops for these empty values, so the schema rejects them
	// (issue #1733).
	DescribeTable("rejects an empty value that stops the build (issue #1733)",
		func(filled, empty string) {
			out, err := run("schema", "config")
			Expect(err).NotTo(HaveOccurred())
			doc, err := jsonschema.UnmarshalJSON(strings.NewReader(out))
			Expect(err).NotTo(HaveOccurred())
			c := jsonschema.NewCompiler()
			Expect(c.AddResource("config.json", doc)).To(Succeed())
			sch, err := c.Compile("config.json")
			Expect(err).NotTo(HaveOccurred())
			validate := func(body string) error {
				v, err := jsonschema.UnmarshalJSON(strings.NewReader(body))
				Expect(err).NotTo(HaveOccurred())
				return sch.Validate(v)
			}
			Expect(validate(filled)).To(Succeed())
			Expect(validate(empty)).NotTo(Succeed())
		},
		Entry("in title",
			`{"title": "X", "baseURL": "https://example.com"}`,
			`{"title": "", "baseURL": "https://example.com"}`),
		Entry("in the from of a watch entry",
			`{"title": "X", "baseURL": "https://example.com", "watch": [{"from": "../shared", "type": "data"}]}`,
			`{"title": "X", "baseURL": "https://example.com", "watch": [{"from": "", "type": "data"}]}`),
		// Since #1690, an entry with an empty from stops the build.
		Entry("in the from of a passthrough entry",
			`{"title": "X", "baseURL": "https://example.com", "passthrough": [{"from": "vendor", "to": "lib"}]}`,
			`{"title": "X", "baseURL": "https://example.com", "passthrough": [{"from": "", "to": "lib"}]}`),
		Entry("in the path of a data file (issue #1759)",
			`{"title": "X", "baseURL": "https://example.com", "data": {"files": {"team": "../team.yaml"}}}`,
			`{"title": "X", "baseURL": "https://example.com", "data": {"files": {"team": ""}}}`),
		Entry("in the url of a rest source (issue #1759)",
			`{"title": "X", "baseURL": "https://example.com", "sources": {"news": {"type": "rest", "url": "https://example.com/news.json"}}}`,
			`{"title": "X", "baseURL": "https://example.com", "sources": {"news": {"type": "rest", "url": ""}}}`),
		Entry("in the endpoint of a graphql source (issue #1759)",
			`{"title": "X", "baseURL": "https://example.com", "sources": {"news": {"type": "graphql", "endpoint": "https://example.com/graphql", "query": "{ news }"}}}`,
			`{"title": "X", "baseURL": "https://example.com", "sources": {"news": {"type": "graphql", "endpoint": "", "query": "{ news }"}}}`),
		Entry("in the plugin of a source (issue #1759)",
			`{"title": "X", "baseURL": "https://example.com", "sources": {"news": {"type": "plugin", "plugin": "news"}}}`,
			`{"title": "X", "baseURL": "https://example.com", "sources": {"news": {"type": "plugin", "plugin": ""}}}`),
		Entry("in ssr.command (issue #1759)",
			`{"title": "X", "baseURL": "https://example.com", "ssr": {"command": "node render.js"}}`,
			`{"title": "X", "baseURL": "https://example.com", "ssr": {"command": ""}}`),
		Entry("in ssr without a command (issue #1759)",
			`{"title": "X", "baseURL": "https://example.com", "ssr": {"command": "node render.js"}}`,
			`{"title": "X", "baseURL": "https://example.com", "ssr": {}}`),
	)
})
