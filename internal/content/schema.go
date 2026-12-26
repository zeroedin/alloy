package content

import "github.com/zeroedin/alloy/internal/schema"

// FrontMatterSchema returns the JSON Schema for the front matter fields that
// mean something to Alloy, for version. A page can have any other field too
// (issue #1548).
//
// It's written by hand, since no struct has these fields. Each type is what
// Alloy reads: a number tag, for example, is left out of the taxonomy, so a
// tag must be text. Descriptions are plain text on one line, since editors
// show them as they are.
func FrontMatterSchema(version string) *schema.Node {
	const date = "Write it as 2026-04-10 or 2026-04-10T14:30:00Z. Without an offset, it's in the site's time zone."
	text := &schema.Node{Type: "string"}
	textOrFalse := []*schema.Node{text, {Const: false}}

	page := &schema.Node{
		Type: "object",
		Properties: map[string]*schema.Node{
			"title": {Description: "The page's title.", Type: []string{"string", "number"}},
			"date":  {Description: "The page's date, for sorting and for :year, :month and :day in permalinks. " + date, Type: "string"},
			"layout": {Description: "The layout to use, instead of the one Alloy looks up. false is no layout.",
				OneOf: textOrFalse},
			"permalink": {Description: "The page's URL, instead of the one from its file path. Can be a template. false is no output file.",
				OneOf: textOrFalse},
			"slug": {Description: "What :slug stands for in permalinks. Without it, it's made from the title.",
				Type: []string{"string", "number"}},
			"description": {Description: "A short description of the page, for templates to use.", Type: "string"},
			"summary":     {Description: "A summary of the page, for templates to use. It can have HTML.", Type: "string"},
			"tags":        {Description: "The page's terms in the tags taxonomy.", Type: "array", Items: text},
			"draft":       {Description: "Leave the page out of alloy build and alloy serve. alloy dev shows it.", Type: "boolean", Default: false},
			"publishDate": {Description: "When the page is published. Until then, it's left out. " + date, Type: "string"},
			"expiryDate":  {Description: "When the page expires. From then on, it's left out. " + date, Type: "string"},
			"aliases":     {Description: "Other URLs that get a copy of the page.", Type: "array", Items: text},
			"outputs": {Description: "The formats to make, such as html and json. Each has its own layout.",
				Type: "array", Items: text},
			"sitemap": {Description: "The page's options in the sitemap, or false to leave it out.", Default: true,
				OneOf: []*schema.Node{{
					Type: "object",
					Properties: map[string]*schema.Node{
						"changefreq": {Description: "How often the page changes.", Type: "string", Enum: schema.ChangeFreqs},
						"priority":   {Description: "The page's priority, from 0.0 to 1.0.", Type: "number", Minimum: schema.Number(0), Maximum: schema.Number(1)},
					},
					AdditionalProperties: false,
				}, {Type: "boolean"}}},
			"pagination": {
				Description: "Make several pages from a list: one for each item, or one for each group of items.",
				Type:        "object",
				Properties: map[string]*schema.Node{
					"data":    {Description: "The list, such as collections.blog or site.data.team.", Type: "string"},
					"perPage": {Description: "How many items a page gets.", Type: "integer", Minimum: schema.Number(1), Default: 1},
					"as":      {Description: "The variable that templates have the page's item or items in.", Type: "string", Default: "item"},
				},
				AdditionalProperties: false,
			},
		},
	}
	return page.Publish(version, "front-matter", "front matter")
}
