// Package shape is the commands that turn requests into Intents and approvals into
// Build permission: `intent shape`, `intent refine`, `intent approve`, `intent preflight` and
// `init`'s setup conversation, with the shaping evidence they share.
package shape

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/KogenAI/kogen-coordinator/durable"
	"github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-coordinator/rules"
	"github.com/KogenAI/kogen-executor/agent"
	"github.com/KogenAI/kogen-executor/executor"
	"github.com/KogenAI/kogen-loop/provider"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-loop/tools"
	"github.com/KogenAI/kogen-verification/verify"
)

// ShapeInput is one `kogen intent shape <slug> <file|->`: the request, or the answers to the
// questions a former run left pending, already read by the caller.
type ShapeInput struct {
	Project         string // a directory inside the project's repository; empty: the session's directory
	Slug            string // valid by the caller (3 to 48 lowercase letters, digits and dashes)
	Revise          string // optional full SHA-256 of the existing ready package
	Request         string // the request or the answers: never empty
	RequestRevision string // optional opaque revision of Request (ignored for answers)
	RequestPath     string // the absolute path it was read from; empty for standard input
	// Tools are Kogen's own Node, Quint and Cucumber. When zero they come from InstallRoot.
	Tools       verify.Tools
	InstallRoot string
	// Client talks to the provider; nil is a new provider.Client.
	Client *provider.Client
	// External provides the executor of a shape role with `executor: claude-code`; nil: none.
	External External
	// EvidenceManifest is the optional staged evidence manifest: its path, absolute or relative
	// to the selected checkout root, inside the checkout's .kogen/local/ directory.
	EvidenceManifest string
	// EvidenceManifestSHA256 is the trusted expected SHA-256 of the exact manifest bytes
	// (64 lowercase hex characters), given with EvidenceManifest or not at all.
	EvidenceManifestSHA256 string
	// Now is the clock; nil is time.Now. Tests set it.
	Now func() time.Time
}

func (in ShapeInput) tools() verify.Tools {
	if in.Tools == (verify.Tools{}) && in.InstallRoot != "" {
		return verify.ToolsFromInstall(in.InstallRoot)
	}
	return in.Tools
}

// Shape is `kogen intent shape`: the shaper model turns the request into an Intent whose
// readiness Kogen has checked, or asks numbered UI/UX questions (exit 5), or reports that the
// request needs a protected edit (exit 1). Nothing is written before a valid submission,
// shaping never approves or builds. Revision and recovery share the Build lock. Refusals are *sys.Error and
// an interrupt is *sys.Interrupted; exit is also set to the matching exit code then.
func Shape(ctx context.Context, s *sys.Session, in ShapeInput) (exit int, err error) {
	exit, err = shapeRun(ctx, s, in)
	if err != nil {
		exit = ExitCode(err)
	}
	return exit, err
}

func shapeRun(ctx context.Context, s *sys.Session, in ShapeInput) (exit int, err error) {
	// The budget of this shaping is read once, before anything else, and held by the shaping.
	budget, err := budgetFromEnv(s.Getenv)
	if err != nil {
		return 0, err
	}
	dir := in.Project
	if dir == "" {
		dir = s.Cwd
	} else if !filepath.IsAbs(dir) {
		dir = filepath.Join(s.Cwd, dir)
	}
	repo, err := git.Open(dir, s.Env)
	if err != nil {
		return 0, err
	}
	root, slug := repo.Dir, in.Slug
	if in.Revise != "" {
		return reviseShape(ctx, s, in, repo)
	}
	lock, err := lockShapeRecovery(repo, s, slug)
	if err != nil {
		return 0, err
	}
	if lock != nil {
		defer lock.Release()
	}
	stateDir := filepath.Join(root, ".kogen/local/shaping", slug)
	if _, err := revisionParents(root, ".kogen/local/shaping/"+slug); err != nil {
		return 0, questionCustody("invalid", "the saved question checkpoint directory is unsafe")
	}
	st, err := readState(stateDir)
	if err != nil {
		return 0, questionCustody("invalid", "the saved question checkpoint cannot be read")
	}
	if st == nil {
		if _, err := os.Lstat(filepath.Join(stateDir, questionsFile)); err == nil {
			return 0, questionCustody("missing", "pending questions have no state checkpoint")
		} else if !errors.Is(err, fs.ErrNotExist) {
			return 0, err
		}
	}
	cfg, err := project.LoadConfig(root)
	if err != nil {
		return 0, err
	}
	if st != nil {
		if err := st.validateQuestionCheckpoint(s, root, slug, cfg); err != nil {
			return 0, err
		}
		if _, err := readLedger(stateDir); err != nil {
			return 0, questionCustody("invalid", "the saved decision ledger cannot be read: "+err.Error())
		}
	}
	// The evidence attachment is verified after the checkout is located and before provider
	// authentication or any model call; a saved question checkpoint binds the same attachment.
	attachment, err := verifyEvidenceManifest(root, in.EvidenceManifest, in.EvidenceManifestSHA256)
	if err != nil {
		return 0, err
	}
	if st != nil {
		if err := st.Checkpoint.checkEvidence(attachment); err != nil {
			return 0, err
		}
	}
	// A shaping record directory makes an Intent a Shape draft. This run's own evidence
	// creates the directory, so whether one existed is read before that.
	hadRecord := shapingRecordDir(root, slug)
	answering := false
	dropRecord := false
	if _, statErr := os.Stat(filepath.Join(root, project.IntentDir(slug))); errors.Is(statErr, fs.ErrNotExist) {
		if err := os.Remove(draftRefusalPath(root, slug)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return 0, err
		}
	} else if statErr != nil {
		return 0, statErr
	}

	ev, err := NewEvidenceWithClock(stateDir, slug, in.Now)
	if err != nil {
		return 0, err
	}
	ev.AccountTime()
	defer func() {
		if ev.Finish() == nil {
			if spent := ev.Spent(); spent != nil {
				s.Progress(spent.Line())
			}
		}
		if dropRecord {
			os.RemoveAll(stateDir) // the answer left no draft: keep the Intent without a record
		}
	}()
	ev.Record(agent.BudgetEvent(in.Client))

	if !cfg.AcceptanceConfigured() {
		return 0, sys.Fail("environment", "acceptance_unconfigured", "set commands.acceptance in .kogen/project.yaml", 3)
	}
	tools := in.tools()
	if err := verify.RequireTools(s, tools, root, cfg, false); err != nil {
		return 0, err
	}
	var ext executor.Executor
	extMax := 0
	if cfg.Models["shape"].External() {
		if ext, extMax, err = selectExternal(in.External, cfg.Models["shape"]); err != nil {
			return 0, err
		}
	}
	if err := provider.RequireLogin(s.Getenv("HOME"), ShapeRoles(cfg)); err != nil {
		return 0, err
	}
	if path := untrackedRequestPath(repo, root, in.RequestPath); path != "" {
		s.Puts("note: " + path + " is untracked; commit or move it before kogen intent build")
	}
	var ledger *decisionLedger
	if st == nil {
		// The request check runs before anything is removed, set up or asked of a model.
		request, requestNotes, err := checkRequestNotes(s, root, cfg, in.Request)
		if err != nil {
			return 0, err
		}
		if err := os.Remove(filepath.Join(stateDir, questionsFile)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return 0, err
		}
		if _, err := os.Stat(filepath.Join(root, project.IntentDir(slug))); err == nil {
			refusal, err := readDraftRefusal(root, slug)
			if err != nil {
				return 0, err
			}
			if refusal == nil && (!hadRecord || !unmatchedPass(root, slug, cfg)) {
				dropRecord = !hadRecord
				return 0, draftDiagnostic(root, slug, "exists", slug+" is already shaped", 5, nil, nil)
			}
		}
		if err := clearShapePass(root, slug); err != nil {
			return 0, err
		}
		if err := os.Remove(filepath.Join(stateDir, ledgerFile)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return 0, err
		}
		ledger = &decisionLedger{}
		origin, err := project.CaptureOrigin(root, cfg)
		if err != nil {
			return 0, err
		}
		sourcePath := in.RequestPath
		if sourcePath == "" {
			sourcePath = "-"
		}
		st = &state{Request: request, RequestRevision: in.RequestRevision, SourcePath: sourcePath, Rounds: []map[string]any{}, Origin: map[string]any{
			"head": origin.Head, "tree": origin.Tree, "configuration": origin.Configuration,
		}, requestNotes: requestNotes}
	} else {
		ledger = &decisionLedger{}
		if err := st.answerPending(in.Request); err != nil {
			return 0, err
		}
		answering = true
	}

	if attachment != nil {
		ev.Record(attachment.event(ContentHash([]byte(st.Request)), repo.Head(), root))
	}
	if missing := st.unanswered(); len(missing) > 0 {
		if err := saveState(stateDir, st); err != nil {
			return 0, err
		}
		if err := writeQuestions(root, stateDir, slug, missing); err != nil {
			return 0, err
		}
		return printQuestions(s, slug, missing), nil
	}
	// Keep the validated complete answer with the boundary before inference. A failed
	// continuation can then retry from that same boundary without losing the answer.
	if answering {
		if err := saveState(stateDir, st); err != nil {
			return 0, err
		}
	}
	// The Studio rules are loaded for every run, before any readiness work or model call, and
	// never held between runs.
	boundary := "run"
	if answering {
		boundary = "answer"
	}
	studio, err := loadStudioRules(ctx, s, root, ev, boundary, rules.Options{Now: in.Now})
	if err != nil {
		return 0, err
	}
	if len(cfg.Checks) == 0 {
		s.Progress("warning: commands.checks is empty; Builds will not run your tests")
	}
	cache := verify.NewBuildCache() // build outputs shared by this run's fresh trees; removed at its end
	defer cache.Close()
	rd := &verify.Readiness{Root: root, Repo: repo, Config: cfg, Tools: tools, Evidence: ev, BoundShapeAcceptance: true, Cache: cache}
	if err := runInitialSetup(ctx, s, rd, root, ev); err != nil {
		return 0, err
	}
	if err := ev.Timed("preparation", func() error { return verify.RequireRunner(ctx, s, tools, root, cfg) }); err != nil {
		return 0, err
	}
	client := in.Client
	if client == nil {
		client = provider.NewClient("")
	}
	sh := &shaping{s: s, in: in, repo: repo, root: root, slug: slug, cfg: cfg, role: cfg.Models["shape"], ev: ev, ext: ext, extMax: extMax,
		rd: rd, client: client, stateDir: stateDir, originals: map[string]original{}, proposed: map[string]string{},
		ledger: ledger, round: len(st.Rounds) + 1, rules: studio, budget: budget, evidence: attachment,
		contractSessions: map[string]int{}, contractChecked: map[string]bool{}, contractRefused: map[string]contractConfirmed{},
		dropInvented: true, keepStaticCopy: true}
	defer sh.releaseStaticKept()
	if answering {
		currentConfig, err := project.LoadConfig(root)
		if err != nil {
			return 0, err
		}
		if err := st.validateQuestionCheckpoint(s, root, slug, currentConfig); err != nil {
			return 0, err
		}
	}
	return sh.shape(ctx, st)
}

// setupRetryPause is how long Shape waits after a failed initial setup before it runs the setup once more.
const setupRetryPause = 10 * time.Second

var setupStatusRe = regexp.MustCompile(`\(status=(-?\d+)\)`)

// setupFailure is a failed setup command as readiness reported it: the command, its exit status
// and the last 20 lines of its output.
type setupFailure struct {
	command string
	status  int
	output  string
}

// setupFailureOf reads a refused setup (environment/setup_failed) back into its parts; ok is false
// for any other error, which is not a setup failure.
func setupFailureOf(err error) (setupFailure, bool) {
	e, ok := sys.AsError(err)
	if !ok || e.Class != "environment" || e.Reason != "setup_failed" {
		return setupFailure{}, false
	}
	f := setupFailure{}
	if m := setupStatusRe.FindStringSubmatch(e.Detail); m != nil {
		f.status, _ = strconv.Atoi(m[1])
	}
	lines := e.Lines
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.HasPrefix(lines[i], "commands.setup[") {
			if _, command, found := strings.Cut(lines[i], "]: "); found {
				f.command = command
			}
			lines = lines[:i]
			break
		}
	}
	f.output = strings.Join(lines, "\n")
	return f, true
}

// runInitialSetup runs the configured setup once before the first model request. A failed setup
// is recorded as a setup_failure event; after the first failure Shape pauses setupRetryPause (the
// wait ends early only when the context ends) and runs the whole setup once more. A second failure
// is the refusal readiness gave it. Its time, the pause included, is the run's setup time and
// is not part of the Shape elapsed time.
func runInitialSetup(ctx context.Context, s *sys.Session, rd *verify.Readiness, root string, ev *Evidence) error {
	return ev.InitialSetup(func() error {
		return ev.Timed("setup", func() error {
			attempt := func() error {
				err := rd.Setup(ctx, s, root, true)
				if f, ok := setupFailureOf(err); ok {
					ev.Record(map[string]any{"event": "setup_failure", "command": f.command, "exit_code": f.status, "output": f.output})
				}
				return err
			}
			err := attempt()
			if _, failed := setupFailureOf(err); !failed {
				return err
			}
			s.Progress(fmt.Sprintf("kogen: setup failed; running it once more in %d s", int(setupRetryPause/time.Second)))
			timer := time.NewTimer(setupRetryPause)
			defer timer.Stop()
			select {
			case <-timer.C:
			case <-ctx.Done():
				if ie := s.Err(); ie != nil {
					return ie
				}
				return ctx.Err()
			}
			return attempt()
		})
	})
}

// ---- state: the questions and answers of a conversation that spans runs (SHP-6) ----

// state is `.kogen/local/shaping/<slug>/state.json`: the request, where it came from, where
// shaping started and the rounds of questions with their answers. Rounds are kept as the
// JSON objects they were saved as, so the receipt records exactly what was asked.
type state struct {
	RequestRevision string
	PinnedInputs    []inputEntry
	Request         string
	SourcePath      string
	Origin          map[string]any
	Rounds          []map[string]any
	Transcript      []any
	Checkpoint      *questionCheckpoint
	requestNotes    []string // SH-037: request check findings passed to the shaper as notes; not persisted
}

func (st *state) toMap() map[string]any {
	rounds := make([]any, len(st.Rounds))
	for i, r := range st.Rounds {
		rounds[i] = r
	}
	m := map[string]any{"request": st.Request, "source_path": st.SourcePath, "origin": st.Origin, "rounds": rounds}
	if st.RequestRevision != "" {
		m["request_revision"] = st.RequestRevision
	}
	if st.PinnedInputs != nil {
		m["pinned_inputs"] = st.PinnedInputs
	}
	if st.Transcript != nil {
		m["transcript"] = st.Transcript
	}
	if st.Checkpoint != nil {
		m["checkpoint"] = st.Checkpoint
	}
	return m
}

func readState(dir string) (*state, error) {
	path := filepath.Join(dir, "state.json")
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 {
		return nil, fmt.Errorf("unsafe question checkpoint %s", path)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var doc struct {
		RequestRevision string              `json:"request_revision"`
		PinnedInputs    []inputEntry        `json:"pinned_inputs"`
		Request         string              `json:"request"`
		SourcePath      string              `json:"source_path"`
		Origin          map[string]any      `json:"origin"`
		Rounds          []map[string]any    `json:"rounds"`
		Transcript      []any               `json:"transcript"`
		Checkpoint      *questionCheckpoint `json:"checkpoint"`
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if err := dec.Decode(new(any)); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%s: unexpected data after the question checkpoint", path)
	}
	return &state{Request: doc.Request, RequestRevision: doc.RequestRevision, PinnedInputs: doc.PinnedInputs, SourcePath: doc.SourcePath, Origin: doc.Origin, Rounds: doc.Rounds, Transcript: doc.Transcript, Checkpoint: doc.Checkpoint}, nil
}

func saveState(dir string, st *state) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return err
	}
	if st.Checkpoint != nil {
		digest, err := st.checkpointDigest()
		if err != nil {
			return err
		}
		st.Checkpoint.Digest = digest
	}
	b, err := project.EncodeJSON(st.toMap())
	if err != nil {
		return err
	}
	// A failed or interrupted checkpoint update must not truncate the last good state.
	f, err := os.CreateTemp(dir, "state.json.*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err = f.Write(b); err == nil {
		err = durable.Sync(f)
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, "state.json"))
}

