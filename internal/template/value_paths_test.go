package template_test

import (
	"errors"
	"os"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/zeroedin/alloy/internal/template"
)

// A build error only names where a value came from when the template still
// reads the variable the build gave it (issue #1720). The other cases are in
// test/integration/wrong_value_source_test.go.
var _ = Describe("Values on a failing line (issue #1720)", func() {
	// paths renders layout, which must fail, and returns the values on the
	// line that failed. card is the partial of that name.
	paths := func(layout, card string, vars map[string]interface{}) []template.ValuePath {
		GinkgoHelper()
		dir := GinkgoT().TempDir()
		Expect(os.WriteFile(filepath.Join(dir, "card.liquid"), []byte(card), 0o644)).To(Succeed())
		tmpl, err := template.NewLiquidEngineWithIncludes(dir).Parse("layout", []byte(layout))
		Expect(err).NotTo(HaveOccurred())
		_, err = tmpl.Render(vars)
		var failure *template.Error
		Expect(errors.As(err, &failure)).To(BeTrue(), "the template must fail, got %v", err)
		return template.FailingPaths(layout, dir, failure, vars)
	}

	DescribeTable("a variable given to an include as its object",
		func(value interface{}, card string, known bool) {
			found := paths("{% include 'card' with items as items %}", card, map[string]interface{}{"items": value})
			Expect(found).To(HaveLen(1))
			Expect(found[0].Root).To(Equal("items"))
			Expect(found[0].Known).To(Equal(known))
		},
		Entry("isn't the same variable when it's a list, which include uses item by item",
			[]interface{}{[]interface{}{7, 0}}, "{{ 10 | divided_by: items[1] }}", false),
		Entry("is the same variable when it isn't a list",
			map[string]interface{}{"n": 0}, "{{ 10 | divided_by: items.n }}", true),
	)

	DescribeTable("an assign in a liquid statement of a {% liquid %} tag",
		func(name string, known bool) {
			found := paths("{% liquid\n  liquid assign "+name+" = other\n%}\n{{ 10 | divided_by: page.n }}", "", map[string]interface{}{
				"page":  map[string]interface{}{"n": 0},
				"other": map[string]interface{}{"n": 0},
			})
			Expect(found).To(HaveLen(1))
			Expect(found[0].Root).To(Equal("page"))
			Expect(found[0].Known).To(Equal(known))
		},
		Entry("sets the variable", "page", false),
		Entry("leaves other variables alone", "count", true),
	)
})
