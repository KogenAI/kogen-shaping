package shape

import (
	"strings"
	"testing"
)

func TestShapePhaseKnowledgeReachesProvider(t *testing.T) {
	parallel(t)
	for _, present := range []bool{false, true} {
		name := "absent"
		if present {
			name = "present"
		}
		t.Run(name, func(t *testing.T) {
			parallel(t)
			f := newShpFx(t, shpSubmit("c1", shpFiles()), shpAck("c2"))
			const request = "Add calc.is_even(n)."
			const knowledge = "Constitution: Keep the user in control.\nRoadmap: Ship the small calculator first.\nBrand: Clear, calm language — café.\nEnd of Shape knowledge.\n"
			const heading = "# Knowledge for the Shape phase\n\n"
			f.write(".kogen/local/knowledge/build.md", "BUILD-ONLY-KNOWLEDGE")
			f.write(".kogen/local/knowledge/review.md", "REVIEW-ONLY-KNOWLEDGE")
			if present {
				f.write(".kogen/local/knowledge/shape.md", knowledge)
			}
			if exit, err := f.shape(request); err != nil || exit != 0 {
				t.Fatalf("exit %d, err %v\nstdout: %s\nstderr: %s", exit, err, f.Stdout, f.Stderr)
			}
			shpEq(t, "published intent", f.read(".kogen/intents/is-even/intent.md"), shpScopedIntentMD)
			body := shpBody(f.Prov.requests()[0])
			shpContains(t, "request", body, "# Request\n\n"+request)
			if present {
				shpContains(t, "full knowledge followed by separate request section", body, heading+knowledge+"\n\n# Request\n\n"+request)
			} else if strings.Contains(body, heading) {
				t.Fatal("absent knowledge must not add a heading")
			}
			for _, other := range []string{"BUILD-ONLY-KNOWLEDGE", "REVIEW-ONLY-KNOWLEDGE"} {
				if strings.Contains(body, other) {
					t.Fatalf("provider received neighboring phase knowledge %q", other)
				}
			}
		})
	}
}
