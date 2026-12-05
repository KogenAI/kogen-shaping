package shape

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// roundFeedbackLines previews the gate or readiness text being sent back to the external
// shaper: the first line carries the producing round's header and up to five further lines
// follow in order, indented by two spaces. Every displayed line is cut at 300 bytes without
// splitting a UTF-8 character, and embedded control characters are shown as spaces. Empty
// feedback has no preview.
func roundFeedbackLines(round int, feedback string) []string {
	if feedback == "" {
		return nil
	}
	lines := strings.Split(feedback, "\n")
	if len(lines) > 6 {
		lines = lines[:6]
	}
	out := make([]string, 0, len(lines))
	for i, line := range lines {
		prefix := "  "
		if i == 0 {
			prefix = fmt.Sprintf("kogen: round %d feedback: ", round)
		}
		var b strings.Builder
		for _, r := range prefix + line {
			r = controlToSpace(r)
			if b.Len()+utf8.RuneLen(r) > 300 {
				break
			}
			b.WriteRune(r)
		}
		out = append(out, b.String())
	}
	return out
}
