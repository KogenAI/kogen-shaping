'use strict';
module.exports = String.raw`package shape

import (
 "context"
 "encoding/json"
 "fmt"
 "os"
 "path/filepath"
 "strings"
 "testing"
 "github.com/KogenAI/kogen-coordinator/project"
 "github.com/KogenAI/kogen-loop/sys"
)

type problemsResult struct { Exit int; Class string; Reason string; Detail string; Lines []string; Output string; Marker bool }

func TestApproveProblemsJourney(t *testing.T) {
 request:="Add calc.is_even(n).\n\n## Acceptance\n1. Alpha case. Outcome: even numbers pass.\n2. Beta case. Outcome: odd numbers fail.\n3. Gamma case. Outcome: zero passes.\n"
 feature:="Feature: Is even\n  Scenario: Alpha case\n    Given is-even: the number 4\n    Then is-even: it is even\n  Scenario: Beta case\n    Given is-even: the number 3\n    Then is-even: it is not even\n  Scenario: Gamma case\n    Given is-even: the number 0\n    Then is-even: it is even\n"
 files:=shpFiles()
 for _,v:=range files["files"].([]any) {m:=v.(map[string]any);if strings.HasSuffix(m["path"].(string),"acceptance.feature"){m["content"]=feature}}
 f:=newShpFx(t,shpSubmit("c1",files))
 f.setFeatureReport("report",feature,"PASSED",0)
 exit,err:=f.shape(request)
 if err!=nil || exit!=0 {t.Fatalf("shape exit %d err %v\n%s",exit,err,f.Stderr)}
 marker:=".kogen/local/approvals/is-even.json"
 featurePath:=".kogen/intents/is-even/acceptance.feature"
 attempt:=func() problemsResult {
  f.newSession()
  cfg,err:=project.LoadConfig(f.Root);if err!=nil {t.Fatal(err)}
  paths,err:=project.Baseline(f.Root,shpSlug,cfg);if err!=nil {t.Fatal(err)}
  hash:=project.Hash(f.Root,paths)
  exit,err:=Approve(context.Background(),f.S,ApproveInput{Project:f.Root,Slug:shpSlug,Hash:hash,By:"Fixture",Tools:verifyToolsForProblems()})
  r:=problemsResult{Exit:exit,Output:f.Stdout.String(),Marker:f.exists(marker)}
  if e,ok:=sys.AsError(err);ok { r.Class=e.Class;r.Reason=e.Reason;r.Detail=e.Detail;r.Lines=e.Lines } else if err!=nil {r.Detail=err.Error()}
  return r
 }
 // Hand-edit the package from here on: drop the shaping record so approval judges the package itself.
 if err:=os.RemoveAll(filepath.Join(f.Root,".kogen/local/shaping/is-even"));err!=nil {t.Fatal(err)}
 out:=map[string]any{}
 // Three declared scenarios are renamed away by a hand edit: three boundary problems.
 f.write(featurePath,strings.NewReplacer("Scenario: Alpha case","Scenario: Other one","Scenario: Beta case","Scenario: Other two","Scenario: Gamma case","Scenario: Other three").Replace(feature))
 out["three"]=attempt()
 // Only one is missing: one boundary problem.
 f.write(featurePath,strings.Replace(feature,"Scenario: Beta case","Scenario: Other two",1))
 out["one"]=attempt()
 b,e:=json.Marshal(out);if e!=nil{t.Fatal(e)}
 if e=os.WriteFile(os.Getenv("PROBLEMS_RESULT"),b,0600);e!=nil{t.Fatal(e)}
 fmt.Println("problems journey recorded")
}
`;
