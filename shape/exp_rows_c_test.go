package shape

import (
	"strings"
	"testing"
)

const expCRequestNoOutcome = "Add calc.is_even(n).\n\n## Acceptance\n1. Only a name.\n"

const expCRequestNames = "Add calc.is_even(n).\n\n## Acceptance\n1. Alpha case. Outcome: even is true.\n2. Beta case. Outcome: odd is false.\n"

// expCNamedFiles is shpFiles whose scenarios carry the names of expCRequestNames.
func expCNamedFiles() map[string]any {
	files := shpFiles()
	feature := strings.NewReplacer("Even numbers", "Alpha case", "Odd numbers", "Beta case").Replace(shpFeature)
	files["files"].([]any)[1] = map[string]any{"path": ".kogen/intents/is-even/acceptance.feature", "content": feature}
	return files
}

func TestExpSH036TitleShortenedOnFirstFailure(t *testing.T) {
	if !isolatedTmp(t) {
		return
	}
	const long = "Add an is-even check for integers and also reject all"
	const short = "Add an is-even check for integers and also reject"
	unsourced := shpTitled(long, "- Non-integers raise TypeError.")
	run := func(t *testing.T, on bool) *shpFx {
		f := newShpFx(t, shpSubmit("c1", unsourced), shpSubmit("c2", shpFiles()))
		f.setReport("PASSED", 0)
		if on {
			t.Setenv("KOGEN_EXP", "SH-036")
		}
		if exit, err := f.shape("Add calc.is_even(n)."); err != nil || exit != 0 {
			t.Fatalf("exit %d, err %v\n%s", exit, err, f.Stdout)
		}
		return f
	}
	t.Run("off", func(t *testing.T) {
		f := run(t, false)
		shpEq(t, "events", len(shpNamed(f.events(), "title_shortened")), 0)
	})
	t.Run("on", func(t *testing.T) {
		f := run(t, true)
		shpEq(t, "events", len(shpNamed(f.events(), "title_shortened")), 1)
		out := shpOutputs(f.Prov.requests()[1])["c1"]
		shpContains(t, "feedback", out, "the title was shortened to 50 characters: "+short)
		shpContains(t, "feedback", out, "decisions:")
	})
}

func TestExpSH037RequestRefusalsBecomeNotes(t *testing.T) {
	if !isolatedTmp(t) {
		return
	}
	f := newShpFx(t, shpSubmit("c1", shpFiles()))
	f.setReport("PASSED", 0)
	_, err := f.shape(expCRequestNoOutcome)
	shpWantError(t, err, "request", "needs_rewrite", "", 1)
	if n := len(f.Prov.requests()); n != 0 {
		t.Fatalf("%d provider requests before the refusal", n)
	}
	t.Setenv("KOGEN_EXP", "SH-037")
	f = newShpFx(t, shpSubmit("c1", shpFiles()))
	f.setReport("PASSED", 0)
	if exit, err := f.shape(expCRequestNoOutcome); err != nil || exit != 0 {
		t.Fatalf("exit %d, err %v\n%s", exit, err, f.Stdout)
	}
	body := shpBody(f.Prov.requests()[0])
	shpContains(t, "first message", body, "Notes from the request check (advisory, not refused):")
	shpContains(t, "first message", body, "states no observable outcome")
}

func TestExpSH038RequestCheckOff(t *testing.T) {
	if !isolatedTmp(t) {
		return
	}
	f := newShpFx(t, shpSubmit("c1", shpFiles()))
	_, err := f.shape(expCRequestNoOutcome)
	shpWantError(t, err, "request", "needs_rewrite", "", 1)
	t.Setenv("KOGEN_EXP", "SH-038")
	f = newShpFx(t, shpSubmit("c1", shpFiles()))
	f.setReport("PASSED", 0)
	if exit, err := f.shape(expCRequestNoOutcome); err != nil || exit != 0 {
		t.Fatalf("exit %d, err %v\n%s", exit, err, f.Stdout)
	}
	if strings.Contains(shpBody(f.Prov.requests()[0]), "Notes from the request check") {
		t.Fatal("SH-038 must not turn findings into notes")
	}
}

func TestExpSH039NoObservableOutcomeFindingOff(t *testing.T) {
	root := t.TempDir()
	long := "1. " + strings.Repeat("word ", 50) + "Outcome: x is 1.\n2. B.\n"
	request := "Add it.\n\n## Acceptance\n" + long
	joined := func() string { return strings.Join(requestFindings(root, request), "\n") }
	if got := joined(); !strings.Contains(got, "states no observable outcome") || !strings.Contains(got, "-character name") {
		t.Fatalf("unswitched findings changed: %q", got)
	}
	t.Setenv("KOGEN_EXP", "SH-039")
	got := joined()
	if strings.Contains(got, "no observable outcome") {
		t.Fatalf("SH-039 kept the finding: %q", got)
	}
	if !strings.Contains(got, "-character name") {
		t.Fatalf("SH-039 dropped another finding: %q", got)
	}
}