func questionsOf(round map[string]any) []map[string]any {
	list, _ := round["questions"].([]any)
	out := make([]map[string]any, 0, len(list))
	for _, q := range list {
		m, _ := q.(map[string]any)
		out = append(out, m)
	}
	return out
}

func optionsOf(question map[string]any) []map[string]any {
	list, _ := question["options"].([]any)
	out := make([]map[string]any, 0, len(list))
	for _, o := range list {
		m, _ := o.(map[string]any)
		out = append(out, m)
	}
	return out
}

func answersOf(round map[string]any) map[string]any {
	m, _ := round["answers"].(map[string]any)
	return m
}

// textOf is a value as Elixir interpolates it: text as is, nil as nothing.
func textOf(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	}
	return fmt.Sprint(v)
}

var answerLine = regexp.MustCompile(`^\s*(\d+)\s*:\s*(.*\S)\s*$`)

var letterAnswer = regexp.MustCompile(`^[a-z]$`)

// answer merges `<n>: <answer>` lines (or `all: recommended`) into the pending round.
func (st *state) answer(input string) error {
	if len(st.Rounds) == 0 {
		return errors.New("shaping state has no pending questions")
	}
	last := len(st.Rounds) - 1
	round := st.Rounds[last]
	questions := questionsOf(round)
	count := len(questions)

	var given map[string]string
	var err error
	if strings.TrimSpace(input) == "all: recommended" {
		given, err = recommendedAnswers(questions)
	} else {
		given, err = parseAnswers(input)
	}
	if err != nil {
		return err
	}
	inRange := func(n string) (int, bool) {
		i, err := strconv.Atoi(n)
		return i, err == nil && i >= 1 && i <= count
	}
	for _, n := range sortedKeys(given) {
		i, ok := inRange(n)
		if ok && letterAnswer.MatchString(given[n]) && int(given[n][0]-'a') >= len(optionsOf(questions[i-1])) {
			return sys.Fail("intent", "answer_option_invalid", fmt.Sprintf("question %d has no option %s", i, given[n]), 2)
		}
	}
	answers := map[string]any{}
	for k, v := range answersOf(round) {
		answers[k] = v
	}
	for n, a := range given {
		if _, ok := inRange(n); ok {
			answers[n] = a
		}
	}
	updated := map[string]any{}
	for k, v := range round {
		updated[k] = v
	}
	inputs, _ := round["inputs"].([]any)
	updated["inputs"] = append(slices.Clone(inputs), input)
	updated["input"] = textOf(round["input"]) + input
	updated["answers"] = answers
	st.Rounds[last] = updated
	return nil
}

// Do not append a second application of a complete answer when an invocation is retried.
func (st *state) answerPending(input string) error {
	if len(st.unanswered()) != 0 {
		return st.answer(input)
	}
	last := len(st.Rounds) - 1
	saved := st.Rounds[last]
	if err := st.answer(input); err != nil {
		return err
	}
	answers := answersOf(st.Rounds[last])
	st.Rounds[last] = saved
	if !maps.Equal(answersOf(saved), answers) {
		return sys.Fail("shape", "question_answer_changed", "this round already has a saved complete answer. Retry with the same answers to continue the saved conversation", 1)
	}
	return nil
}

func parseAnswers(input string) (map[string]string, error) {
	given := map[string]string{}
	for _, line := range strings.Split(input, "\n") {
		if m := answerLine.FindStringSubmatch(line); m != nil {
			given[m[1]] = strings.TrimSpace(m[2])
		}
	}
	if len(given) == 0 {
		return nil, sys.Fail("intent", "answers_invalid", "expected one or more lines as <n>: <letter or your words> (or all: recommended)", 2)
	}
	return given, nil
}

func recommendedAnswers(questions []map[string]any) (map[string]string, error) {
	answers := map[string]string{}
	for i, q := range questions {
		pick := -1
		for k, o := range optionsOf(q) {
			if r, ok := o["recommended"]; ok && r != nil && r != false {
				pick = k
				break
			}
		}
		if pick < 0 {
			return nil, sys.Fail("intent", "answers_invalid", fmt.Sprintf("question %d has no recommended option", i+1), 2)
		}
		answers[strconv.Itoa(i+1)] = string(rune('a' + pick))
	}
	return answers, nil
}

type numbered struct {
	n int
	q map[string]any
}

// unanswered are the questions of the latest round without an answer.
func (st *state) unanswered() []numbered {
	if len(st.Rounds) == 0 {
		return nil
	}
	round := st.Rounds[len(st.Rounds)-1]
	answers := answersOf(round)
	var out []numbered
	for i, q := range questionsOf(round) {
		if _, ok := answers[strconv.Itoa(i+1)]; !ok {
			out = append(out, numbered{i + 1, q})
		}
	}
	return out
}

// completeAnswer renders the validated, accumulated answers once at the conversation boundary.
func completeAnswer(round map[string]any) string {
	answers := answersOf(round)
	var lines []string
	for i, q := range questionsOf(round) {
		answer := textOf(answers[strconv.Itoa(i+1)])
		if letterAnswer.MatchString(answer) {
			label := textOf(optionsOf(q)[int(answer[0]-'a')]["label"])
			lines = append(lines, fmt.Sprintf("%d: %s (answer: %d: %s)", i+1, label, i+1, answer))
		} else {
			lines = append(lines, fmt.Sprintf("answer: %d: %s", i+1, answer))
		}
	}
	return strings.Join(lines, "\n")
}

// questionsFile is `.kogen/local/shaping/<slug>/questions.json`, beside state.json: the pending
// questions and their recommended options in the version 1 checkout facts envelope
// (docs/checkout-facts.md), for a caller that cannot read the printed block.
const questionsFile = "questions.json"

