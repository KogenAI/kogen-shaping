package shape

import (
	"strings"
	"testing"

	"github.com/KogenAI/kogen-executor/executor"
)

// expSerial keeps the fixture from calling t.Parallel, which t.Setenv forbids.
func expSerial(t *testing.T) {
	t.Helper()
	parallelTests.Store(t.Name(), true)
}

func TestExpSH015ReadinessRepeatLimit(t *testing.T) {
	expSerial(t)
	if readinessRepeatLimit() != 3 {
		t.Fatalf("unswitched limit %d, want 3", readinessRepeatLimit())
	}
	t.Setenv("KOGEN_EXP", "SH-015")
	if readinessRepeatLimit() != 5 {
		t.Fatalf("switched limit %d, want 5", readinessRepeatLimit())
	}
	f := newShpFx(t)
	f.useExternalShape()
	rounds := []func(int, string) (executor.RoundResult, error){result(shpFiles())}
	for i := 1; i < 8; i++ {
		rounds = append(rounds, revisedFeature(i))
	}
	x := &shapeExec{t: t, rounds: rounds, cap: 12}
	_, err := f.shapeWith(x, "Add calc.is_even(n). Non-integers raise TypeError.")
	shpWantError(t, err, "shape", "invalid_output", "the same readiness failures were returned 5 times", 1)
	if len(x.inputs) != 5 {
		t.Fatalf("%d rounds, want shaping to stop at the fifth identical return", len(x.inputs))
	}
}

func TestExpSH016ReadinessRepeatAutoAcknowledges(t *testing.T) {
	expSerial(t)
	t.Setenv("KOGEN_EXP", "SH-016")
	f := newShpFx(t)
	f.useExternalShape()
	rounds := []func(int, string) (executor.RoundResult, error){result(shpFiles())}
	for i := 1; i < 6; i++ {
		rounds = append(rounds, revisedFeature(i))
	}
	x := &shapeExec{t: t, rounds: rounds}
	exit, err := f.shapeWith(x, "Add calc.is_even(n). Non-integers raise TypeError.")
	if err != nil || exit != 0 {
		t.Fatalf("exit %d, err %v\nstderr: %s", exit, err, f.Stderr)
	}
	if len(x.inputs) != 3 {
		t.Fatalf("%d rounds, want the third identical return acknowledged without another round", len(x.inputs))
	}
	if n := len(shpNamed(f.events(), "readiness_repeat_acknowledged")); n != 1 {
		t.Fatalf("%d acknowledgment events, want 1", n)
	}
	if n := len(shpNamed(f.events(), "readiness_repeat")); n != 0 {
		t.Fatalf("%d repeat stops, want none", n)
	}
}

func TestExpSH017DefaultExternalRounds(t *testing.T) {
	expSerial(t)
	if defaultExternalRounds() != 6 {
		t.Fatalf("unswitched %d, want 6", defaultExternalRounds())
	}
	t.Setenv("KOGEN_EXP", "SH-017")
	if defaultExternalRounds() != 12 {
		t.Fatalf("switched %d, want 12", defaultExternalRounds())
	}
}

func TestExpSH018QuestionRefusalLimit(t *testing.T) {
	expSerial(t)
	if questionRefusalLimit() != 8 {
		t.Fatalf("unswitched %d, want 8", questionRefusalLimit())
	}
	t.Setenv("KOGEN_EXP", "SH-018")
	if questionRefusalLimit() != 16 {
		t.Fatalf("switched %d, want 16", questionRefusalLimit())
	}
	steps := append(refusedTechnicalQuestions(8), shpSubmit("valid", shpFiles()), shpAck("ack"))
	f := newShpFx(t, steps...)
	if exit, err := f.shape("Add calc.is_even(n)."); err != nil || exit != 0 {
		t.Fatalf("eight refused question sets still allow a package: exit %d: %#v", exit, err)
	}
}

func TestExpSH019QuestionRefusalsBecomeAssumptionInstruction(t *testing.T) {
	expSerial(t)
	t.Setenv("KOGEN_EXP", "SH-019")
	steps := append(refusedTechnicalQuestions(8), shpSubmit("valid", shpFiles()), shpAck("ack"))
	f := newShpFx(t, steps...)
	if exit, err := f.shape("Add calc.is_even(n)."); err != nil || exit != 0 {
		t.Fatalf("no question_refusals failure expected: exit %d: %#v", exit, err)
	}
	reqs := shpShaperRequests(f.Prov.requests())
	got := shpOutputs(reqs[8])["q7"]
	shpContains(t, "eighth refusal feedback", got, "Do not ask again: decide every question yourself")
	shpContains(t, "eighth refusal feedback", got, "record each as an assumption")
	if strings.Contains(shpOutputs(reqs[7])["q6"], "Do not ask again") {
		t.Fatal("the instruction appears before the limit")
	}
}

