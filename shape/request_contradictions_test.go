package shape

import (
	"strings"
	"testing"
)

func TestRequestContradictionsRequireVerbatimLines(t *testing.T) {
	entry := func(a, b string) any {
		return map[string]any{"request_quotes": []any{a, b}, "why": "incompatible requirements"}
	}
	args := map[string]any{"request_contradictions": []any{
		entry("Uploads are limited.", "Uploads are unlimited."),
		entry("invented request line", "Uploads are unlimited."),
		entry("Uploads", "Uploads are unlimited."),
		entry("Newest first.", "Oldest first."),
	}}
	got := requestContradictions(args, "Uploads are limited.\nUploads are unlimited.\nNewest first.\nOldest first.")
	if len(got) != 2 {
		t.Fatalf("contradictions: %v", got)
	}
	for i, pair := range [][2]string{{"Uploads are limited.", "Uploads are unlimited."}, {"Newest first.", "Oldest first."}} {
		if !strings.Contains(got[i], pair[0]) || !strings.Contains(got[i], pair[1]) || strings.Index(got[i], pair[0]) >= strings.Index(got[i], pair[1]) {
			t.Fatalf("line %d: %s", i, got[i])
		}
	}
}

func TestShapeIgnoresUngroundedRequestContradiction(t *testing.T) {
	f := newShpFx(t, shpSubmit("one", shpFiles()), shpAck("ack"))
	f.Prov.route = func(req map[string]any) *shpStep {
		if !decisionRequest(req) {
			return nil
		}
		step := shpAnswer(shpCall("check", SubmitDecisionCheckTool, map[string]any{
			"items":                  []any{},
			"request_contradictions": []any{map[string]any{"request_quotes": []any{"Add calc.is_even(n).", "Never add calc.is_even(n)."}, "why": "incompatible"}},
		}))
		return &step
	}
	exit, err := f.shape("Add calc.is_even(n).")
	if err != nil || exit != 0 {
		t.Fatalf("exit %d: %v", exit, err)
	}
	shpEq(t, "published", f.read(refIntentPath), shpScopedIntentMD)
}