// writeQuestions replaces questions.json, as a whole and privately, with the pending questions.
func writeQuestions(root, dir, slug string, list []numbered) error {
	checkout, err := project.Checkout(root)
	if err != nil {
		return err
	}
	questions := make([]any, len(list))
	for i, nq := range list {
		kind := "product"
		if nq.q["kind"] == "handoff" {
			kind = "handoff"
		}
		options := []any{}
		var recommended any
		for k, o := range optionsOf(nq.q) {
			letter := string(rune('a' + k))
			rec := o["recommended"] != nil && o["recommended"] != false
			if rec && recommended == nil {
				recommended = letter
			}
			options = append(options, map[string]any{"letter": letter, "label": textOf(o["label"]), "recommended": rec})
		}
		questions[i] = map[string]any{
			"number": nq.n, "question": textOf(nq.q["question"]), "kind": kind, "options": options, "recommended": recommended,
		}
	}
	b, err := project.EncodeJSON(map[string]any{
		"schema_version": 1, "kind": "questions", "checkout": checkout, "error": nil,
		"data": map[string]any{"slug": slug, "questions": questions},
	})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, questionsFile+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(append(b, '\n'))
	if err == nil {
		err = f.Chmod(0o600)
	}
	if err == nil {
		err = durable.Sync(f)
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, filepath.Join(dir, questionsFile))
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

// printQuestions lists the questions and how to answer them (exit 5).
func printQuestions(s *sys.Session, slug string, list []numbered) int {
	s.Puts("Questions for " + slug + ":")
	if slices.ContainsFunc(list, func(nq numbered) bool { return nq.q["kind"] == "handoff" }) {
		s.Puts("This question is an authentication or security handoff, not a design choice.")
	}
	var sample []string
	for _, nq := range list {
		s.Puts(fmt.Sprintf("%d. %s", nq.n, textOf(nq.q["question"])))
		options := optionsOf(nq.q)
		pick := -1
		for k, o := range options {
			line := fmt.Sprintf("   %c) %s", 'a'+k, textOf(o["label"]))
			if r, ok := o["recommended"]; ok && r != nil && r != false {
				line += " (recommended)"
				if pick < 0 {
					pick = k
				}
			}
			s.Puts(line)
		}
		answer := "your words"
		if len(options) > 0 {
			answer = string(rune('a' + max(pick, 0)))
		}
		sample = append(sample, fmt.Sprintf("%d: %s", nq.n, answer))
	}
	s.Puts("Answer one per line as <n>: <letter or your words>, e.g. printf '" + strings.Join(sample, `\n`) + `\n' | kogen intent shape ` + slug + " -")
	s.Puts("Or enter all: recommended to use every question's recommended option.")
	return 5
}

// untrackedRequestPath is the request file's path relative to the repository when it is an
// untracked regular file inside it, else "".
func untrackedRequestPath(repo *git.Repo, root, path string) string {
	if path == "" {
		return ""
	}
	root, abs := filepath.Clean(root), filepath.Clean(path)
	rel, ok := strings.CutPrefix(abs, root+"/")
	if !ok {
		return ""
	}
	if st, err := os.Stat(abs); err != nil || !st.Mode().IsRegular() {
		return ""
	}
	res, err := repo.Run("status", "--porcelain=v1", "-z", "--untracked-files=all", "--", ":(literal)"+rel)
	if err != nil || res.Status != 0 || res.Stdout != "?? "+rel+"\x00" {
		return ""
	}
	return rel
}

// ---- the shaper conversation ----

// original is what a file held before shaping replaced it.
type original struct {
	content []byte
	absent  bool
}

// shaping is one run of the shaper conversation.
type shaping struct {
	transcript       []any // native conversation at the pending question boundary
	unpassableResult *completedUnpassable
	// controlRun and controlBound are seams for tests: the runner of the unpassable control command
	// and the bound it runs under. Nil and zero are the session's run and unpassableBound.
	controlRun   func(ctx context.Context, command, dir string, opts sys.Options) (sys.Result, error)
	controlBound time.Duration

	// Only trusted local fixture setup enables the two-witness trial. Project
	// configuration and candidate contents cannot select this schedule.
	trialWrongPair bool

	retry        retryBudget
	retryStopped bool
	// referenceRefusal is true while the contract refusal being recorded is a reference failure;
	// referenceSeen is true once one was recorded (its extra round granted), and referenceStop
	// when a second one ended the shaping.
	referenceRefusal, referenceSeen, referenceStop bool
	// batch collects the refusals of one submission's independent gates while they all run;
	// batching is false outside that.
	batch    []heldRefusal
	batching bool
	// heldRecord is a decision record refusal of a files submission, reported with the later gates.
	heldRecord *heldRefusal
	progressMu sync.Mutex // the model checks run together and report progress
	s          *sys.Session
	in         ShapeInput
	repo       *git.Repo
	root       string
	slug       string
	cfg        *project.Config
	role       project.Role
	ev         *Evidence
	rd         *verify.Readiness
	client     *provider.Client
	stateDir   string
	// ext is the executor of an external shape role (nil: the native shaper).
	ext    executor.Executor
	extMax int
	// rules is the Studio rule snapshot this run loaded; nil without Studio configuration.
	rules *studioRules
	// evidence is the verified evidence manifest bound to this run; nil without one.
	evidence *evidenceAttachment

	// budget is the charged time this shaping has; zero is the default budget.
	budget        time.Duration
	started       time.Time
	startedMS     int64 // the shaping start as a Millis value, the boundary of the charged local check time
	toolDefs      []any
	measure       ContextMeasure
	originals     map[string]original
	proposed      map[string]string // path to proposed content, accumulated over the run
	declaredSteps []string          // proposed JavaScript steps once declared in Acceptance:
	ready         *verify.Ready
	requests      int
	// preparationRefused are the failure signatures of the preparation failures refused in this run.
	preparationRefused []preparationSignature

	inspected     bool             // a read, list or search tool answered in this conversation
	externalReads map[string]bool  // paths read by the external shaper in its current turn
	docs          []map[string]any // documentation tool results of this conversation
	window        *window
	cacheID       string // this conversation's cache identity

	// ledger is the shaping's sourced decisions (nil in Refine) and round the number of this run in
	// the shaping: the question rounds in state.json when the run started, plus one.
	ledger  *decisionLedger
	round   int
	tracked map[string]bool // the files tracked at HEAD, once listed

	submissions  int // submissions made in this run
	priorInvalid int // invalid submissions before the current attempt

	request string // the request text of this shaping
	// refusedStatements retains the earliest actual refusal in this active run.
	refusedStatements map[string]int
	decisionChecks    int                 // decision check calls made
	decisionAnswers   decisionAnswerCache // the model answers of this run, by decision-check input
	pendingMarks      []assumptionMark    // lines the last decision check found to be assumptions
	// guaranteeReports maps each explicit guarantee a decision check reported as contradicted by a
	// crash Decision to the first submission that reported it; guaranteeAsk is set when a second
	// submission reported the same one.
	guaranteeReports map[string]int
	guaranteeAsk     *guaranteeConflict
	ownerAsk         *ownerChoice
	notes            []string       // advisory notes for the shaper's next answer
	decisionUsage    provider.Usage // the native decision checks' tokens
	decisionRounds   int            // the external decision check sessions' rounds

	rounds        []map[string]any // the questions and answers of the shaping state, in round order
	literalChecks int              // literal check calls made
	literalUsage  provider.Usage   // the native literal checks' tokens
	literalRounds int              // the external literal check sessions' rounds

	earlier             string         // the earlier questions and answers, as the shaper reads them
	questionChecks      int            // question check calls made
	questionUsage       provider.Usage // the native question checks' tokens
	questionRounds      int            // the external question check sessions' rounds
	evidencedRefusals   int            // evidenced environment-only question submissions in this run
	refusedQuestionSets int
	blockedRefused      bool              // SH-022: the first blocked submission was refused
	questionRefusals    []classCount      // the classes of the questions the question checks refused, in order of first refusal
	probed              map[string]bool   // the commands of the probe calls of this run
	probeTexts          map[string]string // the latest answer text of each probed command of this run
	probeOutputs        map[string]capturedProbeOutput
	readTexts           map[string]string // the latest answer text of the read_file calls of the main conversation, by cleaned path
	ranCommand          bool              // the external session completed a Bash call
	readPaths           map[string]bool   // the cleaned path arguments of the read_file calls of the main conversation
	listedPaths         map[string]bool   // the cleaned path arguments of the list_files calls of the main conversation

	contractUsage    provider.Usage               // the native contract review and confirmation calls' tokens
	contractRounds   int                          // the external contract review and confirmation sessions' rounds
	contractSessions map[string]int               // external sessions started per kind (review, confirmation)
	contractChecked  map[string]bool              // package hashes checked without a refusal
	contractRefused  map[string]contractConfirmed // package hash to the item lines of its refusal
	contractLines    []string                     // the item lines of the last contract refusal

	dropInvented     bool             // Shape drops an invented literal after its one rewrite was offered; Refine never does
	inventedOffered  bool             // the one rewrite of an invented_contract finding was offered in this run
	inventedKept     []inventedRecord // the normalized literal and scenario of each kept invented_contract finding
	inventedDropped  []inventedRecord // the literals dropped in this run, with their submission numbers
	requiredControls []requiredControl
	reviewProps      []propertyReport // the properties of the last contract review that was complete; nil otherwise
	lastGate         string           // the gate of the last refused submission
	modelTime        time.Duration    // the time of the model request that produced the current submissions
	timedAttempts    []timedAttempt   // every refused submission with its timings, oldest first
	lastChecked      *timedAttempt    // the last submission when it was checked without a gate refusal, nil otherwise
	contractRan      bool             // the contract review or confirmation ran in the current submission
	lastRefusal      []string         // its problem lines as recorded in submission_refused
	// unresolved are the refusals since the last submission answered with readiness failures.
	unresolved []shapeRefusal
	// refusedPackages maps the package of every refused files submission to the attempt that
	// first submitted it; packageKey and unchangedOf are the current submission's package and,
	// when an equal one was refused before, that attempt; unchanged is whether the current
	// submission was refused as an unchanged package.
	refusedPackages map[string]int
	packageKey      string
	unchangedOf     int
	unchanged       bool
	// lastCounted is the refusal of the last counted submission, nil when it was not refused;
	// priorRefusal is the one before the current submission. sameOf is the attempt whose refusal
	// the current one repeats. incomplete and incompleteRefusal retain a completeness
	// refusal until declared gaps are filled; pending is the next call's pre-check.
	lastCounted       *shapeRefusal
	priorRefusal      *shapeRefusal
	sameOf            int
	incomplete        bool
	incompleteRefusal *shapeRefusal
	pending           *shapeRefusal
	// lastObservationsPath is the observations file of the last readiness check, relative to the root.
	lastObservationsPath string
	lastFresh            bool // the last certify ran readiness
	// readinessObserver is a test seam: when set, it is called instead of certify for every
	// readiness observation of a package.
	readinessObserver func(ctx context.Context, files []string) (certification, error)
	staticLast        *staticRun                   // the last static observation, for overlap accounting
	staticPasses      map[staticPassKey]staticPass // passed checks of this Shape session only
	// keepStaticCopy marks Shape: its prepared static-check copy (staticKept) is kept between
	// rounds and released when the session ends, errors or is cancelled. Refine's checks keep none.
	keepStaticCopy   bool
	staticKept       *staticPreparedCopy
	lastObservations string           // the readiness observations of that check; "" when green
	readinessReview  *readinessReview // same-invocation proof awaiting acknowledgment
	// readinessObservations are the completed readiness observations of this session, by
	// candidate key; never persisted, and empty in a new session.
	readinessObservations map[observationKey]observedReadiness
	// readyToolchain is the toolchain identity the current observation was recorded under.
	readyToolchain string

	// providerErr, when set, ends a check that a provider error stopped (Refine's checks, which
	// run through a shaping bound to its scratch checkout); nil: the shaping's own ending.
	providerErr func(*sys.Error) error
}

type readinessReview struct {
	ready        *verify.Ready
	packageHash  string
	evidenceHash string
}

// toolSpan runs one native main-conversation tool call and adds its time to the shaper's tools.
func (sh *shaping) toolSpan(fn func() error) error {
	t := sh.ev.Millis()
	defer func() { sh.ev.ShaperTool(t, sh.ev.Millis()) }()
	return fn()
}

func (sh *shaping) sinceStart() time.Duration { return sh.ev.clock().Sub(sh.started) }

// releaseStaticKept removes the session's kept static-check copy, keeping its build outputs in
// the run's cache first. It runs when the session ends, errors or is cancelled.
func (sh *shaping) releaseStaticKept() {
	releaseStaticCopy(sh.rd, sh.staticKept)
	sh.staticKept = nil
}

// chargedTime is the wall time since the shaping started less the cold runtime installation time and
// less the union of the completed readiness, static, contract and model check wall time: the
// shaper's own time.
func (sh *shaping) chargedTime() time.Duration {
	return max(0, sh.sinceStart()-sh.ev.InstallTime()-sh.ev.CheckUnchargedTime(sh.startedMS))
}

func (sh *shaping) elapsed() int64 { return sh.sinceStart().Milliseconds() / 1000 }

func (sh *shaping) progress(line string) {
	sh.progressMu.Lock()
	defer sh.progressMu.Unlock()
	sh.s.Progress(fmt.Sprintf("%s (%d s)", line, sh.elapsed()))
}

// bareProgress prints a line as it is, without the elapsed-time suffix of progress.
func (sh *shaping) bareProgress(line string) {
	sh.progressMu.Lock()
	defer sh.progressMu.Unlock()
	sh.s.Progress(line)
}

func (sh *shaping) overlay() map[string][]byte { return overlayOf(sh.proposed) }

func overlayOf(proposed map[string]string) map[string][]byte {
	m := make(map[string][]byte, len(proposed))
	for p, c := range proposed {
		m[p] = []byte(c)
	}
	return m
}

func (sh *shaping) mainTools() []string {
	return []string{tools.ReadFileTool, tools.ViewImageTool, tools.ListFilesTool, tools.SearchTextTool, ProbeTool, tools.DocumentationTool}
}

// outcomeKind is how a conversation ended.
type outcomeKind int

const (
	outNone outcomeKind = iota
	outInvalid
	outObservations
	outQuestions
	outBlocked
	outReady
	outNoTool
	outPrecheck        // a submit call that was pre-checked and not counted
	outQuestionRefused // a well-formed question set refused by its own bounded gate
)

type outcome struct {
	kind      outcomeKind
	detail    string // outNoTool: the stop's detail line
	problems  []string
	questions []map[string]any
	paths     []string
	reason    string
}

func (sh *shaping) shape(ctx context.Context, st *state) (int, error) {
	sh.started = sh.ev.clock()
	sh.startedMS = sh.ev.Millis()
	t0 := sh.started
	role := sh.role
	var restored []string
	if st.Checkpoint != nil {
		st.Checkpoint.Memory.restore(sh)
		restored = sortedKeys(sh.proposed)
		if err := sh.keepProposals(); err != nil {
			return 0, err
		}
	} else {
		var err error
		restored, err = sh.restoreDraftHelpers()
		if err != nil {
			return 0, err
		}
	}

	defs := ShaperToolDefinitions(sh.mainTools()...)
	defs = append(defs, ShaperToolDefinitions(ProposeFilesTool, CheckPackageTool, SubmitTool)...)
	sh.toolDefs = agent.AsAny(defs)

	protected, err := project.Protected(sh.root, sh.cfg)
	if err != nil {
		return 0, err
	}
	selected, nav, err := Navigation(sh.repo)
	if err != nil {
		return 0, err
	}
	var pinned []inputEntry
	var capture *[]inputEntry
	if sh.ext == nil && len(st.Rounds) == 0 {
		capture = &pinned
	}
	blocks, err := contextBlocks(promptInput{root: sh.root, slug: sh.slug, cfg: sh.cfg, state: st, protected: protected, selected: selected, ledger: sh.ledger, current: sh.checkoutDigest, restored: restored, evidence: sh.evidence,
		head: nav["revision"].(map[string]any)["head"].(string), inputs: capture})
	if err != nil {
		return 0, err
	}
	sh.request = st.Request
	sh.earlier = roundsText(st.Rounds)
	sh.rounds = st.Rounds
	input := []any{map[string]any{"role": "user", "content": blocks}}
	if sh.ext == nil && len(st.Rounds) > 0 {
		pinned = st.PinnedInputs
		if pinned == nil {
			head, _ := st.Origin["head"].(string)
			pinned = legacyPinnedDocuments(st.Transcript, st.Request, head)
			if sh.evidence != nil {
				pinned = append(pinned, sh.evidence.referenceInputs()...)
			}
		}
		input = append(slices.Clone(st.Transcript), map[string]any{"role": "user", "content": completeAnswer(st.Rounds[len(st.Rounds)-1])})
	}
	sh.window = newShapeWindow(sh.root, sh.slug, input[:1])
	if st.Checkpoint != nil {
		st.Checkpoint.Memory.restoreWindow(sh.window)
	}
	sh.cacheID = startConversation(sh.ev, "shape")
	sh.rd.BeforeRecord = func() error { return sh.window.validate(sh.root) }
	sh.rd.Gate = func(ready *verify.Ready) error {
		if err := readinessGate(ready); err != nil {
			return err
		}
		if err := sh.preparationGate(ready); err != nil {
			return err
		}
		return sh.unpassableGate(ctx, ready)
	}

	var res outcome
	var usageLine string
	if sh.ext != nil {
		var x *extSession
		res, x, err = sh.converseExternal(ctx, blocks)
		if x != nil {
			usageLine = fmt.Sprintf("shape %s/%s %s %d round(s) wall_ms=%d", role.Model, role.Effort, executor.ClaudeCode, x.rounds+sh.decisionRounds+sh.literalRounds+sh.contractRounds+sh.questionRounds, time.Since(t0).Milliseconds())
		}
		if err != nil {
			return 0, err
		}
	} else {
		var usage provider.Usage
		var advisory []inputEntry
		if sh.rules != nil {
			advisory = sh.rules.inputs
		}
		sh.client = withInputTransport(sh.client)
		dispatch := inputDispatch{ev: sh.ev, kind: "shape", identity: sh.cacheID, manifest: contextManifest(st.Request, st.RequestRevision, pinned, advisory)}
		res, usage, err = sh.converse(ctx, input, st.Checkpoint != nil, &dispatch)
		if err != nil {
			if e, ok := sys.AsError(err); ok && e.Class == "provider" {
				return 0, sh.providerFailed(e)
			}
			return 0, err
		}
		usageLine = fmt.Sprintf("shape %s/%s %s wall_ms=%d", role.Model, role.Effort, sh.decisionUsage.Add(sh.literalUsage).Add(sh.contractUsage).Add(sh.questionUsage).Add(usage).Line(), time.Since(t0).Milliseconds())
	}

	switch res.kind {
	case outInvalid:
		if sh.incomplete {
			e := sys.Fail("shape", "incomplete_package", fmt.Sprintf("blocked: the shaper could not complete the package within %d attempts", submissionRetryLimit()), 1)
			gap := sh.incompleteRefusal
			problems := sh.declaredGaps(sh.proposed)
			if gap.gate == "validation" {
				problems = append(slices.Clone(gap.problems), problems...)
			}
			e.Lines = append([]string{fmt.Sprintf("unresolved gap (attempt %d, gate %s):", gap.attempt, gap.gate)}, problems...)
			e.Lines = append(append(e.Lines, sh.earliestLines()...), sh.refusalCountsLines()...)
			return 0, e
		}
		if len(sh.originals) > 0 {
			if sh.lastGate == contractGate {
				if err := sh.writeContractContradictions(sh.contractLines); err != nil {
					return 0, err
				}
			}
			problems := append(append(slices.Clone(res.problems), sh.earliestLines()...), sh.refusalCountsLines()...)
			data, err := json.Marshal(draftRefusal{Gate: sh.lastGate, Problems: problems})
			if err != nil {
				return 0, err
			}
			if err := os.WriteFile(draftRefusalPath(sh.root, sh.slug), data, 0600); err != nil {
				return 0, err
			}
			var files []string
			for p := range sh.originals {
				files = append(files, p)
			}
			diagnostic := draftDiagnostic(sh.root, sh.slug, "not_ready", "the Intent is not ready to build", 1, append([]string{"Refusing check: " + sh.lastGate}, problems...), files)
			if e, ok := sys.AsError(diagnostic); ok && sh.referenceStop {
				e.Lines = append(e.Lines, referenceUnrepairedLine)
			}
			return 0, diagnostic
		}
		e := sys.Fail("shape", "invalid_output", fmt.Sprintf("the shaper's output was not a valid Intent after %d attempts", submissionRetryLimit()), 1)
		e.Lines = append(append(slices.Clone(res.problems), sh.earliestLines()...), sh.refusalCountsLines()...)
		if sh.referenceStop {
			e.Lines = append(e.Lines, referenceUnrepairedLine)
		}
		return 0, e
	case outNoTool:
		e := sys.Fail("shape", "invalid_output", res.detail, 1)
		e.Lines = res.problems
		return 0, e
	case outQuestions:
		round := map[string]any{"questions": questionList(res.questions), "answers": map[string]any{}}
		st.Rounds = append(st.Rounds, round)
		if sh.ext == nil {
			st.Transcript = sh.transcript
			st.PinnedInputs = pinned
		}
		if err := sh.captureQuestionCheckpoint(st); err != nil {
			return 0, err
		}
		if err := saveState(sh.stateDir, st); err != nil {
			return 0, err
		}
		list := make([]numbered, len(res.questions))
		for i, q := range res.questions {
			list[i] = numbered{i + 1, q}
		}
		if err := writeQuestions(sh.root, sh.stateDir, sh.slug, list); err != nil {
			return 0, err
		}
		return printQuestions(sh.s, sh.slug, list), nil
	case outBlocked:
		return sh.printBlocked(res), nil
	}

	// ready
	if err := sh.window.validate(sh.root); err != nil {
		return 0, err
	}
	rounds := make([]map[string]any, len(st.Rounds))
	copy(rounds, st.Rounds)
	origin := project.SourceOrigin{
		Head: textOf(st.Origin["head"]), Tree: textOf(st.Origin["tree"]), Configuration: textOf(st.Origin["configuration"]),
	}
	if err := project.CaptureSource(sh.root, sh.slug, sh.cfg, project.ShapeSource{
		Request: st.Request, SourcePath: st.SourcePath, Rounds: rounds, Origin: origin,
	}); err != nil {
		return 0, err
	}
	if err := sh.rd.RecordPass(sh.s, sh.slug, sh.ready); err != nil {
		return 0, err
	}
	if err := recordShapePass(sh.root, sh.slug, sh.cfg, sh.finalUnpassable()); err != nil {
		return 0, err
	}
	// A fresh Shape from a request replaces the package: an earlier approval of another
	// package moves into the approval history, so the new one is approved as a first approval.
	if err := retireStaleApproval(sh.s, sh.root, sh.slug, sh.cfg); err != nil {
		return 0, err
	}
	if err := os.Remove(draftRefusalPath(sh.root, sh.slug)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return 0, err
	}
	os.Remove(filepath.Join(sh.stateDir, "state.json"))
	os.Remove(filepath.Join(sh.stateDir, questionsFile))
	os.Remove(filepath.Join(sh.stateDir, contractContradictionsFile))
	var added []string
	for p, o := range sh.originals {
		if o.absent {
			added = append(added, p)
		}
	}
	return sh.printReady(added, usageLine), nil
}

func questionList(qs []map[string]any) []any {
	out := make([]any, len(qs))
	for i, q := range qs {
		out[i] = q
	}
	return out
}

// providerFailed reports the provider error, then ends shaping with the sentence that says
// what to rerun.
func (sh *shaping) providerFailed(e *sys.Error) error {
	if sh.providerErr != nil {
		return sh.providerErr(e)
	}
	e = agent.WithOriginHint(e)
	sh.s.Out(e.Render())
	if kept := sortedKeys(sh.proposed); len(kept) > 0 {
		if err := sh.keepProposals(); err != nil {
			return err
		}
		sh.s.Puts(fmt.Sprintf("kogen: shaping kept %d proposed file(s) under %s: %s", len(kept), proposedDir(sh.slug), strings.Join(kept, ", ")))
	}
	var retry string
	if sh.in.RequestPath == "" {
		retry = "kogen intent shape " + sh.slug + " - with the original request on stdin (or the same answers if questions are pending)"
	} else {
		retry = "kogen intent shape " + sh.slug + " " + ShellQuote(sh.in.RequestPath) + " with that request file (or the same answers file if questions are pending)"
	}
	sentence := "shaping stopped on a provider error after its retries; the failed request wrote no files. Rerun " + retry + ", or write the Intent yourself."
	if e.Reason == "login" || e.Reason == "usage_limit" {
		sentence = "shaping stopped on a provider error that retrying cannot fix; the failed request wrote no files. Fix the account, then rerun " + retry + "."
	}
	return sys.Fail("shape", "provider_failed", sentence, 4)
}

// budgetValue is the budget of this shaping.
func (sh *shaping) budgetValue() time.Duration { return budgetOr(sh.budget) }

// converse runs until a valid submission or the invalid-submission budget ends (SHP-4, SHP-8).
func (sh *shaping) converse(ctx context.Context, input []any, resume bool, dispatch *inputDispatch) (outcome, provider.Usage, error) {
	var usage provider.Usage
	turns := newTurns("shape")
	defer func() { shapeTurnCounts(turns, sh.ev, &sh.requests, sh.budgetValue(), sh.sinceStart) }()
	home := sh.s.Getenv("HOME")
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	redactor := verify.NewRedactor(sh.s.Env, home)
	// sinceSubmit counts the tool-free answers since the shaper's last submit call; last is
	// that submission when it did not end the conversation.
	sinceSubmit := 0
	// Preparation tool calls break an idle streak, but do not erase audit totals
	// or grant another first-answer recovery allowance after the same submission.
	noToolStreak := 0
	var last lastSubmission
	var lastAnswer string
	first, restarted, extraRequest := input[0], false, false
	for {
		if sh.sinceStart() >= wallCeiling {
			return ceilingStop(sh.budgetValue(), last, lastAnswer, turns.noTool, sh.budgetAttempts(), sh.ev.InstallTime(), sh.ev.StaticUnchargedTime()), usage, nil
		}
		if budgetSpent(sh.budgetValue(), sh.chargedTime()) && expOn("SH-011") && !extraRequest && last.kind == outInvalid {
			extraRequest = true
		} else if budgetSpent(sh.budgetValue(), sh.chargedTime()) {
			return budgetStop(sh.budgetValue(), last, lastAnswer, turns.noTool, sh.chargedTime(), sh.requests, sh.budgetAttempts(), sh.ev.InstallTime(), sh.ev.StaticUnchargedTime()), usage, nil
		}
		sh.s.Progress(fmt.Sprintf("kogen: shaping (request %d, %d s)", sh.requests+1, sh.elapsed()))
		t0 := time.Now()

		revision, err := CurrentRevision(sh.repo)
		if err != nil {
			return outcome{}, usage, err
		}
		manifest, err := sh.writeManifest(revision)
		if err != nil {
			return outcome{}, usage, err
		}
		enc, err := project.EncodeJSON(manifest)
		if err != nil {
			return outcome{}, usage, err
		}
		if !resume {
			input = append(input, map[string]any{"role": "user", "content": "Cumulative proposal manifest: " + string(enc)},
				map[string]any{"role": "user", "content": budgetLineFor(sh.budgetValue(), sh.chargedTime())})
		}
		event, err := selectionEvent(input, manifest, sh.measure)
		if err != nil {
			return outcome{}, usage, err
		}
		sh.ev.Record(event)

		req := conversationRequest(provider.Request{
			Role: ProviderRole(sh.role), Instructions: sh.withRules(ShaperInstructions()), Input: input, Tools: sh.toolDefs,
			Scope: sh.ev.Dir, Context: map[string]any{"phase": "shape", "role": "shape", "slug": sh.slug},
		}, sh.cacheID)
		turns.apply(&req)
		if resume {
			// The first request must include the exact saved prefix and applied answer.
			// Do not compact it into a new handoff before it has reached the model.
			size, err := tools.Measure(sh.client.Body(req), req.Role)
			if err != nil {
				return outcome{}, usage, err
			}
			if !size.Fits {
				return outcome{}, usage, sys.Fail("shape", "question_custody_too_large",
					"the saved transcript and complete answer exceed the model input limit. Keep the checkpoint and use a new Intent slug if you need to start a fresh conversation.", 1)
			}
			resume = false
		}
		input, err = sh.window.prepare(windowPrep{role: req.Role,
			root: sh.root, ev: sh.ev, progress: sh.progress,
			render: func(items []any) map[string]any { r := req; r.Input = items; return sh.client.Body(r) },
			state: func(head windowRef, count int, snapshot map[string]any, observations []any) map[string]any {
				state := turns.extend(map[string]any{
					"history": map[string]any{"head": head.value(), "count": count}, "manifest": manifest,
					"declared_steps": nonNilStrings(sh.declaredSteps), "inspected": sh.inspected,
					"documentation": snapshot, "invalid_submissions": turns.invalid, "readiness": windowReadyRecord(sh.ready),
					"assistant_observations": observations,
				})
				if noToolStreak > 0 {
					state["consecutive_no_tool_turns"] = noToolStreak
				}
				return state
			},
		}, input)
		if err != nil {
			return outcome{}, usage, err
		}
		req.Input = input
		turns.announce(req, sh.role, sh.ev)
		call := sh.ev.BeginCall("shape", "", revision.Map(), "main shaping", sh.role).Sized(sh.client, req)
		resp, err := tools.Deliver(input, "shape", sh.ev.Record, func() (*provider.Response, error) {
			sh.requests++
			sent := sh.ev.Millis()
			sentAt := sh.ev.clock()
			r, err := sh.client.Respond(dispatch.context(ctx), sh.s, req, call)
			call.End(r, err)
			sh.ev.ShaperModel(sent, sh.ev.Millis())
			sh.modelTime = sh.ev.clock().Sub(sentAt)
			return r, err
		})
		if err != nil {
			return outcome{}, usage, err
		}
		sh.progress(fmt.Sprintf("kogen: shape response %s wall_ms=%d", resp.Usage.Line(), time.Since(t0).Milliseconds()))
		usage = usage.Add(resp.Usage)
		calls := tools.Calls(resp.Items)
		input = append(input, tools.Replay(resp.Items)...)
		toolFree := turns.answered(len(calls))
		if toolFree {
			noToolStreak++
			sinceSubmit++
			lastAnswer = sh.recordToolFreeAnswer(resp.Items, turns.noTool, redactor)
		} else {
			noToolStreak = 0
		}

		var outputs []any
		var result outcome
		for i := 0; i < len(calls); {
			c := calls[i]
			i++
			if err := sh.window.validate(sh.root); err != nil {
				return outcome{}, usage, err
			}
			if result.kind != outNone {
				outputs = append(outputs, toolOutput(c, "ignored: only one submit counts per response"))
				continue
			}
			if n := readRun(calls[i-1:]); n > 0 {
				group := calls[i-1 : i-1+n]
				i += n - 1
				var answers []tools.Output
				err := sh.toolSpan(func() (err error) { answers, err = sh.runReadGroup(ctx, group); return })
				if err != nil {
					return outcome{}, usage, err
				}
				for k, a := range answers {
					outputs = append(outputs, toolOutput(group[k], a))
				}
				continue
			}
			switch {
			case c.Name == ProposeFilesTool:
				var text string
				err := sh.toolSpan(func() (err error) { text, err = sh.proposeFiles(c.Args()); return })
				if err != nil {
					return outcome{}, usage, err
				}
				outputs = append(outputs, toolOutput(c, text))
			case c.Name == CheckPackageTool:
				var text string
				err := sh.toolSpan(func() (err error) { text, err = sh.checkPackage(c.Args()); return })
				if err != nil {
					return outcome{}, usage, err
				}
				outputs = append(outputs, toolOutput(c, text))
			case c.Name == SubmitTool:
				sh.priorInvalid = sh.retry.consecutive
				text, r, err := sh.submit(ctx, c.Args())
				if err != nil {
					return outcome{}, usage, err
				}
				result = r
				outputs = append(outputs, toolOutput(c, text))
			default:
				var out tools.Output
				err := sh.toolSpan(func() (err error) { out, err = sh.runTool(ctx, c); return })
				if err != nil {
					return outcome{}, usage, err
				}
				sh.noteTool(c.Name, out)
				if c.Name == tools.DocumentationTool {
					row := sh.ev.RetainDocumentation(c.Args(), out.Text)
					started, finished := DocumentationProgress(row)
					sh.progress(started)
					sh.progress(finished)
				}
				if e := tools.ReadEvent(c, out, "shape"); e != nil {
					sh.ev.Record(e)
				}
				outputs = append(outputs, toolOutput(c, out))
			}
		}
		input = append(input, outputs...)

		switch {
		case result.kind == outQuestionRefused:
			sinceSubmit = 0
			last = lastSubmission{kind: outInvalid, attempt: sh.submissions, gate: sh.lastGate, problems: sh.lastRefusal, earliest: sh.earliestLines()}
			sh.ev.NextAttempt()
		case result.kind == outInvalid:
			turns.invalid++
			if sh.retryStopped {
				switch {
				case expOn("SH-010") && !restarted:
					restarted = true
					sh.restartRetry()
					input = sh.freshSeed(first)
					sh.window = newShapeWindow(sh.root, sh.slug, input[:1])
					sinceSubmit, noToolStreak = 0, 0
					last = lastSubmission{kind: outInvalid, attempt: sh.submissions, gate: sh.lastGate, problems: sh.lastRefusal, earliest: sh.earliestLines()}
					sh.ev.NextAttempt()
					continue
				case expOn("SH-008") && !restarted:
					restarted = true
					sh.restartRetry()
					input = append(input, map[string]any{"role": "user", "content": changeApproachNote})
				default:
					return result, usage, nil
				}
			}
			sinceSubmit = 0
			last = lastSubmission{kind: outInvalid, attempt: sh.submissions, gate: sh.lastGate, problems: sh.lastRefusal,
				unchanged: sh.unchanged, earliest: sh.earliestLines()}
			sh.ev.NextAttempt()
		case result.kind == outObservations:
			sinceSubmit = 0
			last = lastSubmission{kind: outObservations, attempt: sh.submissions, path: sh.lastObservationsPath}
			sh.ev.NextAttempt()
		case result.kind == outBlocked, result.kind == outQuestions, result.kind == outReady:
			if result.kind == outQuestions {
				sh.transcript = slices.Clone(input)
			}
			return result, usage, nil
		case toolFree:
			if shapeAnswerLimit(sinceSubmit) {
				if expOn("SH-014") {
					input = append(input, map[string]any{"role": "user", "content": demandSubmitMessage(last)})
					continue
				}
				return noToolStop(last, lastAnswer), usage, nil
			}
			sh.ev.NextAttempt()
			if sinceSubmit == 1 && last.repairable() {
				turns.recover()
				sh.ev.Record(last.recoveryEvent(sh.requests + 1))
				input = append(input, map[string]any{"role": "user", "content": last.recoveryMessage()})
				continue
			}
			input = append(input, map[string]any{"role": "user", "content": turns.reminder})
		}
	}
}

// converseExternal is the external shaper's conversation: one fresh read-only session; each
// final structured result is the existing `submit` payload, routed through the same submission
// rules, and Kogen's actual feedback returns to the same session, previewed on stderr before
// the next round is announced. Invalid submissions in a row end it like the native shaper.
func (sh *shaping) converseExternal(ctx context.Context, blocks []any) (outcome, *extSession, error) {
	sh.externalReads = make(map[string]bool)
	stable := sh.withRules(ShaperInstructions()) + "\n\n" + externalBriefFor(sh.budgetValue()) + "\n\n" + blocksText(blocks)
	x, err := startExternal(ctx, sh.ext, sh.extMax, sh.repo, sh.root, sh.s.Getenv("HOME"),
		filepath.Join(sh.ev.Dir, "executor-shape"), sh.slug, sh.role, stable, budgetLineFor(sh.budgetValue(), sh.chargedTime()), shaperSubmitSchema(), sh.ev, sh.evidence,
		func(e map[string]any) {
			if p := externalReadPath(sh.root, e); p != "" {
				sh.externalReads[p] = true
			}
			if inspectedBy(e) {
				sh.inspected = true
				if e["name"] == "Bash" {
					sh.ranCommand = true
				}
			}
		})
	if err != nil {
		return outcome{}, nil, err
	}
	defer x.close()
	defer func() { sh.ev.Record(x.summary()) }()
	feedback := ""
	feedbackText := ""
	var last lastSubmission
	repeats := readinessRepeats{}
	extReset, extraRound := false, false
	for {
		if sh.sinceStart() >= wallCeiling {
			return ceilingStop(sh.budgetValue(), last, "", 0, sh.budgetAttempts(), sh.ev.InstallTime(), sh.ev.StaticUnchargedTime()), x, nil
		}
		if budgetSpent(sh.budgetValue(), sh.chargedTime()) && expOn("SH-012") && !extraRound && last.kind == outInvalid {
			extraRound = true
		} else if budgetSpent(sh.budgetValue(), sh.chargedTime()) {
			return budgetStop(sh.budgetValue(), last, "", 0, sh.chargedTime(), x.rounds, sh.budgetAttempts(), sh.ev.InstallTime(), sh.ev.StaticUnchargedTime()), x, nil
		}
		if feedback != "" {
			for _, line := range roundFeedbackLines(x.rounds, feedbackText) {
				sh.s.Progress(line)
			}
			feedback = budgetLineFor(sh.budgetValue(), sh.chargedTime()) + "\n\n" + feedback
		}
		sh.s.Progress(fmt.Sprintf("kogen: shaping (external round %d, %d s)", x.rounds+1, sh.elapsed()))
		clear(sh.externalReads)
		roundStart := sh.ev.clock()
		res, err := x.round(ctx, feedback)
		if err != nil {
			return outcome{}, x, err
		}
		sh.modelTime = sh.ev.clock().Sub(roundStart)
		if res.Ending != executor.EndFinish {
			return outcome{}, x, executor.Fail(executor.ReasonProtocol, "the shaper ended its round without a submission")
		}
		args, err := submissionArgs(res.Structured)
		if err != nil {
			return outcome{}, x, err
		}
		sh.priorInvalid = sh.retry.consecutive
		text, out, err := sh.submit(ctx, args)
		if err != nil {
			return outcome{}, x, err
		}
		switch out.kind {
		case outInvalid:
			if sh.retryStopped {
				if !expOn("SH-009") || extReset {
					return out, x, nil
				}
				extReset = true
				sh.restartRetry()
				text += "\n\n" + sh.refusalListText()
			}
		case outObservations:
			x.grantAcknowledgment()
			switch n := repeats.note(text); {
			case n >= readinessRepeatLimit() && expOn("SH-016"):
				// Acknowledge for the shaper: resubmit the exact current artifact.
				var files []any
				for _, p := range sortedKeys(sh.proposed) {
					files = append(files, map[string]any{"path": p, "content": sh.proposed[p]})
				}
				sh.ev.Record(map[string]any{"event": "readiness_repeat_acknowledged", "attempt": sh.submissions, "count": n})
				ackText, ackOut, ackErr := sh.submit(ctx, map[string]any{"files": files})
				if ackErr != nil {
					return outcome{}, x, ackErr
				}
				text, out = ackText, ackOut
				if out.kind == outReady || out.kind == outBlocked || out.kind == outQuestions {
					return out, x, nil
				}
			case n >= readinessRepeatLimit():
				sh.ev.Record(map[string]any{"event": "readiness_repeat", "attempt": sh.submissions, "count": n, "path": sh.lastObservationsPath})
				return readinessRepeatStop(sh.submissions, n, sh.lastObservationsPath), x, nil
			case n == 2:
				text += readinessRepeatNotice(n)
			}
		case outPrecheck, outQuestionRefused:
		case outBlocked, outQuestions, outReady:
			return out, x, nil
		}
		if out.kind == outInvalid {
			last = lastSubmission{kind: outInvalid, attempt: sh.submissions, gate: sh.lastGate, problems: sh.lastRefusal, earliest: sh.earliestLines()}
		}
		revision, err := CurrentRevision(sh.repo)
		if err != nil {
			return outcome{}, x, err
		}
		manifest, err := sh.writeManifest(revision)
		if err != nil {
			return outcome{}, x, err
		}
		enc, err := project.EncodeJSON(manifest)
		if err != nil {
			return outcome{}, x, err
		}
		feedbackText = text
		feedback = text + "\n\nCumulative proposal manifest: " + string(enc)
	}
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// noteTool records what a tool answer means for the conversation: reading the repository
// counts as inspection, and a documentation result is kept for the lookups it may cite.
func (sh *shaping) noteTool(name string, out tools.Output) {
	switch name {
	case tools.ReadFileTool, tools.ListFilesTool, tools.SearchTextTool:
		sh.inspected = true
	case tools.DocumentationTool:
		var result map[string]any
		if err := json.Unmarshal([]byte(out.Text), &result); err == nil && result != nil {
			sh.docs = append(sh.docs, result)
			sh.window.documentation = sh.docs
		}
	}
}

// proposedDir is the private custody folder of a shaping's proposals, relative to the checkout.
func proposedDir(slug string) string {
	return ".kogen/local/shaping/" + slug + "/proposed/"
}

// keepProposals writes every proposal, with its exact bytes, under the custody folder.
func (sh *shaping) keepProposals() error {
	for _, p := range sortedKeys(sh.proposed) {
		dest := filepath.Join(sh.root, ".kogen/local/shaping", sh.slug, "proposed", p)
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(dest, []byte(sh.proposed[p]), 0o666); err != nil {
			return err
		}
	}
	return nil
}

// proposeFiles is the propose_files tool: well-formed files join the accumulated proposals and
// are kept at once; a malformed or unsafe call retains nothing. It is not a submission.
func (sh *shaping) proposeFiles(args map[string]any) (string, error) {
	list, _ := args["files"].([]any)
	var sub submission
	problems := []string{"propose_files takes a non-empty files list"}
	if len(list) > 0 {
		var refProblem string
		list, refProblem = sh.expandProbeOutputs(list)
		if refProblem != "" {
			return "invalid proposal: " + refProblem + "\nNo files from this call were retained; earlier proposals are unchanged.", nil
		}
		var err error
		if sub, problems, err = sh.validateFiles(list); err != nil {
			return "", err
		}
	}
	if problems != nil {
		return "invalid proposal:\n" + strings.Join(problems, "\n") +
			"\nNo files from this call were retained; earlier proposals are unchanged.", nil
	}
	paths := make([]string, len(sub.files))
	for i, f := range sub.files {
		sh.proposed[f.path] = f.content
		paths[i] = f.path
	}
	if err := sh.keepProposals(); err != nil {
		return "", err
	}
	joined := strings.Join(paths, ", ")
	sh.ev.Record(map[string]any{"event": "proposal_retained", "paths": paths, "proposed": len(sh.proposed)})
	sh.progress(fmt.Sprintf("kogen: shape proposal retained: %s (%d proposed file(s))", joined, len(sh.proposed)))
	return fmt.Sprintf("retained: %s; %d proposed file(s) in all. Nothing was checked: submit to check the complete package.", joined, len(sh.proposed)), nil
}

// writeManifest keeps the proposals and the originals they replace under the shaping folder
// and describes them for the shaper.
func (sh *shaping) writeManifest(revision Revision) (map[string]any, error) {
	proposed := []any{}
	for _, p := range sortedKeys(sh.proposed) {
		dest := filepath.Join(sh.root, ".kogen/local/shaping", sh.slug, "proposed", p)
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(dest, []byte(sh.proposed[p]), 0o666); err != nil {
			return nil, err
		}
		proposed = append(proposed, map[string]any{
			"path": p, "sha256": ContentHash([]byte(sh.proposed[p])), "source": dest, "revision": revision.Map(),
		})
	}
	originals := []any{}
	for _, p := range sortedKeys(sh.originals) {
		o := sh.originals[p]
		if o.absent {
			originals = append(originals, map[string]any{"path": p, "source": "original absence", "sha256": nil})
			continue
		}
		dest := filepath.Join(sh.root, ".kogen/local/shaping", sh.slug, "original", p)
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(dest, o.content, 0o666); err != nil {
			return nil, err
		}
		originals = append(originals, map[string]any{"path": p, "source": dest, "sha256": ContentHash(o.content)})
	}
	manifest := map[string]any{"proposed": proposed, "originals": originals}
	if captures := sh.capturedOutputManifest(); len(captures) > 0 {
		manifest["captured_probe_outputs"] = captures
	}
	return manifest, nil
}

// noteReach keeps the cleaned path of a read_file or list_files call of the main conversation,
// whatever the call returns; a missing or empty list_files path is the whole repository.
func (sh *shaping) noteReach(name string, args map[string]any) {
	path, _ := args["path"].(string)
	switch name {
	case tools.ReadFileTool:
		if sh.readPaths == nil {
			sh.readPaths = map[string]bool{}
		}
		sh.readPaths[cleanCitedPath(path)] = true
	case tools.ListFilesTool:
		if sh.listedPaths == nil {
			sh.listedPaths = map[string]bool{}
		}
		sh.listedPaths[cleanCitedPath(path)] = true
	}
}

var probeSummary = regexp.MustCompile(`\Aexit status: -?\d+\ntimed_out: (?:true|false)\nwall: [\d.]+ s(?:\n|\z)`)

// runTool runs one of the shaper's read-only tools or its probe.
func (sh *shaping) runTool(ctx context.Context, c tools.Call) (tools.Output, error) {
	args := c.Args()
	tl := sh.agentTools(ctx, sh.mainTools())
	sh.noteReach(c.Name, args)
	if c.Name != ProbeTool {
		out, err := sh.runChecked(tl, c.Name, args)
		if err == nil && c.Name == tools.ReadFileTool {
			if sh.readTexts == nil {
				sh.readTexts = map[string]string{}
			}
			path, _ := args["path"].(string)
			sh.readTexts[cleanCitedPath(path)] = out.Text
		}
		return out, err
	}
	if capture, present := args["capture_output"]; present {
		enabled, ok := capture.(bool)
		if !ok {
			return tools.Output{Text: "error: capture_output must be a boolean"}, nil
		}
		if enabled {
			tl.Probe = func(command string, files any) (string, error) { return sh.probe(ctx, command, files, true) }
		}
	}
	sh.progress("kogen: probe: " + textOf(args["command"]))
	var out tools.Output
	_, err := sh.ev.ProbeText(nil, func() (string, error) {
		var err error
		out, err = tl.Run(c.Name, args)
		return out.Text, err
	})
	if err != nil {
		return out, err
	}
	summary := "tool error"
	if m := probeSummary.FindString(out.Text); m != "" {
		summary = strings.ReplaceAll(strings.TrimSpace(m), "\n", "; ")
	}
	sh.progress("kogen: probe result: " + summary)
	if sh.probeTexts == nil {
		sh.probeTexts = map[string]string{}
	}
	sh.probeTexts[textOf(args["command"])] = out.Text
	return out, nil
}

// agentTools are the tools a model may call in the checkout: names of them, the probe among
// them when listed.
func (sh *shaping) agentTools(ctx context.Context, names []string) *tools.Tools {
	return &tools.Tools{
		Root: sh.root, Session: sh.s, Repo: agent.Git(sh.repo), Enabled: names,
		Probe:         func(command string, files any) (string, error) { return sh.probe(ctx, command, files) },
		Documentation: tools.Documentation{UserAgent: documentationAgent(sh.client)},
	}
}

// runChecked runs one read-only tool call under the verified bundle's constraints when an
// evidence manifest is bound; without one it is the ordinary tool.
func (sh *shaping) runChecked(tl *tools.Tools, name string, args map[string]any) (tools.Output, error) {
	if sh.evidence != nil {
		return sh.evidence.run(tl, name, args)
	}
	return tl.Run(name, args)
}

// documentationAgent is the user-agent of documentation lookups: `kogen/<version>`, the
// version being the second word of the client's version line (as the providers name Kogen).
func documentationAgent(c *provider.Client) string {
	if c != nil {
		if f := strings.Fields(c.Version); len(f) > 1 {
			return "kogen/" + f[1]
		}
	}
	return "kogen/"
}

// probe is the probe tool: the command in a scratch copy of the working tree, five minutes at
// most; its result is the text the model reads.
func (sh *shaping) probe(ctx context.Context, command string, files any, capture ...bool) (string, error) {
	if sh.probed == nil {
		sh.probed = map[string]bool{}
	}
	sh.probed[command] = true
	p := verify.Probe{Root: sh.root, Command: command, Tools: sh.in.tools()}
	// Candidate artifacts precede explicit experiment overrides. Neither writes
	// production bytes; the verifier applies them only to its disposable copy.
	for _, path := range sortedKeys(sh.proposed) {
		p.Files = append(p.Files, verify.ProbeFile{Path: path, Content: sh.proposed[path]})
	}
	var problems []string
	switch list := files.(type) {
	case nil:
	case []any:
		for _, f := range list {
			m, _ := f.(map[string]any)
			path, pok := m["path"].(string)
			content, cok := m["content"].(string)
			if !pok || !cok {
				problems = append(problems, "every file needs a path and a content string")
				continue
			}
			p.Files = append(p.Files, verify.ProbeFile{Path: path, Content: content})
		}
	default:
		problems = append(problems, "every file needs a path and a content string")
	}
	if len(problems) > 0 {
		return (&verify.ProbeFileError{Problems: problems}).Error(), nil
	}
	r, err := p.Run(ctx, sh.s)
	if err != nil {
		var pe *verify.ProbeFileError
		if errors.As(err, &pe) {
			return pe.Error(), nil
		}
		return "", err
	}
	output := r.Output
	if len(capture) > 0 && capture[0] {
		if r.Status == 0 && !r.TimedOut {
			output, err = sh.captureProbeOutput(output)
			if err != nil {
				return "", err
			}
		} else {
			output = "No output captured: probe did not complete successfully.\n" + tools.Cut(output)
		}
	}
	return fmt.Sprintf("exit status: %d\ntimed_out: %t\nwall: %s s\n%s", r.Status, r.TimedOut, formatWall(r.Wall), output), nil
}

// formatWall is a wall time as Elixir prints a float: one decimal at least.
func formatWall(w float64) string {
	s := strconv.FormatFloat(w, 'f', -1, 64)
	if !strings.Contains(s, ".") {
		s += ".0"
	}
	return s
}

// ---- submissions ----

// submit takes the shaper's submission: questions, files that pass readiness, or a
// truthful protected-conflict report. Blocked is a report only; it never authorizes an edit
// or writes submission files. The text goes back to the shaper.
func (sh *shaping) submit(ctx context.Context, args map[string]any) (string, outcome, error) {
	t := sh.ev.Millis()
	defer func() { sh.ev.CheckSpan(t, sh.ev.Millis()) }()
	if text, checked, err := sh.precheck(args); err != nil || checked {
		return text, outcome{kind: outPrecheck}, err
	}
	checkStart := sh.ev.clock()
	sh.submissions++
	sh.packageKey, sh.unchangedOf, sh.unchanged = "", 0, false
	sh.priorRefusal, sh.lastCounted, sh.sameOf = sh.lastCounted, nil, 0
	sh.lastChecked, sh.contractRan, sh.referenceRefusal = nil, false, false
	text, out, err := sh.submitOne(ctx, args)
	if err == nil && len(sh.notes) > 0 && out.kind != outQuestions {
		text = "note:\n" + strings.Join(sh.notes, "\n") + "\n" + text
		sh.notes = nil
	}
	// Keep an unresolved completeness failure across unrelated invalid calls.
	// A package that actually supplies the declared files clears it.
	if sh.incomplete && len(sh.declaredGaps(sh.proposed)) == 0 {
		sh.incomplete = false
		sh.incompleteRefusal = nil
	}
	if err == nil && out.kind == outObservations {
		sh.unresolved = nil
	}
	if sh.lastCounted != nil {
		sh.timedAttempts = append(sh.timedAttempts, timedAttempt{
			attempt: sh.submissions, gate: sh.lastCounted.gate, model: sh.modelTime,
			check: sh.ev.clock().Sub(checkStart), remaining: sh.budgetValue() - sh.chargedTime(),
		})
	} else if err == nil && out.kind == outObservations {
		gate := "readiness"
		if sh.contractRan {
			gate = "contract"
		}
		charged := sh.chargedTime()
		sh.lastChecked = &timedAttempt{
			attempt: sh.submissions, gate: gate, model: sh.modelTime,
			check: sh.ev.clock().Sub(checkStart), remaining: sh.budgetValue() - charged, over: charged - sh.budgetValue(),
		}
	}
	return text, out, err
}

// budgetAttempts are the lines' attempts of the budget refusal: every refused submission, then the
// last submission when it was checked without a gate refusal.
func (sh *shaping) budgetAttempts() []timedAttempt {
	attempts := slices.Clone(sh.timedAttempts)
	if sh.lastChecked != nil {
		attempts = append(attempts, *sh.lastChecked)
	}
	return attempts
}

// shapeRefusal is one refused submission as submission_refused recorded it.
type shapeRefusal struct {
	attempt  int
	gate     string
	problems []string
}

// earliestLines are the lines that name the earliest unresolved refusal, nil unless there are at
// least two unresolved refusals and the earliest differs from the counted last one in its gate or problems.
func (sh *shaping) earliestLines() []string {
	if len(sh.unresolved) < 2 {
		return nil
	}
	// The last refusal is the one that counted: the first of the latest submission's refusals.
	first, last := sh.unresolved[0], sh.unresolved[len(sh.unresolved)-1]
	for i := len(sh.unresolved) - 1; i > 0 && sh.unresolved[i-1].attempt == last.attempt; i-- {
		last = sh.unresolved[i-1]
	}
	if first.gate == last.gate && slices.Equal(first.problems, last.problems) {
		return nil
	}
	return append([]string{fmt.Sprintf("earliest unresolved refusal (attempt %d, gate %s):", first.attempt, first.gate)}, first.problems...)
}

// mergedPackage is the key of the complete accumulated proposals: their paths and exact contents.
func (sh *shaping) mergedPackage() string {
	var b strings.Builder
	for _, p := range sortedKeys(sh.proposed) {
		fmt.Fprintf(&b, "%d:%s%d:%s", len(p), p, len(sh.proposed[p]), sh.proposed[p])
	}
	return ContentHash([]byte(b.String()))
}

// refused records one submission_refused event with its problem lines bounded. While a
// submission's independent gates are collected, it only holds the refusal for the combined one.
func (sh *shaping) refused(gate string, problems []string) {
	sh.refusedWithPath(gate, problems, "")
}

func (sh *shaping) refusedWithPath(gate string, problems []string, path string) {
	h := heldRefusal{gate: gate, problems: cutProblems(problems), path: path}
	if sh.batching {
		sh.batch = append(sh.batch, h)
		return
	}
	sh.recordRefusals([]heldRefusal{h})
}

// recordRefusals records the refusals of one submission, the first as the refusal that counts
// against the retry budget, together with the others as the budget's one refusal set.
func (sh *shaping) recordRefusals(held []heldRefusal) {
	first := held[0]
	sh.lastGate = first.gate
	sh.lastRefusal = first.problems
	refusal := shapeRefusal{attempt: sh.submissions, gate: first.gate, problems: first.problems}
	sh.unresolved = append(sh.unresolved, refusal)
	sh.lastCounted = &refusal
	event := map[string]any{"event": "submission_refused", "attempt": sh.submissions, "gate": first.gate, "problems": first.problems}
	if first.path != "" {
		event["path"] = first.path
	}
	if first.gate != "question_check" {
		if sh.retry.limit == 0 {
			sh.retry.limit = submissionRetryLimit()
		}
		set := make([]gateProblems, len(held))
		for i, h := range held {
			set[i] = gateProblems{gate: h.gate, problems: h.problems}
		}
		if sh.referenceRefusal && first.gate == contractGate {
			sh.retryStopped = sh.retry.refuseReference(set, sh.referenceSeen)
			sh.referenceStop = sh.referenceSeen && !expOn("SH-007")
			sh.referenceSeen = true
		} else {
			sh.retryStopped = sh.retry.refuseSet(set)
		}
		event["consecutive"] = sh.retry.consecutive
		event["total"] = sh.retry.total
	}
	sh.ev.Record(event)
	for _, h := range held[1:] {
		sh.refusedAlsoWithPath(h.gate, h.problems, h.path)
	}
}

// envelopeRule is the first problem line of a submission that is not exactly one of questions,
// files or a blocked report.
const envelopeRule = "submit takes exactly one of a non-empty questions list, a non-empty files list, or a blocked report"

// refusedIncomplete records a completeness refusal: the next submit call is pre-checked, and a
// refusal equal to the immediately preceding counted one says so.
func (sh *shaping) refusedIncomplete(gate string, problems []string) {
	sh.refused(gate, problems)
	if p := sh.priorRefusal; p != nil && p.gate == gate && slices.Equal(p.problems, sh.lastRefusal) {
		sh.sameOf = p.attempt
	}
	sh.incomplete = true
	sh.incompleteRefusal = sh.lastCounted
	sh.pending = sh.lastCounted
}

// invalidHead is the first line of a refusal's feedback, with the line that names an unchanged
// completeness refusal.
func (sh *shaping) invalidHead() string {
	if sh.sameOf > 0 {
		return fmt.Sprintf("invalid submission:\nThis is the same refusal as attempt %d; these items are unchanged:\n", sh.sameOf)
	}
	return "invalid submission:\n"
}

// declaredGaps are the declared files that are neither in proposed nor regular files of the
// checkout, as the lines that name them; nil when none is missing.
func (sh *shaping) declaredGaps(proposed map[string]string) []string {
	absent := func(p string) bool {
		if _, ok := proposed[p]; ok {
			return false
		}
		fi, err := os.Stat(filepath.Join(sh.root, p))
		return err != nil || !fi.Mode().IsRegular()
	}
	if absent(project.IntentMDPath(sh.slug)) {
		return []string{"intent.md does not exist"}
	}
	intent, err := project.ReadIntent(sh.root, sh.slug, overlayOf(proposed))
	if err != nil {
		return nil
	}
	var gaps []string
	feature := project.FeaturePath(sh.slug)
	if absent(feature) {
		gaps = append(gaps, "acceptance.feature does not exist")
	}
	seen := map[string]bool{feature: true}
	for _, p := range intent.Acceptance {
		if !seen[p] && absent(p) {
			gaps = append(gaps, "acceptance: "+p+" does not exist")
		}
		seen[p] = true
	}
	if m := intent.Model; m != nil && !m.None && absent(m.Path) {
		gaps = append(gaps, "model: "+m.Path+" does not exist")
	}
	return gaps
}

// precheck consumes the pending pre-check of the previous completeness refusal. When the call
// still leaves the refused gaps, it is no submission: Shape records the gaps and answers with
// them. The well-formed files of such a call join the proposals.
func (sh *shaping) precheck(args map[string]any) (string, bool, error) {
	pc := sh.pending
	if pc == nil {
		return "", false, nil
	}
	sh.pending = nil
	sub, problems, err := sh.validate(args)
	if err != nil {
		return "", false, err
	}
	var gaps []string
	files := false
	switch {
	case problems != nil:
		if problems[0] == envelopeRule {
			gaps = problems
		}
	case sub.files != nil:
		merged := maps.Clone(sh.proposed)
		for _, f := range sub.files {
			merged[f.path] = f.content
		}
		if gaps = sh.declaredGaps(merged); len(gaps) > 0 {
			files = true
			sh.proposed = merged
			if err := sh.keepProposals(); err != nil {
				return "", false, err
			}
		}
	}
	if len(gaps) == 0 {
		return "", false, nil
	}
	sh.ev.Record(map[string]any{"event": "submission_precheck", "owner": "shape", "attempt": pc.attempt, "gaps": gaps})
	first := "not submitted: the package still has these gaps, and this call was not counted as a submission attempt:"
	if slices.Equal(gaps, pc.problems) {
		first = fmt.Sprintf("not submitted: this is the same refusal as attempt %d; these items are unchanged, and this call was not counted as a submission attempt:", pc.attempt)
	}
	last := "No proposals from this call were retained; earlier proposals are unchanged. The next submission counts as an attempt."
	if files {
		last = "The files of this call were retained with your earlier proposals. Add what is missing with propose_files; the next submission counts as an attempt."
	}
	return first + "\n" + strings.Join(gaps, "\n") + "\n" + last, true, nil
}

func (sh *shaping) submitOne(ctx context.Context, args map[string]any) (string, outcome, error) {
	sub, problems, err := sh.validate(args)
	if err != nil {
		return "", outcome{}, err
	}
	if problems != nil {
		if problems[0] == envelopeRule {
			sh.refusedIncomplete("validation", problems)
		} else {
			sh.refused("validation", problems)
		}
		return sh.invalidHead() + strings.Join(problems, "\n") +
				"\nNo proposals from this submission were retained; earlier proposals are unchanged.",
			outcome{kind: outInvalid, problems: problems}, nil
	}
	sh.heldRecord = nil
	if !sub.blocked {
		// A files submission's decision record refusal is held and reported with the refusals of
		// the gates that check the package; any other submission is refused at once.
		hold := sub.files != nil
		if hold {
			sh.startBatch()
		}
		text, out, refused, err := sh.decisionRecordGate(sub.decisions)
		if hold {
			if refused && len(sh.batch) > 0 {
				h := sh.batch[0]
				h.text = text
				sh.heldRecord = &h
				refused = false
			}
			sh.batching, sh.batch = false, nil
		}
		if err != nil {
			return "", outcome{}, err
		}
		if refused {
			return text, out, nil
		}
	}
	switch {
	case sub.questions != nil:
		text, refused, err := sh.questionGate(ctx, sub.questions)
		if err != nil {
			return "", outcome{}, err
		}
		if refused != nil {
			sh.refusedQuestionSets++
			if sh.refusedQuestionSets >= questionRefusalLimit() {
				if expOn("SH-019") {
					return "Questions were refused " + fmt.Sprint(sh.refusedQuestionSets) + " times. Do not ask again: decide every question yourself from the request and repository, record each as an assumption (a sourced decision with its uncertainty), and submit the Intent files.\n" + text,
						outcome{kind: outQuestionRefused, problems: refused}, nil
				}
				e := sys.Fail("shape", "question_refusals", fmt.Sprintf("shaping stopped after %d refused question sets; decide technical questions from the request and repository", questionRefusalLimit()), 1)
				e.Lines = append(slices.Clone(refused), sh.refusalCountsLines()...)
				return "", outcome{}, e
			}
			return text, outcome{kind: outQuestionRefused, problems: refused}, nil
		}
		return "accepted", outcome{kind: outQuestions, questions: sub.questions}, nil
	case sub.blocked:
		if expOn("SH-022") && !sh.blockedRefused {
			sh.blockedRefused = true
			msg := "blocked refused: rework the acceptance so that no protected path is edited, then submit the Intent files. Report blocked again only if a protected edit is still unavoidable."
			return msg, outcome{kind: outQuestionRefused, problems: []string{msg}}, nil
		}
		return "blocked: required protected edits reported", outcome{kind: outBlocked, paths: sub.paths, reason: sub.reason}, nil
	}

	if problems := sh.publicationProblems(sub.files); len(problems) > 0 {
		sh.refused("publication", problems)
		text, out := sh.reportHeldRecord("invalid submission:\n"+strings.Join(problems, "\n")+
			"\nNo proposals from this submission were retained; earlier proposals are unchanged.",
			outcome{kind: outInvalid, problems: problems})
		return text, out, nil
	}
	text, out, err := sh.acceptFiles(ctx, sub.files)
	if err == nil {
		text, out = sh.reportHeldRecord(text, out)
	}
	if err == nil && out.kind == outReady {
		if werr := os.WriteFile(filepath.Join(sh.ev.Dir, unresolvedFile), []byte("[]"), 0o600); werr != nil {
			return "", outcome{}, werr
		}
		if werr := sh.writeInventedDropped(); werr != nil {
			return "", outcome{}, werr
		}
	}
	if err == nil && out.kind == outInvalid && sh.packageKey != "" {
		if sh.unchangedOf > 0 {
			sh.unchanged = true
			text += fmt.Sprintf("\nUnchanged: this package is identical to the one refused at attempt %d; repair it before submitting again.", sh.unchangedOf)
		} else {
			if sh.refusedPackages == nil {
				sh.refusedPackages = map[string]int{}
			}
			sh.refusedPackages[sh.packageKey] = sh.submissions
		}
	}
	return text, out, err
}

// acceptFiles merges a submission's files into the accumulated proposals and checks the
// complete candidate.
func (sh *shaping) acceptFiles(ctx context.Context, submitted []proposedFile) (string, outcome, error) {
	for _, f := range submitted {
		sh.proposed[f.path] = f.content
	}
	p := project.IntentMDPath(sh.slug)
	if draft, ok := sh.proposed[p]; ok {
		sh.proposed[p] = repairCarriedDecisionDraft(sh.normalizeDecisionRounds(draft), sh.ledger.standing())
	}
	if err := sh.keepProposals(); err != nil {
		return "", outcome{}, err
	}
	sh.packageKey = sh.mergedPackage()
	sh.unchangedOf = sh.refusedPackages[sh.packageKey]
	files := sortedKeys(sh.proposed)
	if _, ok := sh.proposed[project.IntentMDPath(sh.slug)]; ok {
		if intent, err := project.ReadIntent(sh.root, sh.slug, sh.overlay()); err == nil {
			for _, p := range intent.StepFiles() {
				if !slices.Contains(sh.declaredSteps, p) {
					sh.declaredSteps = append(sh.declaredSteps, p)
				}
			}
		}
	}
	intent, _, err := project.CheckIntent(sh.root, sh.slug, sh.overlay())
	if err != nil && (expOn("SH-036") || titleOnlyLint(err) || sh.retry.total >= 2*submissionRetryLimit()-1 ||
		(sh.retry.gate == "intent" && sh.priorInvalid >= submissionRetryLimit()-1) || submissionRetryLimit() == 1) {
		if e, ok := sys.AsError(err); ok && e.Reason == "lint" && slices.ContainsFunc(e.Lines, func(line string) bool { return strings.HasPrefix(line, "title:") }) {
			p := project.IntentMDPath(sh.slug)
			before := sh.proposed[p]
			if first, rest, found := strings.Cut(before, "\n"); strings.HasPrefix(first, "# ") {
				original := strings.TrimPrefix(first, "# ")
				if titleLength(strings.TrimSpace(original)) > 50 {
					short := shortenTitle(original)
					sh.proposed[p] = "# " + short
					if found {
						sh.proposed[p] += "\n" + rest
					}
					if err := sh.keepProposals(); err != nil {
						return "", outcome{}, err
					}
					sh.ev.Record(map[string]any{"event": "title_shortened", "original": original, "title": short})
					sh.bareProgress("kogen: shortened the title to 50 characters: " + short)
					sh.notes = append(sh.notes, "the title was shortened to 50 characters: "+short+"; keep this title in later submissions")
					intent, _, err = project.CheckIntent(sh.root, sh.slug, sh.overlay())
				}
			}
		}
	}
	if err != nil {
		e, ok := sys.AsError(err)
		if !ok {
			return "", outcome{}, err
		}
		lines := e.Lines
		gaps := sh.declaredGaps(sh.proposed)
		if len(gaps) > 0 && slices.Equal(lines, []string{"acceptance.feature does not exist"}) {
			lines = gaps
		}
		if len(gaps) > 0 {
			sh.refusedIncomplete("intent", lines)
		} else {
			sh.refused("intent", lines)
		}
		return sh.invalidHead() + strings.Join(lines, "\n") +
				"\nEarlier well-formed proposals are retained; submit only corrections.",
			outcome{kind: outInvalid, problems: lines}, nil
	}
	var ownership []string
	stepsDir := ""
	if sh.cfg.Acceptance != nil {
		stepsDir = sh.cfg.Acceptance.StepsDir
	}
	for _, p := range intent.StepFiles() {
		if !scopedStepPath(stepsDir, sh.slug, p) {
			ownership = append(ownership, p+": use "+stepsDir+"/"+sh.slug+"__<suffix>.js with a nonempty suffix; put helper files in "+stepsDir+"/"+sh.slug+"__<suffix>/ (for example "+stepsDir+"/"+sh.slug+"__driver/main.go), list them under Acceptance and submit their contents")
		} else if _, ok := sh.proposed[p]; !ok {
			ownership = append(ownership, p+": submit this Intent's own step artifact; do not adopt existing step files")
		}
		others, _ := filepath.Glob(filepath.Join(sh.root, ".kogen/intents/*/intent.md"))
		for _, op := range others {
			otherSlug := filepath.Base(filepath.Dir(op))
			if otherSlug == sh.slug {
				continue
			}
			other, err := project.LoadIntent(sh.root, otherSlug)
			if err == nil && slices.Contains(other.StepFiles(), p) {
				ownership = append(ownership, fmt.Sprintf("%s belongs to Intent %s; %s must use its own step file", p, otherSlug, sh.slug))
			}
		}
	}
	if len(ownership) > 0 {
		sh.refused("step_ownership", ownership)
		return "invalid submission:\n" + strings.Join(ownership, "\n"), outcome{kind: outInvalid, problems: ownership}, nil
	}
	if problems := sh.retainedProblems(intent, files); len(problems) > 0 {
		sh.refused("retained", problems)
		return strings.Join(problems, "\n"), outcome{kind: outInvalid, problems: problems}, nil
	}
	return sh.checkSubmission(ctx, files)
}

// retainedProblems rejects a candidate that abandons a proposed artifact: a proposed
// JavaScript step once declared, or the proposed model, must stay declared.
func (sh *shaping) retainedProblems(intent *project.Intent, files []string) []string {
	steps := intent.StepFiles()
	model := ""
	if intent.Model != nil && !intent.Model.None {
		model = intent.Model.Path
	}
	var abandoned []string
	for _, p := range files {
		if (slices.Contains(sh.declaredSteps, p) && filepath.Ext(p) == ".js" && !slices.Contains(steps, p)) ||
			(p == project.ModelPath(sh.slug) && p != model) {
			abandoned = append(abandoned, p)
		}
	}
	if len(abandoned) == 0 {
		return nil
	}
	return []string{"proposed artifacts must remain declared: " + strings.Join(abandoned, ", ") + ". Omission cannot delete proposals; include them or preserve and park the partial package and its owned new step files, then remove its empty Intent directory and use normal shaping again (same slug or a new one)."}
}

// checkSubmission writes the accumulated package, formats it with the project's fixers and
// checks readiness; problems go back to the shaper, accounted red comes back as observations
// to acknowledge.
func (sh *shaping) checkSubmission(ctx context.Context, files []string) (string, outcome, error) {
	if err := sh.writeAttempt(files); err != nil {
		return "", outcome{}, err
	}
	if err := sh.fixAttempt(ctx, files); err != nil {
		return "", outcome{}, err
	}
	var problems []string
	if !expOn("SH-040") {
		var err error
		if problems, err = boundaryProblemsAt(sh.root, sh.slug, sh.request); err != nil {
			return "", outcome{}, err
		}
		if expOn("SH-041") && len(problems) > 0 {
			if problems, err = sh.softenBoundary(problems); err != nil {
				return "", outcome{}, err
			}
		}
	}
	if len(problems) > 0 {
		sh.contractLines = problems
		sh.refused(contractGate, problems)
		return "invalid submission:\n" + strings.Join(problems, "\n"), outcome{kind: outInvalid, problems: problems}, nil
	}
	if lines := sh.submissionControlsRunCap(); len(lines) > 0 {
		confirmed := contractConfirmed{wrong: lines, wrongHeadline: wrongHeadline(countProblemLines(lines), sh.slug, int(controlsTimeCap/time.Second))}
		sh.contractLines = lines
		sh.refused(contractGate, lines)
		return contractFeedback(confirmed), outcome{kind: outInvalid, problems: lines}, nil
	}
	hash, err := sh.packageHash()
	if err != nil {
		return "", outcome{}, err
	}
	cheap, err := sh.cheapGates(ctx, files, hash)
	if err != nil || cheap.done {
		return cheap.text, cheap.out, err
	}
	defer cheap.readiness.stop()
	evidenceHash := cheap.evidenceHash
	if hash, err = sh.packageHash(); err != nil {
		return "", outcome{}, err
	}
	sh.progress("kogen: checking readiness")
	if len(cheap.held) > 0 {
		// Readiness does not depend on the cheap gates: a refusal of it is reported with theirs.
		// Any other result is not acknowledged and leaves the cheap refusals alone. A package the
		// contract review already refused was ready, so it is not checked again.
		if !slices.ContainsFunc(cheap.held, func(h heldRefusal) bool { return h.gate == contractGate }) {
			ready, path, toolchain := sh.ready, sh.lastObservationsPath, sh.readyToolchain
			cert, err := sh.joinReadiness(ctx, files, cheap.readiness, hash)
			sh.applyCertification(cert)
			sh.ready, sh.lastObservationsPath, sh.readyToolchain, sh.lastFresh, sh.lastObservations = ready, path, toolchain, false, ""
			if gate, problems, text, ok := readinessRefusal(err); ok {
				cheap.held = append(cheap.held, heldRefusal{gate: gate, problems: cutProblems(problems), text: text})
			}
		}
		text, out, _ := sh.settleHeld(cheap.held)
		return text, out, nil
	}
	cert, err := sh.joinReadiness(ctx, files, cheap.readiness, hash)
	sh.applyCertification(cert)
	text, result := cert.text, cert.out
	if gate, problems, refusal, ok := readinessRefusal(err); ok {
		sh.refused(gate, problems)
		return refusal, outcome{kind: outInvalid, problems: problems}, nil
	}
	if err != nil {
		return "", outcome{}, err
	}
	if sh.lastFresh && !sh.contractChecked[hash] {
		beforeContract := sh.ready
		sh.contractRan = true
		var confirmed contractConfirmed
		var contractNotes []string
		if err := sh.ev.Timed("contract", func() (err error) {
			if expOn("SH-071") {
				return nil
			}
			if confirmed, err = sh.contractCheck(ctx, hash, sh.lastObservations); err != nil {
				return err
			}
			contractNotes = confirmed.notes
			if confirmed.empty() {
				confirmed, err = sh.wrongImplementationCheck(ctx, hash)
			} else {
				confirmed, err = sh.withControlsProblems(confirmed)
			}
			return err
		}); err != nil {
			return "", outcome{}, err
		}
		if expOn("SH-072") && !confirmed.empty() {
			contractNotes = append(contractNotes, confirmed.all()...)
			confirmed = contractConfirmed{}
		}
		if err := sh.contractNotesToIntent(contractNotes); err != nil {
			return "", outcome{}, err
		}
		if !confirmed.empty() {
			lines := confirmed.all()
			// The refused candidate supplies no readiness evidence and is never acknowledged.
			sh.ready = nil
			confirmed.path = sh.lastObservationsPath
			sh.contractRefused[hash] = confirmed
			sh.contractLines = lines
			sh.referenceRefusal = len(confirmed.reference) > 0
			sh.refusedWithPath(contractGate, lines, confirmed.path)
			return contractFeedback(confirmed), outcome{kind: outInvalid, problems: lines}, nil
		}
		sh.contractChecked[hash] = true
		if sh.ready != beforeContract {
			if sh.ready.Failures() {
				reference := filepath.Join(sh.root, sh.lastObservationsPath)
				text, result = verify.Acknowledgment(sh.slug, sh.ready, reference), outcome{kind: outObservations}
			} else {
				return "accepted: the Intent is ready", outcome{kind: outReady}, nil
			}
		}
	}
	if result.kind == outObservations && sh.contractChecked[hash] {
		sh.readinessReview = &readinessReview{ready: sh.ready, packageHash: hash, evidenceHash: evidenceHash}
	}
	return text, result, nil
}

// readinessRefusal is the gate, problem lines and feedback text of the refusal a readiness error
// stands for; ok is false for no error and for a failure that is not a refusal.
func readinessRefusal(err error) (gate string, problems []string, text string, ok bool) {
	var unwritten *unwrittenTestsError
	if errors.As(err, &unwritten) {
		return "unwritten_tests", unwritten.items, unwritten.text(), true
	}
	var observer *runnerObserverError
	if errors.As(err, &observer) {
		return "runner_observer", observer.items, observer.text(), true
	}
	var preparation *preparationError
	if errors.As(err, &preparation) {
		return "preparation", preparation.items, preparation.text(), true
	}
	var unpassable *unpassableError
	if errors.As(err, &unpassable) {
		return "unpassable_step", unpassable.items, unpassable.text(), true
	}
	if e, isSys := sys.AsError(err); isSys && (e.Reason == "not_ready" || e.Reason == "parse" || e.Reason == "lint") {
		// Not-ready problems as they are; a lint or parse error with its own first line.
		problems = e.Lines
		if e.Reason != "not_ready" {
			problems = append([]string{e.Error()}, e.Lines...)
		}
		return "readiness", problems, "not ready:\n" + strings.Join(problems, "\n"), true
	}
	return "", nil, "", false
}

// cheapResult is what the independent gates that run on every submission leave: the held
// refusals, the reused acceptance (done), or the evidence the readiness review is keyed by.
type cheapResult struct {
	text         string
	out          outcome
	done         bool
	held         []heldRefusal // the cheap gates' refusals, not yet recorded
	evidenceHash string
	readiness    *readinessRun // the readiness observation that ran with them; nil when none did
}

// cheapGates runs every gate that needs no other to pass first: the contract refusal an
// identical package already got, the review scope, the carried decisions, the decision evidence,
// the step self-check, the static checks and the decision, literal and example checks. All of them
// run on every submission and their refusals come back as one, with the readiness refusal when it
// refuses too. The contract review is expensive and follows only when none refused.
func (sh *shaping) cheapGates(ctx context.Context, files []string, hash string) (res cheapResult, err error) {
	sh.startBatch()
	defer func() { sh.batching, sh.batch = false, nil }()
	if text, _, refused := sh.contractRefusal(hash); refused {
		sh.holdText(text)
	}
	if text, _, refused := sh.scopeRefusal(); refused {
		sh.holdText(text)
	}
	written, err := os.ReadFile(filepath.Join(sh.root, project.IntentMDPath(sh.slug)))
	if err != nil {
		return cheapResult{}, err
	}
	if text, _, refused := sh.carriedDecisionsGate(string(written)); refused {
		sh.holdText(text)
	}
	if text, _, refused, err := sh.evidenceGate(string(written)); err != nil {
		return cheapResult{}, err
	} else if refused {
		sh.holdText(text)
	}
	evidence, err := sh.decisionEvidence(string(written))
	if err != nil {
		return cheapResult{}, err
	}
	evidenceHash := ContentHash([]byte(evidence))
	if review := sh.readinessReview; review != nil && review.ready == sh.ready && len(sh.batch) == 0 && sh.heldRecord == nil &&
		review.packageHash == hash && review.evidenceHash == evidenceHash && sh.rd.Current(sh.s, sh.slug, sh.ready) {
		event := map[string]any{"event": "readiness_review_reused", "package": hash}
		if sh.lastObservationsPath != "" {
			event["path"] = sh.lastObservationsPath
		}
		sh.ev.Record(event)
		return cheapResult{text: "accepted: unchanged checked observations acknowledged", out: outcome{kind: outReady}, done: true}, nil
	}
	sh.readinessReview = nil
	// Readiness observes its own working copy, so it runs together with the other checks. A
	// package the contract review already refused was ready and is not observed again.
	var run *readinessRun
	if !slices.ContainsFunc(sh.batch, func(h heldRefusal) bool { return h.gate == contractGate }) {
		run = sh.startReadiness(ctx, files, hash)
	}
	defer func() {
		if err != nil {
			run.stop()
		}
	}()
	staticBefore, modelBefore, lastStatic := sh.phaseIntervals("static"), sh.phaseIntervals("model_checks"), sh.staticLast
	if err = sh.postSubmitChecks(ctx, string(written), evidence, hash); err != nil {
		return cheapResult{}, err
	}
	if run != nil {
		// A static result reused without running ran no process beside the observation.
		staticRan := sh.staticLast != lastStatic && sh.staticLast != nil && sh.staticLast.executed
		run.overlapped = (staticRan && sh.overlapSince(run, "static", staticBefore)) || sh.overlapSince(run, "model_checks", modelBefore)
	}
	var ask interface{ question() map[string]any }
	if sh.guaranteeAsk != nil {
		ask = sh.guaranteeAsk
	} else if sh.ownerAsk != nil {
		ask = sh.ownerAsk
	}
	if ask != nil && expOn("SH-023") && sh.ledger != nil {
		// Record the request's own guarantee as an assumption Decision and continue.
		text := "The request's own guarantee stands where the draft conflicts with it or the owner's choice is open: follow the request's wording."
		switch a := ask.(type) {
		case *guaranteeConflict:
			text = fmt.Sprintf("The request's own guarantee %q holds after a crash during an unconfirmed delivery.", a.requestValue)
		case *ownerChoice:
			if a.quote != "" {
				text = fmt.Sprintf("The request's own wording (%q) is followed where the choice is left open.", a.quote)
			}
		}
		sh.guaranteeAsk, sh.ownerAsk = nil, nil
		have := false
		for _, d := range sh.ledger.standing() {
			have = have || d.Decision == text
		}
		if !have {
			sh.ledger.Decisions = append(sh.ledger.Decisions, recordedDecision{
				ID: fmt.Sprintf("D%d", len(sh.ledger.Decisions)+1), Round: sh.round, Decision: text,
				Constraints: []string{}, Evidence: []receipt{},
				Uncertainty: "assumed from the request; the caller was not asked",
			})
			if err := sh.ledger.save(sh.stateDir); err != nil {
				return cheapResult{}, err
			}
			sh.ev.Record(map[string]any{"event": "ask_recorded_as_assumption", "decision": text})
		}
		if text, _, refused := sh.carriedDecisionsGate(string(written)); refused {
			sh.holdText(text)
		}
		ask = nil
	}
	if ask != nil {
		// The same guarantee conflict, reported again, or a choice the request reserves for the
		// owner: the caller decides, not another rewrite.
		sh.collectBatch()
		run.stop()
		if err := sh.leaveDraftProposed(); err != nil {
			return cheapResult{}, err
		}
		return cheapResult{text: "accepted: the question is put to the caller", out: outcome{kind: outQuestions, questions: []map[string]any{ask.question()}}, done: true}, nil
	}
	if held := sh.collectBatch(); len(held) > 0 {
		return cheapResult{held: held, readiness: run}, nil
	}
	if len(sh.pendingMarks) > 0 {
		// The marks may change the package after the observation started: it is discarded and
		// readiness runs again on the marked package.
		run.stop()
		run = nil
	}
	if err = sh.applyAssumptionMarks(); err != nil {
		return cheapResult{}, err
	}
	return cheapResult{evidenceHash: evidenceHash, readiness: run}, nil
}

// leaveDraftProposed puts the project files this run wrote back as they were: the draft is not
// published while the caller's question is open. The draft stays complete under the shaping
// folder's proposed directory, with the request in state.json.
func (sh *shaping) leaveDraftProposed() error {
	if err := sh.keepProposals(); err != nil {
		return err
	}
	paths := sortedKeys(sh.originals)
	for _, p := range paths {
		o, file := sh.originals[p], filepath.Join(sh.root, p)
		if o.absent {
			if err := os.RemoveAll(file); err != nil {
				return err
			}
		} else if err := os.WriteFile(file, o.content, 0o666); err != nil {
			return err
		}
	}
	for _, p := range paths {
		// Directories this run created go with their files; os.Remove leaves any that is not empty.
		for dir := filepath.Dir(filepath.Join(sh.root, p)); dir != sh.root && strings.HasPrefix(dir, sh.root); dir = filepath.Dir(dir) {
			if os.Remove(dir) != nil {
				break
			}
		}
	}
	sh.s.Puts(fmt.Sprintf("kogen: the draft is kept under %s: %s", proposedDir(sh.slug), strings.Join(sortedKeys(sh.proposed), ", ")))
	return nil
}

// unwrittenTestsError is the refusal of a candidate whose acceptance runs named tests that did
// not run on the unchanged tree: the Build would have to invent them.
type unwrittenTestsError struct {
	scenarios int
	items     []string
}

func (e *unwrittenTestsError) Error() string { return strings.SplitN(e.text(), "\n", 2)[0] }

func (e *unwrittenTestsError) text() string {
	return fmt.Sprintf("Acceptance depends on tests the Build would have to invent: %d scenario(s) run named tests that do not exist before the Build; nothing was published. "+
		"Acceptance must observe behaviour that any correct implementation produces (run the program, call the code or inspect its output), "+
		"not test names or files the Build has to write. Rewrite these steps; resubmitting them unchanged is refused again.", e.scenarios) +
		"\n" + strings.Join(e.items, "\n")
}

// unwrittenTestsGate refuses a ready result in which a failed scenario's named-test analysis
// reports a required test as not run.
func unwrittenTestsGate(ready *verify.Ready) error {
	e := &unwrittenTestsError{}
	for _, sc := range ready.Scenarios {
		if sc.Status != "failed" || len(sc.Unwritten) == 0 {
			continue
		}
		e.scenarios++
		for _, l := range sc.Unwritten {
			e.items = append(e.items, fmt.Sprintf("- %s (line %d): %s", sc.Name, sc.Line, l))
		}
	}
	if e.scenarios == 0 {
		return nil
	}
	return e
}

// runnerObserverError is the refusal of a candidate with a step that rejects the real output of
// the test runner it observes: it fails although the run passed, or gives an anchored regular
// expression as a name filter the runner matched literally.
type runnerObserverError struct {
	scenarios int
	items     []string
}

func (e *runnerObserverError) Error() string { return strings.SplitN(e.text(), "\n", 2)[0] }

func (e *runnerObserverError) text() string {
	return fmt.Sprintf("Acceptance rejects the test runner's real output: %d scenario(s) fail although the test runner reported a passing run, or pass an anchored regular expression as a name filter the runner matches literally; nothing was published. "+
		"A step that observes a test runner must accept the summary the runner really prints on the unchanged tree "+
		"and give a literal name filter only the plain test name. Rewrite these steps; resubmitting them unchanged is refused again.", e.scenarios) +
		"\n" + strings.Join(e.items, "\n")
}

// readinessGate judges the complete checked result of a candidate: the unwritten-tests refusal
// wins, and the runner-observer refusal is judged only when no scenario has an unwritten test.
// Shape adds the unpassable-step check after both (unpassableGate).
func readinessGate(ready *verify.Ready) error {
	if err := unwrittenTestsGate(ready); err != nil {
		return err
	}
	return runnerObserverGate(ready)
}

// runnerObserverGate refuses a ready result in which a failed scenario's runner-observer
// analysis has a result.
func runnerObserverGate(ready *verify.Ready) error {
	e := &runnerObserverError{}
	for _, sc := range ready.Scenarios {
		if sc.Status != "failed" || sc.RunnerObserver == "" {
			continue
		}
		e.scenarios++
		item := fmt.Sprintf("- %s (line %d): %s", sc.Name, sc.Line, sc.RunnerObserver)
		if strings.HasPrefix(sc.RunnerObserver, runnerObserverPassingRun) {
			if line := stepMessageLine(sc.Detail); line != "" {
				item += "; step message: " + line
			}
		}
		e.items = append(e.items, item)
	}
	if e.scenarios == 0 {
		return nil
	}
	return e
}

// runnerObserverPassingRun starts the runner-observer text of a step that failed although the
// test runner reported a passing run.
const runnerObserverPassingRun = "the step failed although the test runner reported a passing run"

// stepMessageLimit is the most runes of a step message line a runner-observer item shows.
const stepMessageLimit = 200

// stepMessageLine is the first non-blank line of the detail, trimmed and cut at
// stepMessageLimit runes; it is empty when the detail is nil or has no non-blank line.
func stepMessageLine(detail *string) string {
	if detail == nil {
		return ""
	}
	for _, line := range strings.Split(*detail, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if r := []rune(line); len(r) > stepMessageLimit {
			line = string(r[:stepMessageLimit])
		}
		return line
	}
	return ""
}

// writeAttempt remembers what the files held and writes the accumulated proposals.
func (sh *shaping) writeAttempt(files []string) error {
	for _, p := range files {
		if _, ok := sh.originals[p]; ok {
			continue
		}
		old, err := os.ReadFile(filepath.Join(sh.root, p))
		sh.originals[p] = original{content: old, absent: err != nil}
	}
	for _, p := range files {
		path := filepath.Join(sh.root, p)
		if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(sh.proposed[p]), 0o666); err != nil {
			return err
		}
	}
	return nil
}

// fixAttempt formats the attempt's files with the project's fixers, so the card, the
// approval hash and the Build's unchanged-tree checks see them formatted (SHP-4). What the
// fixers change anywhere else is undone.
func (sh *shaping) fixAttempt(ctx context.Context, paths []string) error {
	if len(sh.cfg.Fix) == 0 {
		return nil
	}
	changed, err := sh.repo.ChangedPaths()
	if err != nil {
		return err
	}
	type snapshot struct {
		text string
		ok   bool
	}
	before := map[string]snapshot{}
	for _, p := range changed {
		b, err := os.ReadFile(filepath.Join(sh.root, p))
		before[p] = snapshot{string(b), err == nil}
	}
	for i, cmd := range sh.cfg.Fix {
		sh.progress(fmt.Sprintf("kogen: running fix-%d: %s", i+1, cmd))
		if _, err := sh.s.Run(cmd, sh.root, sys.Options{KillGroupOnExit: true}); err != nil {
			return err
		}
	}
	after, err := sh.repo.ChangedPaths()
	if err != nil {
		return err
	}
	for _, p := range after {
		if slices.Contains(paths, p) {
			continue
		}
		file := filepath.Join(sh.root, p)
		switch b, known := before[p]; {
		case known && b.ok:
			if cur, err := os.ReadFile(file); err != nil || string(cur) != b.text {
				if err := os.WriteFile(file, []byte(b.text), 0o666); err != nil {
					return err
				}
			}
		case known:
			os.RemoveAll(file)
		default:
			if blob, ok := sh.repo.Show("HEAD", p); ok {
				if err := sh.revertToHead(p, blob); err != nil {
					return err
				}
			} else {
				os.RemoveAll(file)
			}
		}
	}
	return nil
}

// revertToHead puts a tracked path back to its HEAD blob, HEAD mode and unstaged state
// without a command the Git guard refuses: it writes the blob itself and re-indexes the
// same blob with update-index.
func (sh *shaping) revertToHead(p, blob string) error {
	out, err := sh.repo.OK("ls-tree", "-z", "HEAD", "--", p)
	if err != nil {
		return err
	}
	meta, path, ok := strings.Cut(strings.TrimRight(out, "\x00"), "\t")
	fields := strings.Split(meta, " ")
	if !ok || path != p || len(fields) != 3 {
		return fmt.Errorf("git ls-tree: unexpected entry %q for %s", out, p)
	}
	mode, object := fields[0], fields[2]
	file := filepath.Join(sh.root, p)
	if err := os.RemoveAll(file); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o777); err != nil {
		return err
	}
	switch mode {
	case "120000":
		err = os.Symlink(blob, file)
	case "100755":
		err = os.WriteFile(file, []byte(blob), 0o755)
	default:
		err = os.WriteFile(file, []byte(blob), 0o666)
	}
	if err != nil {
		return err
	}
	_, err = sh.repo.OK("update-index", "--add", "--cacheinfo", mode+","+object+","+p)
	return err
}

