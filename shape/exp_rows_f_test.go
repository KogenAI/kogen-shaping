package shape

import (
	"context"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
)

func TestExpSH026ContractRequestBound(t *testing.T) {
	if contractRequestLimit() != 8 {
		t.Fatalf("unswitched limit %d", contractRequestLimit())
	}
	t.Setenv("KOGEN_EXP", "SH-026")
	if contractRequestLimit() != 16 || contractToolLimit() != 32 {
		t.Fatalf("limits %d %d", contractRequestLimit(), contractToolLimit())
	}
}

func TestExpSH027ContractToolBound(t *testing.T) {
	if contractToolLimit() != 32 {
		t.Fatalf("unswitched limit %d", contractToolLimit())
	}
	t.Setenv("KOGEN_EXP", "SH-027")
	if contractToolLimit() != 64 || contractRequestLimit() != 8 {
		t.Fatalf("limits %d %d", contractToolLimit(), contractRequestLimit())
	}
}

// expSerial keeps the fixture from calling t.Parallel, which t.Setenv forbids.
func expSerial(t *testing.T) { parallelTests.Store(t.Name(), true) }

func expWrongs(n int) *controlsFile { return &controlsFile{wrong: make([]controlsImpl, n)} }

func TestExpSH028ControlsMaxRunsFour(t *testing.T) {
	if got := controlsRunCap(expWrongs(5)); got != nil {
		t.Fatalf("unswitched: %v", got)
	}
	t.Setenv("KOGEN_EXP", "SH-028")
	got := controlsRunCap(expWrongs(5))
	if len(got) != 1 || !strings.Contains(got[0], "above the cap of 4 runs") {
		t.Fatalf("switched: %v", got)
	}
	if controlsRunCap(expWrongs(3)) != nil {
		t.Fatal("4 runs refused under a cap of 4")
	}
}

func TestExpSH029ControlsMaxRunsSixteen(t *testing.T) {
	if got := controlsRunCap(expWrongs(10)); len(got) != 1 {
		t.Fatalf("unswitched: %v", got)
	}
	t.Setenv("KOGEN_EXP", "SH-029")
	if got := controlsRunCap(expWrongs(10)); got != nil {
		t.Fatalf("switched: %v", got)
	}
	if got := controlsRunCap(expWrongs(16)); len(got) != 1 || !strings.Contains(got[0], "above the cap of 16 runs") {
		t.Fatalf("switched over cap: %v", got)
	}
	t.Setenv("KOGEN_EXP", "SH-028,SH-029")
	if controlsRunLimit() != 16 {
		t.Fatalf("SH-029 must win, got %d", controlsRunLimit())
	}
}

func TestExpSH071DisablesContractAndWrongImplementationChecks(t *testing.T) {
	expSerial(t)
	t.Setenv("KOGEN_EXP", "SH-071")
	f := newShpFx(t, shpSubmit("c1", shpFiles()), ccIntentOnly("c2"))
	f.Prov.contract = []shpStep{ccReview("r1", ccContradiction()), ccConfirm("v1", ccVerdict(1, "confirmed", "four is even"))}
	exit, err := f.shape("Add calc.is_even(n).")
	if err != nil || exit != 0 {
		t.Fatalf("exit %d, err %v\n%s", exit, err, f.Stderr)
	}
	if got := strings.Join(ccKinds(f), ","); got != "shaper,shaper" {
		t.Fatalf("requests %s", got)
	}
	if len(ccReviews(f)) != 0 || len(ccRefused(f)) != 0 {
		t.Fatal("the contract check ran")
	}
}

