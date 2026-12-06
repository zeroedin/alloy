package template

// CloseSteps runs the step that closes inline shortcodes on src, with names
// as the shortcodes, and returns how much work it did: one step for each
// pass of any of its loops, plus one for each byte of text its searches
// read. closeStep is nil outside tests (issue #1483).
func CloseSteps(src string, names ...string) int {
	set := make(map[string]bool, len(names))
	for _, n := range names {
		set[n] = true
	}
	steps := 0
	closeStep = func(n int) { steps += n }
	defer func() { closeStep = nil }()
	closeInlineShortcodes(src, set)
	return steps
}