// ---- validation of a submission (SHP-4) ----

type submission struct {
	questions []map[string]any
	decisions []sourcedDecision
	files     []proposedFile
	blocked   bool
	paths     []string
	reason    string
}

type proposedFile struct{ path, content string }

func isText(v any) bool {
	s, ok := v.(string)
	return ok && strings.TrimSpace(s) != ""
}

// validate checks the submission's envelope: exactly one of questions, files or blocked, and
// the decisions beside questions or files. The problems are nil for a valid one.
func (sh *shaping) validate(args map[string]any) (submission, []string, error) {
	sub, problems, err := sh.validateEnvelope(args)
	if err != nil || (problems != nil && problems[0] == envelopeRule) {
		return sub, problems, err
	}
	list, present, ok := decisionsOf(args)
	switch {
	case !present:
		return sub, problems, nil
	case hasBlocked(args):
		problems = append(problems, decisionsWithBlocked)
	case !ok:
		problems = append(problems, decisionsMalformed)
	case problems == nil:
		sub.decisions = list
	}
	if problems != nil {
		sub = submission{}
	}
	return sub, problems, nil
}

func hasBlocked(args map[string]any) bool {
	_, has := args["blocked"]
	return has
}

func (sh *shaping) validateEnvelope(args map[string]any) (submission, []string, error) {
	_, hasQ := args["questions"]
	_, hasF := args["files"]
	blocked, hasB := args["blocked"]
	qs, _ := args["questions"].([]any)
	fs, _ := args["files"].([]any)
	switch {
	case hasB && !hasQ && !hasF:
		return sh.validateBlocked(blocked)
	case len(qs) > 0 && !hasF && !hasB:
		return validateQuestions(args, qs)
	case len(fs) > 0 && !hasQ && !hasB:
		return sh.validateFiles(fs)
	}
	return submission{}, []string{envelopeRule, "received: " + receivedShape(args)}, nil
}