func TestExpSH072ContractFindingsBecomeIntentNotes(t *testing.T) {
	expSerial(t)
	t.Setenv("KOGEN_EXP", "SH-072")
	f := newShpFx(t, shpSubmit("c1", shpFiles()), ccIntentOnly("c2"))
	f.Prov.contract = []shpStep{ccReview("r1", ccContradiction()), ccConfirm("v1", ccVerdict(1, "confirmed", "four is even"))}
	exit, err := f.shape("Add calc.is_even(n).")
	if err != nil || exit != 0 {
		t.Fatalf("exit %d, err %v\n%s", exit, err, f.Stderr)
	}
	if got := strings.Join(ccKinds(f), ","); got != "shaper,review,confirmation,shaper" {
		t.Fatalf("requests %s", got)
	}
	if len(ccRefused(f)) != 0 {
		t.Fatalf("refused: %v", ccRefused(f))
	}
	// The second submission rewrites intent.md, so the note is checked in its event; the file edit
	// has its own test.
	notes := shpNamed(f.events(), "contract_notes")
	if len(notes) != 1 || !strings.Contains(notes[0]["notes"].([]any)[0].(string), "- contract_review note: Even numbers | expectation:") {
		t.Fatalf("contract_notes events %v", notes)
	}
}

func TestExpSH073IgnoresContractFindings(t *testing.T) {
	expSerial(t)
	t.Setenv("KOGEN_EXP", "SH-073")
	f := newShpFx(t, shpSubmit("c1", shpFiles()), ccIntentOnly("c2"))
	f.Prov.contract = []shpStep{ccReview("r1", ccContradiction())}
	exit, err := f.shape("Add calc.is_even(n).")
	if err != nil || exit != 0 {
		t.Fatalf("exit %d, err %v\n%s", exit, err, f.Stderr)
	}
	if got := strings.Join(ccKinds(f), ","); got != "shaper,review,shaper" {
		t.Fatalf("requests %s", got)
	}
	reviews := ccReviews(f)
	if len(reviews) != 1 || reviews[0]["result"] != "clean" || reviews[0]["findings"] != float64(0) || len(ccRefused(f)) != 0 {
		t.Fatalf("events %v", reviews)
	}
}

func TestExpSH077TrustsEvidencedFindingsWithoutConfirmation(t *testing.T) {
	expSerial(t)
	t.Setenv("KOGEN_EXP", "SH-077")
	f := newShpFx(t, shpSubmit("c1", shpFiles()), ccCorrected("c2"), ccIntentOnly("c3"))
	f.setFeatureReport("corrected-report", ccCorrectedFeature, "FAILED", 1)
	f.Prov.contract = []shpStep{ccReview("r1", ccContradiction())}
	exit, err := f.shape("Add calc.is_even(n).")
	if err != nil || exit != 0 {
		t.Fatalf("exit %d, err %v\n%s", exit, err, f.Stderr)
	}
	for _, k := range ccKinds(f) {
		if k == "confirmation" {
			t.Fatalf("a confirmation call was made: %v", ccKinds(f))
		}
	}
	reviews := ccReviews(f)
	if len(reviews) < 1 || reviews[0]["result"] != "refused" || reviews[0]["confirmed"] != float64(1) {
		t.Fatalf("events %v", reviews)
	}
	shpContains(t, "feedback", shpOutputs(f.Prov.requests()[1])["c1"], "confirmed: trusted without confirmation (SH-077)")
}

func TestExpSH079SkipsWrongImplementationCheck(t *testing.T) {
	expSerial(t)
	exact := "Then is-even: add of 2 and 3 is 5"
	c := controlsCandidate{feature: controlsCalcFeature(exact), steps: controlsExactDef, correct: map[string]string{"calc.js": controlsCalc("add", "sub")}, wrong: controlsWrongs(exact, controlsCalc("sub")), raw: `{"deferred":""}`}
	_, sh := controlsReal(t, c)
	confirmed, err := sh.wrongImplementationCheck(context.Background(), "h1")
	if err != nil || len(confirmed.wrong) != 1 {
		t.Fatalf("unswitched: %+v, err %v", confirmed, err)
	}
	t.Setenv("KOGEN_EXP", "SH-079")
	f, sh := controlsReal(t, c)
	confirmed, err = sh.wrongImplementationCheck(context.Background(), "h1")
	if err != nil || !confirmed.empty() || len(shpNamed(f.events(), "wrong_implementation_check")) != 0 {
		t.Fatalf("switched: %+v, err %v", confirmed, err)
	}
}

