'use strict';
// Go test of package shape (compiled through an overlay by the steps file). One case per process, chosen by SAP_CASE; the
// observation is written as JSON to SAP_OUT. It uses only the existing approve fixture and the exported Approve entry point.
module.exports = String.raw`package shape

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

type sapChange struct {
	Path   string "json:\"path\""
	Before string "json:\"before\""
	After  string "json:\"after\""
}

func sapB64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

func sapSidecar(path, before, after string) string {
	b, err := json.Marshal([]sapChange{{path, sapB64(before), sapB64(after)}})
	if err != nil {
		panic(err)
	}
	return string(b) + "\n"
}

func TestShapeApproveExactProtectedFileReplacementsAcceptance(t *testing.T) {
	name, out := os.Getenv("SAP_CASE"), os.Getenv("SAP_OUT")
	if name == "" || out == "" {
		t.Skip("SAP_CASE and SAP_OUT select one case of the acceptance")
	}
	f := newApproveFx(t)
	const yaml = ".kogen/project.yaml"
	const sidecar = ".kogen/intents/fixture/protected-changes.json"
	orig := f.read(yaml)
	repl := "version: 1\ncommands:\n  checks:\n    - name: replacement-check\n      run: 'touch replacement-ran'\n  acceptance:\n    run: sh accept.sh\n"
	commit := func() { f.git("add", "-A"); f.git("commit", "-qm", "change") }
	put := func(before, after string) { f.write(sidecar, sapSidecar(yaml, before, after)); commit() }
	run := func(hash string) map[string]any {
		exit, output, err := f.approve(ApproveInput{Hash: hash, By: "Fixture"})
		m := map[string]any{"exit": exit, "output": output, "error": "", "marker": "", "projectYaml": f.read(yaml), "ran": f.exists("replacement-ran")}
		if err != nil {
			m["error"] = err.Error()
		}
		if f.exists(".kogen/local/approvals/fixture.json") {
			m["marker"] = f.read(".kogen/local/approvals/fixture.json")
		}
		return m
	}
	obs := map[string]any{"original": orig, "replacement": repl}
	switch name {
	case "explicit", "substitute", "drift":
		put(orig, repl)
	case "newline":
		put(orig, orig+"# end\n")
		obs["cardOther"] = run("")
		put(orig, orig+"# end")
	case "malformed":
		put(orig+"# not the original\n", repl)
	case "implicit":
		// The request text names the protected file, but there is no sidecar and project.yaml is edited in place.
		f.write(".kogen/intents/fixture/intent.md", f.read(".kogen/intents/fixture/intent.md")+"\nReplace .kogen/project.yaml with a configuration that adds a check.\n")
		f.git("add", ".kogen/intents/fixture/intent.md")
		f.git("commit", "-qm", "intent text")
		f.write(yaml, repl)
	case "ordinary":
	default:
		t.Fatalf("unknown case %s", name)
	}
	obs["card"] = run("")
	viewed := f.sha()
	obs["viewed"] = viewed
	switch name {
	case "substitute":
		put(orig, strings.Replace(repl, "replacement-check", "substituted-check", 1))
	case "drift":
		f.write(yaml, orig+"# drift\n")
		commit()
	}
	obs["approve"] = run(viewed)
	if f.exists(sidecar) {
		sum := sha256.Sum256([]byte(f.read(sidecar)))
		obs["sidecarSHA"] = hex.EncodeToString(sum[:])
	}
	b, err := json.Marshal(obs)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(out, b, 0o600); err != nil {
		t.Fatal(err)
	}
}
`;