// receivedShape names what the arguments hold under questions, files and blocked.
func receivedShape(args map[string]any) string {
	var parts []string
	for _, key := range []string{"questions", "files", "blocked"} {
		v, ok := args[key]
		if !ok {
			continue
		}
		kind := "object"
		switch v := v.(type) {
		case []any:
			kind = fmt.Sprintf("list of %d", len(v))
		case string:
			kind = "text"
		case bool:
			kind = "boolean"
		case nil:
			kind = "null"
		case map[string]any:
		default:
			kind = "number"
		}
		parts = append(parts, key+" ("+kind+")")
	}
	if len(parts) == 0 {
		return "none of questions, files or blocked"
	}
	return strings.Join(parts, ", ")
}

func (sh *shaping) validateBlocked(blocked any) (submission, []string, error) {
	var paths, reason any
	if m, ok := blocked.(map[string]any); ok {
		paths, reason = m["paths"], m["reason"]
	}
	list, isList := paths.([]any)
	var problems []string
	switch {
	case !isList || len(list) == 0:
		problems = append(problems, "blocked.paths must be a non-empty list")
	case !slices.ContainsFunc(list, func(p any) bool { return !isText(p) }):
	default:
		problems = append(problems, "blocked.paths must contain non-empty paths")
	}
	if !isText(reason) {
		problems = append(problems, "blocked.reason must be non-empty text")
	}
	protected, err := project.Baseline(sh.root, sh.slug, sh.cfg)
	if err != nil {
		return submission{}, nil, err
	}
	recovery, err := recoveryOwnedPaths(sh.root, sh.slug, sh.cfg)
	if err != nil {
		return submission{}, nil, err
	}
	protected = slices.DeleteFunc(protected, func(path string) bool { return recovery[path] })
	var out []string
	var unprotected, anyProtected bool
	for _, p := range list {
		if isText(p) {
			if recovery[p.(string)] {
				unprotected = true
				problems = append(problems, "blocked path "+p.(string)+" belongs to this unapproved draft; repair it through propose_files and submit, resubmitting every declared owned acceptance helper even when unchanged")
			} else if slices.Contains(protected, p.(string)) {
				anyProtected = true
			} else {
				unprotected = true
				problems = append(problems, "blocked path "+p.(string)+" is not protected by the current contract: the builder may edit it, so it is no reason to block")
			}
		}
		if s, ok := p.(string); ok {
			out = append(out, s)
		}
	}
	if unprotected {
		next := "none of the reported paths is protected: withdraw the blocked report and submit the Intent files"
		if anyProtected {
			next = "keep only the protected paths in the blocked report, with its reason, or withdraw the report and submit the Intent files if no protected edit is required"
		}
		problems = append(problems,
			"protected paths under the current contract (configured protect patterns and automatic baseline): "+InspectStrings(protected),
			next)
	}
	if len(problems) > 0 {
		return submission{}, problems, nil
	}
	return submission{blocked: true, paths: out, reason: reason.(string)}, nil, nil
}