func TestExpSH040BoundaryCheckOff(t *testing.T) {
	if !isolatedTmp(t) {
		return
	}
	f := newShpFx(t, shpSubmit("c1", shpFiles()), shpSubmit("c2", expCNamedFiles()))
	f.setReport("PASSED", 0)
	if exit, err := f.shape(expCRequestNames); err != nil || exit != 0 {
		t.Fatalf("exit %d, err %v\n%s", exit, err, f.Stdout)
	}
	shpEq(t, "refused", strings.Join(shpRefused(f), " "), "1:contract_review")
	t.Setenv("KOGEN_EXP", "SH-040")
	f = newShpFx(t, shpSubmit("c1", shpFiles()))
	f.setReport("PASSED", 0)
	if exit, err := f.shape(expCRequestNames); err != nil || exit != 0 {
		t.Fatalf("exit %d, err %v\n%s", exit, err, f.Stdout)
	}
	shpEq(t, "refused", strings.Join(shpRefused(f), " "), "")
	shpContains(t, "feature", f.read(".kogen/intents/is-even/acceptance.feature"), "Even numbers")
}

func TestExpSH041BoundaryRenamedAndNoted(t *testing.T) {
	feature, changed := renameScenariosToRequest(expCRequestNames, shpFeature)
	if !changed || feature != strings.NewReplacer("Even numbers", "Alpha case", "Odd numbers", "Beta case").Replace(shpFeature) {
		t.Fatalf("rename: %v %q", changed, feature)
	}
	if _, changed := renameScenariosToRequest("Add it.\n\n## Acceptance\n1. Only. Outcome: x is 1.\n", shpFeature); changed {
		t.Fatal("renamed although the counts differ")
	}
	if !isolatedTmp(t) {
		return
	}
	f := newShpFx(t, shpSubmit("c1", shpFiles()), shpSubmit("c2", expCNamedFiles()))
	f.setReport("PASSED", 0)
	if _, err := f.shape(expCRequestNames); err != nil {
		t.Fatal(err)
	}
	shpEq(t, "refused unswitched", strings.Join(shpRefused(f), " "), "1:contract_review")
	t.Setenv("KOGEN_EXP", "SH-041")
	f = newShpFx(t, shpSubmit("c1", shpFiles()))
	f.setReport("PASSED", 0)
	if exit, err := f.shape(expCRequestNames); err != nil || exit != 0 {
		t.Fatalf("exit %d, err %v\n%s", exit, err, f.Stdout)
	}
	shpEq(t, "refused", strings.Join(shpRefused(f), " "), "")
	got := f.read(".kogen/intents/is-even/acceptance.feature")
	shpContains(t, "feature", got, "Scenario: Alpha case")
	shpContains(t, "feature", got, "Scenario: Beta case")
}

func TestExpSH057DecisionConflictsBecomeNotes(t *testing.T) {
	const request = "The saved login file may be unreadable; print `saved login cannot be read` and exit 4."
	const line = "- An unreadable login exits 0. (source: request)"
	intent := "## Decisions\n" + line + "\n"
	items := []decisionItem{
		{statement: line, quotes: []string{"exit 4"}, verdict: "contradicts", intentValue: "exits 0", requestValue: "exit 4", difference: "exit code", why: "request says 4"},
		{statement: line, quotes: []string{"exit 4"}, verdict: "overrides", why: "sets exit 4 aside", alternatives: []string{"exit 4", "exit 0"}},
	}
	for _, it := range items {
		_, lines, marks, notes := decisionResolveNotes([]decisionItem{it}, request, intent, nil)
		if len(lines) == 0 || len(marks) != 0 || len(notes) != 0 {
			t.Fatalf("%s unswitched changed: %q %v %v", it.verdict, lines, marks, notes)
		}
	}
	t.Setenv("KOGEN_EXP", "SH-057")
	for _, it := range items {
		_, lines, marks, notes := decisionResolveNotes([]decisionItem{it}, request, intent, nil)
		if len(lines) != 0 || len(marks) != 1 || len(notes) != 1 {
			t.Fatalf("%s: lines %q marks %v notes %v", it.verdict, lines, marks, notes)
		}
		shpContains(t, "mark", marks[0].marked, "(assumption: ")
		shpContains(t, "note", notes[0], it.verdict)
	}
}