func TestExpSH020EvidencedEnvironmentRefusalBecomesNote(t *testing.T) {
	expSerial(t)
	t.Setenv("KOGEN_EXP", "SH-020")
	cited := map[string]any{"questions": []any{shpQuestion("Is a key set? (evidence: lib/weather.js)", "yes", "no"), shpQuestion("Is the CLI installed? (evidence: lib/weather.js)")}}
	read := shpAnswer(shpCall("r1", "read_file", map[string]any{"path": qcRead}))
	prerequisite := func(id string) shpStep {
		return shpQuestionCheck(id, "environment_prerequisite", "environment_prerequisite")
	}
	f := newShpFx(t, read, shpSubmit("q1", cited), prerequisite("c1"), shpSubmit("q2", cited), prerequisite("c2"), shpSubmit("valid", shpFiles()), shpAck("ack"))
	qcCommit(f)
	if exit, err := f.shape("Add calc.is_even(n)."); err != nil || exit != 0 {
		t.Fatalf("no shape_environment failure expected: exit %d: %#v", exit, err)
	}
	reqs := shpShaperRequests(f.Prov.requests())
	shpContains(t, "second refusal feedback", shpOutputs(reqs[3])["q2"], "Record the environment limit as an assumption")
}

func TestExpSH021SubmitSchemaWithoutQuestions(t *testing.T) {
	expSerial(t)
	props := func() map[string]any {
		return ShaperToolDefinitions(SubmitTool)[0]["parameters"].(map[string]any)["properties"].(map[string]any)
	}
	if _, ok := props()["questions"]; !ok {
		t.Fatal("unswitched submit tool lacks questions")
	}
	if !strings.Contains(string(shaperSubmitSchema()), `"questions"`) {
		t.Fatal("unswitched schema lacks questions")
	}
	t.Setenv("KOGEN_EXP", "SH-021")
	if _, ok := props()["questions"]; ok {
		t.Fatal("switched submit tool still has questions")
	}
	if strings.Contains(string(shaperSubmitSchema()), `"questions"`) {
		t.Fatal("switched schema still has questions")
	}
	if _, ok := props()["files"]; !ok {
		t.Fatal("switched submit tool lost files")
	}
}

func TestExpSH022FirstBlockedSubmissionIsRefused(t *testing.T) {
	expSerial(t)
	blocked := map[string]any{"blocked": map[string]any{
		"paths": []any{".kogen/project.yaml"}, "reason": "the requested check definition must change"}}
	t.Run("unswitched accepts the first", func(t *testing.T) {
		expSerial(t)
		f := newShpFx(t, shpSubmit("c1", blocked))
		if exit, err := f.shape("Change the protected check definition."); err != nil || exit != 1 {
			t.Fatalf("exit %d, err %v", exit, err)
		}
		shpEq(t, "requests", len(shpShaperRequests(f.Prov.requests())), 1)
	})
	t.Run("switched refuses the first and accepts the second", func(t *testing.T) {
		expSerial(t)
		t.Setenv("KOGEN_EXP", "SH-022")
		f := newShpFx(t, shpSubmit("c1", blocked), shpSubmit("c2", blocked))
		exit, err := f.shape("Change the protected check definition.")
		if err != nil || exit != 1 {
			t.Fatalf("exit %d, err %v", exit, err)
		}
		reqs := shpShaperRequests(f.Prov.requests())
		shpEq(t, "requests", len(reqs), 2)
		shpContains(t, "refusal", shpOutputs(reqs[1])["c1"], "rework the acceptance so that no protected path is edited")
		shpContains(t, "stdout", f.Stdout.String(), "required edits touch protected files: .kogen/project.yaml")
	})
}

func TestExpSH023OwnerChoiceRecordedAsAssumption(t *testing.T) {
	expSerial(t)
	const decision = "- Zero is even. (source: request)"
	item := ownerItem(decision, "overrides", []any{ownerQuote}, []any{"Zero is even", "Zero is refused"})
	t.Run("unswitched asks the caller", func(t *testing.T) {
		expSerial(t)
		f, exit, err := ownerChoiceRun(t, ownerRequest, decision, item)
		if err != nil || exit != 5 {
			t.Fatalf("exit %d, err %v", exit, err)
		}
		shpContains(t, "stdout", f.Stdout.String(), "Questions for is-even:")
	})
	t.Run("switched records an assumption Decision", func(t *testing.T) {
		expSerial(t)
		t.Setenv("KOGEN_EXP", "SH-023")
		f, exit, _ := ownerChoiceRun(t, ownerRequest, decision, item)
		if strings.Contains(f.Stdout.String(), "Questions for is-even:") || exit == 5 {
			t.Fatalf("the caller was asked: exit %d\n%s", exit, f.Stdout.String())
		}
		ev := shpNamed(f.events(), "ask_recorded_as_assumption")
		if len(ev) != 1 {
			t.Fatalf("%d recorded-assumption events, want 1", len(ev))
		}
		shpContains(t, "decision", ev[0]["decision"].(string), ownerQuote)
		ledger := f.read(".kogen/local/shaping/is-even/decisions.json")
		shpContains(t, "ledger", ledger, "assumed from the request; the caller was not asked")
	})
}