func validateQuestions(args map[string]any, qs []any) (submission, []string, error) {
	var out []map[string]any
	for _, q := range qs {
		m, ok := q.(map[string]any)
		if !ok || !isText(m["question"]) || !validOptions(m) {
			return submission{}, []string{"every question needs question text and options with string labels and boolean recommended values"}, nil
		}
	}
	kinds := []any{args["kind"]}
	for _, q := range qs {
		kinds = append(kinds, q.(map[string]any)["kind"])
	}
	if slices.ContainsFunc(kinds, explicitRejectedKind) {
		return submission{}, []string{"questions: decide technical questions inside shaping; only kind product or handoff may reach the caller"}, nil
	}
	var optionProblems []string
	for i, q := range qs {
		m := q.(map[string]any)
		for _, p := range optionProblemsOf(m) {
			optionProblems = append(optionProblems, fmt.Sprintf("question %d (%s): %s", i+1, m["question"].(string), p))
		}
	}
	if optionProblems != nil {
		return submission{}, append(optionProblems, optionsRule), nil
	}
	for _, q := range qs {
		m := q.(map[string]any)
		kept := map[string]any{"question": m["question"]}
		if o, ok := m["options"]; ok {
			kept["options"] = o
		}
		kind := m["kind"]
		if kind == nil || kind == false {
			kind = args["kind"]
		}
		if k, ok := kind.(string); ok {
			kept["kind"] = k
		}
		out = append(out, kept)
	}
	return submission{questions: out}, nil, nil
}

