package shape

import (
	"context"
	"github.com/KogenAI/kogen-coordinator/project"
	"testing"
	"time"

	"github.com/KogenAI/kogen-verification/verify"
)

func TestReadinessHistoryReviewWithoutFurnishedObservation(t *testing.T) {
	f := newShpFx(t)
	f.write(".kogen/intents/is-even/intent.md", shpIntentMD)
	f.write(ccFeaturePath, ccCorrectedFeature)
	sh := f.shaping()
	sh.started = time.Now()
	sh.role = project.Role{Provider: "chatgpt", Model: "gpt-6.1-sol", Effort: "high"}
	sh.ready = &verify.Ready{}
	sh.lastObservationsPath = ".kogen/local/shaping/is-even/older.txt"
	f.Prov.contract = []shpStep{shpAnswer(shpCall("review", SubmitContractReviewTool, map[string]any{"findings": []any{}, "environment": []any{}}))}
	if _, err := sh.contractCheck(context.Background(), "hash", ""); err != nil {
		t.Fatal(err)
	}
	reviews := ccReviews(f)
	if len(reviews) != 1 {
		t.Fatalf("reviews: %v", reviews)
	}
	if _, ok := reviews[0]["path"]; ok {
		t.Fatalf("review did not receive retained evidence: %v", reviews[0])
	}
}

func TestReadinessHistoryCachedRefusalKeepsOriginalPath(t *testing.T) {
	f := newShpFx(t)
	sh := f.shaping()
	sh.contractRefused = map[string]contractConfirmed{"old": {properties: []string{"refused"}, path: "original"}}
	sh.lastObservationsPath = "newer"
	if _, _, ok := sh.contractRefusal("old"); !ok {
		t.Fatal("missing cached refusal")
	}
	events := ccRefused(f)
	if len(events) != 1 || events[0]["path"] != "original" {
		t.Fatalf("refusal: %v", events)
	}
}