func TestExpSH080FirstWrongPerProperty(t *testing.T) {
	scenarios, err := project.ParseGherkin("Feature: f\n  Scenario: Add keeps working\n    Then add is 5\n  Scenario: Sub keeps working\n    Then sub is 2\n")
	if err != nil {
		t.Fatal(err)
	}
	feature := []string{"Feature: f", "  Scenario: Add keeps working", "    Then add is 5", "  Scenario: Sub keeps working", "    Then sub is 2"}
	wrong := []controlsImpl{
		{name: "a1", scenario: "Add keeps working", step: "Then add is 5"},
		{name: "a2", scenario: "Add keeps working", step: "Then add is 5"},
		{name: "s1", scenario: "Sub keeps working", step: "Then sub is 2"},
		{name: "c1", check: "lint", property: "style"},
		{name: "c2", check: "lint", property: "style"},
	}
	sh := &shaping{}
	names := func(l []controlsImpl) string {
		var out []string
		for _, w := range l {
			out = append(out, w.name)
		}
		return strings.Join(out, ",")
	}
	cf := &controlsFile{wrong: wrong}
	if got := names(cf.wrong); got != "a1,a2,s1,c1,c2" {
		t.Fatalf("unswitched %s", got)
	}
	t.Setenv("KOGEN_EXP", "SH-080")
	if got := names(sh.firstWrongPerProperty(wrong, scenarios, feature)); got != "a1,s1,c1" {
		t.Fatalf("switched %s", got)
	}
}

func TestExpSHExtraUFMTurnsUncoveredFailureModeIntoNotes(t *testing.T) {
	feature := "Feature: f\n  Scenario: Red\n    Given a thing\n    Then it is once\n"
	scenarios, err := project.ParseGherkin(feature)
	if err != nil {
		t.Fatal(err)
	}
	ev := contractEvidence{request: "Deliver it exactly once.", failures: map[string][]string{"Red": {"boom"}}}
	audit := auditReport{guarantees: []auditGuarantee{{"once", "deliver it exactly once", false}}}
	sh := &shaping{}
	lines, _ := sh.auditFailureLines(ev, scenarios, audit, "")
	if len(lines) == 0 {
		t.Fatal("the audit found nothing to refuse")
	}
	// auditConfirmed reads controls.json from disk, so check the switch on the audit lines' route.
	t.Setenv("KOGEN_EXP", "SH-EXTRA-UFM")
	var c contractConfirmed
	c.addAudit(contractConfirmed{notes: lines})
	if !c.empty() || len(c.notes) != len(lines) {
		t.Fatalf("notes %v, empty %v", c.notes, c.empty())
	}
}

func TestExpContractNotesToIntentAppendsToFeasibility(t *testing.T) {
	expSerial(t)
	f := newShpFx(t)
	f.write(ccIntentPath, "# Title\n\n## Feasibility\n\n- measured x\n\n## Acceptance\n\n- a\n")
	sh := f.shaping()
	if err := sh.contractNotesToIntent([]string{"- uncovered_failure_mode | p"}); err != nil {
		t.Fatal(err)
	}
	if err := sh.contractNotesToIntent([]string{"- uncovered_failure_mode | p"}); err != nil {
		t.Fatal(err)
	}
	want := "# Title\n\n## Feasibility\n\n- measured x\n- contract_review note: uncovered_failure_mode | p\n\n## Acceptance\n\n- a\n"
	if got := f.read(ccIntentPath); got != want {
		t.Fatalf("intent %q", got)
	}
}