// explicitRejectedKind: a question kind other than none, product or handoff.
func explicitRejectedKind(kind any) bool {
	switch kind {
	case nil, "product", "handoff":
		return false
	}
	return true
}

// optionsRule closes the problem lines of a question whose options are malformed.
const optionsRule = "every question needs at least two options with distinct, non-empty labels and at most one option marked recommended"

// optionProblemsOf lists what is wrong with the options of a question that passed validOptions.
func optionProblemsOf(q map[string]any) []string {
	raw, has := q["options"]
	if !has || raw == nil {
		return []string{"no options"}
	}
	options := raw.([]any)
	if len(options) == 0 {
		return []string{"an empty option list"}
	}
	var problems []string
	if len(options) == 1 {
		problems = append(problems, "only one option")
	}
	letter := func(i int) string { return string(rune('a' + i)) }
	var recommended []string
	for i, o := range options {
		m := o.(map[string]any)
		label := strings.TrimSpace(m["label"].(string))
		if label == "" {
			problems = append(problems, fmt.Sprintf("option %s has an empty label", letter(i)))
		} else {
			for j := 0; j < i; j++ {
				if strings.TrimSpace(options[j].(map[string]any)["label"].(string)) == label {
					problems = append(problems, fmt.Sprintf("option %s repeats the label of option %s", letter(i), letter(j)))
					break
				}
			}
		}
		if m["recommended"] == true {
			recommended = append(recommended, letter(i))
		}
	}
	switch {
	case len(recommended) > 1:
		problems = append(problems, fmt.Sprintf("%d options are marked recommended (%s)", len(recommended), strings.Join(recommended, ", ")))
	}
	return problems
}

