package shape

import (
	"encoding/json"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/KogenAI/kogen-loop/tools"
)

// evidenceReadOutput preserves native read_file presentation without reopening a path.
func evidenceReadOutput(data []byte, path string, args map[string]any) tools.Output {
	start, hasStart, msg := evidenceLineArg(args, "start_line")
	if msg != "" {
		return tools.Output{Text: msg}
	}
	end, hasEnd, msg := evidenceLineArg(args, "end_line")
	if msg != "" {
		return tools.Output{Text: msg}
	}
	from := max(start, 1)
	if hasEnd && end < from {
		return tools.Output{Text: "error: end_line " + strconv.FormatInt(end, 10) + " is before start_line " + strconv.FormatInt(from, 10)}
	}
	if slices.Contains(data, 0) || !utf8.Valid(data) {
		return tools.Output{Text: path + ": binary file, " + strconv.Itoa(len(data)) + " bytes (contains a NUL byte or is not valid UTF-8); content not shown"}
	}
	lines := strings.Split(string(data), "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if hasStart && from > int64(len(lines)) {
		return tools.Output{Text: "(start_line " + strconv.FormatInt(from, 10) + " is past the end of " + path + "; line count: " + strconv.Itoa(len(lines)) + ")"}
	}
	to := int64(len(lines))
	if hasEnd {
		to = end
	}
	var b strings.Builder
	for i, line := range lines {
		n := int64(i + 1)
		if n < from || n > to {
			continue
		}
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(strconv.FormatInt(n, 10) + "\t" + line)
	}
	return tools.Output{Text: b.String()}
}

// evidenceLineArg mirrors native read_file's JSON integer handling and diagnostics.
func evidenceLineArg(args map[string]any, key string) (int64, bool, string) {
	v, present := args[key]
	if !present {
		return 0, false, ""
	}
	switch n := v.(type) {
	case int64:
		return n, true, ""
	case int:
		return int64(n), true, ""
	case json.Number:
		s := n.String()
		if !strings.ContainsAny(s, ".eE") {
			if strings.HasPrefix(s, "-") {
				return math.MinInt64, true, ""
			}
			return math.MaxInt64, true, ""
		}
		if f, err := strconv.ParseFloat(s, 64); err != nil || math.IsInf(f, 0) {
			return 0, false, "error: argument " + key + " is a number too large to represent"
		}
	}
	return 0, false, "error: argument " + key + " must be an integer"
}
