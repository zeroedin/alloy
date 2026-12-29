package template

import (
	"github.com/Notifuse/liquidgo/v5/liquid"
	"github.com/Notifuse/liquidgo/v5/liquid/tags"
)

// standardTags returns liquidgo's standard tags with Alloy's own assign.
// Every environment starts from it. Shortcodes are added afterwards, so one
// named assign still takes the tag's place.
func standardTags() map[string]liquid.TagConstructor {
	tagMap := tags.Standard()
	tagMap["assign"] = newAssignTag
	return tagMap
}

// assignTag is liquidgo's {% assign %} without the score (issue #1811).
// liquidgo walks the whole value to score it, for a limit that Alloy doesn't
// set. A layout that assigns a collection would walk every page of it, for
// every page of the site.
type assignTag struct{ *tags.AssignTag }

func newAssignTag(tagName, markup string, parseContext liquid.ParseContextInterface) (liquid.Node, error) {
	tag, err := tags.NewAssignTag(tagName, markup, parseContext)
	if err != nil {
		return nil, err
	}
	return &assignTag{tag}, nil
}

// RenderToOutput sets the variable in the outermost scope, as liquidgo's
// tag does.
func (t *assignTag) RenderToOutput(context liquid.TagContext, _ *liquid.OutputBuffer) {
	context.Context().(*liquid.Context).SetLast(t.To(), t.From().Render(context))
}