func validOptions(q map[string]any) bool {
	raw, has := q["options"]
	if !has || raw == nil {
		return true
	}
	options, ok := raw.([]any)
	if !ok {
		return false
	}
	for _, o := range options {
		m, ok := o.(map[string]any)
		if !ok {
			return false
		}
		if _, ok := m["label"].(string); !ok {
			return false
		}
		if r, has := m["recommended"]; has {
			if _, ok := r.(bool); !ok {
				return false
			}
		}
	}
	return true
}

func (sh *shaping) validateFiles(list []any) (submission, []string, error) {
	slug := sh.slug
	own := []string{project.IntentMDPath(slug), project.FeaturePath(slug), project.ModelPath(slug), project.IntentDir(slug) + "/controls.json"}
	steps := ""
	if sh.cfg.Acceptance != nil {
		steps = sh.cfg.Acceptance.StepsDir
	}
	var problems []string
	var files []proposedFile
	seen := map[string]bool{}
	extra := map[string]bool{}
	for p := range sh.proposed {
		if intentFolderFile(slug, own, p) {
			extra[p] = true
		}
	}
	for _, f := range list {
		m, _ := f.(map[string]any)
		p, pok := m["path"].(string)
		c, cok := m["content"].(string)
		if !pok || !cok {
			problems = append(problems, "every file needs a path and a content string")
			continue
		}
		switch {
		case !normalPath(p):
			problems = append(problems, p+": paths must be relative and normal")
		case slices.Contains(own, p):
		case intentFolderFile(slug, own, p):
			if len(c) > maxIntentFolderFileBytes {
				problems = append(problems, fmt.Sprintf("%s: a file under %s/ may hold at most %d bytes", p, project.IntentDir(slug), maxIntentFolderFileBytes))
			}
			extra[p] = true
		case steps != "" && strings.HasPrefix(p, steps+"/"):
			if !scopedStepPath(steps, slug, p) {
				problems = append(problems, p+": new step files must be named "+steps+"/"+slug+"__<suffix>.js (nonempty suffix); prefix step sentences and definitions with "+slug+": ")
			}
		default:
			where := steps
			if steps == "" {
				where = "commands.acceptance.steps_dir (unset)"
			}
			problems = append(problems, p+": shaping may write only files under "+project.IntentDir(slug)+"/ and step files under "+where+"/")
		}
		seen[p] = true
		files = append(files, proposedFile{p, c})
	}
	if len(extra) > maxIntentFolderFiles {
		problems = append(problems, fmt.Sprintf("shaping may write at most %d files under %s/ besides intent.md, acceptance.feature, model.qnt and controls.json", maxIntentFolderFiles, project.IntentDir(slug)))
	}
	if len(problems) > 0 {
		return submission{}, problems, nil
	}
	if len(seen) != len(list) {
		return submission{}, []string{"file paths must be unique; no proposals from this submission were retained"}, nil
	}
	sort.Slice(files, func(i, j int) bool { return files[i].path < files[j].path })
	return submission{files: files}, nil, nil
}

// The bounds of the extra files shaping may write under the Intent's own folder.
const (
	maxIntentFolderFiles     = 16
	maxIntentFolderFileBytes = 65536
)

// intentFolderFile reports whether p is a normal path below the Intent's own folder other than
// its four own files; the caller has checked that p is normal.
func intentFolderFile(slug string, own []string, p string) bool {
	return strings.HasPrefix(p, project.IntentDir(slug)+"/") && normalPath(p) && !slices.Contains(own, p)
}

// normalPath reports whether p is relative and already in its normal form: expanding it
// against a root and cutting the root again gives p back.
func normalPath(p string) bool {
	if p == "" || strings.HasPrefix(p, "/") || p == "~" || strings.HasPrefix(p, "~/") {
		return false
	}
	norm := filepath.Clean(filepath.Join("/r", p))
	rel, ok := strings.CutPrefix(norm, "/r/")
	return ok && rel == p
}

// ---- output (SHP-8) ----

func (sh *shaping) printBlocked(res outcome) int {
	sh.s.Puts("shape/protected_conflict: required edits touch protected files: " + strings.Join(res.paths, ", "))
	sh.s.Puts(res.reason)
	sh.s.Puts("Next: revise the request so it needs no edit to the files listed above, or review and commit those files outside Build, then shape again; preserve checks and actual check configuration. There is no protected-edit override.")
	return 1
}

func (sh *shaping) printReady(added []string, usageLine string) int {
	var steps []string
	for _, p := range sh.ready.Intent.StepFiles() {
		state := "unchanged"
		if slices.Contains(added, p) {
			state = "new"
		} else if changed, err := sh.repo.ChangedPaths(p); err == nil && len(changed) > 0 {
			state = "edited"
		}
		steps = append(steps, p+" ("+state+")")
	}
	failing, passing := 0, 0
	for _, sc := range sh.ready.Scenarios {
		switch sc.Status {
		case "failed":
			failing++
		case "passed":
			passing++
		}
	}
	stepText := "none"
	if len(steps) > 0 {
		stepText = strings.Join(steps, ", ")
	}
	sh.s.Puts("Intent: " + filepath.Join(sh.root, project.IntentMDPath(sh.slug)))
	sh.s.Puts("Acceptance test: " + filepath.Join(sh.root, project.FeaturePath(sh.slug)))
	sh.s.Puts("Step files: " + stepText)
	sh.s.Puts("Model: " + sh.ready.Intent.ModelLine)
	sh.s.Puts(fmt.Sprintf("Scenarios: %d (%d fail now, %d pass now)", len(sh.ready.Scenarios), failing, passing))
	if control := sh.finalUnpassable(); control != nil {
		if control.Status == "skipped" {
			sh.s.Puts("Wrong-implementation control: skipped: " + control.Skipped)
		} else {
			sh.s.Puts(fmt.Sprintf("Wrong-implementation control: ran (%d observed step definitions)", len(control.Steps)))
		}
	}
	for _, w := range sh.ready.StepWarnings {
		sh.s.Puts(w.Line())
	}
	if card := inventedCardLines(sh.inventedFinal()); len(card) > 0 {
		sh.s.Puts(inventedHeading)
		for _, line := range card {
			sh.s.Puts(line)
		}
	}
	sh.s.Puts(usageLine)
	sh.s.Puts("Next: kogen intent approve " + sh.slug)
	return 0
}

// titleLength matches the coordinator's count of user-perceived title characters.
func titleLength(s string) int {
	n, ri := 0, 0
	var prev rune
	for _, r := range s {
		regional := r >= 0x1F1E6 && r <= 0x1F1FF
		pictographic := r >= 0x1F300 && r <= 0x1FAFF || r >= 0x2600 && r <= 0x27BF || r == 0x2764 || r == 0x2B50
		attach := n > 0 && (prev == '\r' && r == '\n' || unicode.In(r, unicode.Mn, unicode.Me, unicode.Mc) || r == 0x200C || r == 0x200D || r >= 0x1F3FB && r <= 0x1F3FF || r >= 0xE0020 && r <= 0xE007F || prev == 0x200D && pictographic || regional && ri%2 == 1)
		if regional {
			ri++
		} else {
			ri = 0
		}
		if !attach {
			n++
		}
		prev = r
	}
	return n
}

// titleOnlyLint reports whether err is a lint failure whose lines all start with "title:".
func titleOnlyLint(err error) bool {
	e, ok := sys.AsError(err)
	return ok && e.Reason == "lint" && len(e.Lines) > 0 && !slices.ContainsFunc(e.Lines, func(line string) bool { return !strings.HasPrefix(line, "title:") })
}

// shortenTitle cuts a title after the last whole word that fits in 50 characters and
// removes trailing punctuation and spaces.
func shortenTitle(title string) string {
	r := []rune(title)
	if len(r) > 50 {
		cut := 50
		if r[50] != ' ' {
			for cut > 0 && r[cut-1] != ' ' {
				cut--
			}
			if cut == 0 {
				cut = 50
			}
		}
		r = r[:cut]
	}
	return strings.TrimRightFunc(string(r), func(c rune) bool { return unicode.IsSpace(c) || unicode.IsPunct(c) })
}
