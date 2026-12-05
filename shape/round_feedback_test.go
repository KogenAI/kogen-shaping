package shape

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/KogenAI/kogen-executor/executor"
)

func TestRoundFeedbackLines(t *testing.T) {
	parallel(t)
	header := "kogen: round 1 feedback: "
	cases := []struct {
		name  string
		round int
		input string
		want  []string
	}{
		{"empty", 1, "", nil},
		{"single line", 1, "invalid submission:", []string{header + "invalid submission:"}},
		{"producing round number", 3, "why", []string{"kogen: round 3 feedback: why"}},
		{"control characters shown as spaces", 1, "a\tb\rc", []string{header + "a b c"}},
		{"multibyte cut ends before the split character", 1, strings.Repeat("é", 140), []string{header + strings.Repeat("é", (300-len(header))/2)}},
	}
	for _, n := range []int{5, 6, 7} {
		var input, want []string
		for i := 1; i <= n; i++ {
			input = append(input, fmt.Sprintf("line %d", i))
		}
		for i := 1; i <= min(n, 6); i++ {
			if i == 1 {
				want = append(want, header+input[0])
			} else {
				want = append(want, "  "+input[i-1])
			}
		}
		cases = append(cases, struct {
			name  string
			round int
			input string
			want  []string
		}{fmt.Sprintf("%d lines", n), 1, strings.Join(input, "\n"), want})
	}
	for _, n := range []int{299, 300, 301} {
		headerLine := header + strings.Repeat("a", n-len(header))
		indented := "  " + strings.Repeat("b", n-2)
		cases = append(cases,
			struct {
				name  string
				round int
				input string
				want  []string
			}{fmt.Sprintf("%d formatted header bytes", n), 1, strings.Repeat("a", n-len(header)), []string{headerLine[:min(n, 300)]}},
			struct {
				name  string
				round int
				input string
				want  []string
			}{fmt.Sprintf("%d formatted continuation bytes", n), 1, "head\n" + strings.Repeat("b", n-2), []string{header + "head", indented[:min(n, 300)]}},
		)
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := roundFeedbackLines(tc.round, tc.input)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
			for _, line := range got {
				if !utf8.ValidString(line) || len(line) > 300 {
					t.Fatalf("invalid bounded line %q (%d bytes)", line, len(line))
				}
			}
		})
	}
}

// TestExternalRoundFeedbackPreview: a refused first submission previews its actual gate
// feedback on stderr after the round 1 announcement and before the round 2 announcement;
// the ready second submission adds no feedback preview.
func TestExternalRoundFeedbackPreview(t *testing.T) {
	parallel(t)
	f := newShpFx(t)
	f.useExternalShape()
	f.setReport("PASSED", 0)
	x := &shapeExec{t: t, rounds: []func(int, string) (executor.RoundResult, error){
		result(preFiles(preFile("one.js", "x"), preFile("two.js", "x"), preFile("three.js", "x"))),
		result(shpFiles()),
	}}
	exit, err := f.shapeWith(x, "Add calc.is_even(n).")
	if err != nil || exit != 0 {
		t.Fatalf("exit %d, err %v\n%s", exit, err, f.Stderr.String())
	}
	if len(x.inputs) != 2 {
		t.Fatalf("%d executor rounds, want 2", len(x.inputs))
	}
	progress := f.Stderr.String()
	if strings.Contains(progress, "kogen: round 2 feedback:") {
		t.Fatalf("ready submission printed a feedback preview:\n%s", progress)
	}
	sent := x.inputs[1].Feedback
	body := strings.SplitN(strings.SplitN(sent, "\n\n", 2)[1], "\n\nCumulative proposal manifest: ", 2)[0]
	want := strings.Split(body, "\n")
	if want[0] != "invalid submission:" {
		t.Fatalf("gate feedback headline %q", want[0])
	}
	if len(want) > 6 {
		want = want[:6]
	}
	expected := make([]string, 0, len(want))
	for i, text := range want {
		if i == 0 {
			expected = append(expected, "kogen: round 1 feedback: "+text)
		} else {
			expected = append(expected, "  "+text)
		}
	}
	lines := strings.Split(progress, "\n")
	round1, preview, round2 := -1, -1, -1
	for i, line := range lines {
		switch {
		case strings.HasPrefix(line, "kogen: shaping (external round 1,"):
			round1 = i
		case line == expected[0] && preview < 0:
			preview = i
		case strings.HasPrefix(line, "kogen: shaping (external round 2,"):
			round2 = i
		}
	}
	if round1 < 0 || preview < 0 || round2 < 0 || round1 >= preview || preview >= round2 {
		t.Fatalf("expected the round 1 feedback preview between the round announcements:\n%s", progress)
	}
	end := preview + 1
	for end < len(lines) && strings.HasPrefix(lines[end], "  ") {
		end++
	}
	if end > round2 || !slices.Equal(lines[preview:end], expected) {
		t.Fatalf("got preview %q, want %q\n%s", lines[preview:end], expected, progress)
	}
}
