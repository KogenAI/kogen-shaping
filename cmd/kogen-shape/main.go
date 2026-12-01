// kogen-shape is a developer-only JSON adapter for the Shape workflow.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-shaping/shape"
	"github.com/KogenAI/kogen-verification/verify"
)

type writtenIntent struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}
type result struct {
	ExitCode int            `json:"exit_code"`
	Intent   *writtenIntent `json:"intent"`
	Error    *string        `json:"error"`
}

func failure(code int, message string) result { return result{ExitCode: code, Error: &message} }

const usage = "usage: kogen-shape --project <checkout> --slug <3-48 lowercase letters, digits or dashes> --request <file|-> [--revise <full-current-sha256>] [--evidence-manifest <path> --evidence-manifest-sha256 <digest>]"

func run(args []string) result {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprintln(os.Stderr, usage)
		return result{}
	}
	flags := flag.NewFlagSet("kogen-shape", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	project := flags.String("project", "", "checkout")
	slug := flags.String("slug", "", "slug")
	request := flags.String("request", "", "request file or -")
	revise := flags.String("revise", "", "full current package SHA-256")
	evidenceManifest := flags.String("evidence-manifest", "", "staged evidence manifest inside the checkout's .kogen/local/")
	evidenceSHA := flags.String("evidence-manifest-sha256", "", "expected SHA-256 of the exact manifest bytes")
	if err := flags.Parse(args); err != nil {
		return failure(2, err.Error())
	}
	if flags.NArg() != 0 || *project == "" || *request == "" || !regexp.MustCompile(`^[a-z0-9-]{3,48}$`).MatchString(*slug) {
		return failure(2, usage)
	}
	reviseSet, manifestSet, digestSet := false, false, false
	flags.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "revise":
			reviseSet = true
		case "evidence-manifest":
			manifestSet = true
		case "evidence-manifest-sha256":
			digestSet = true
		}
	})
	if reviseSet && !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(*revise) {
		return failure(2, "--revise requires the full 64-character lowercase SHA-256")
	}
	if manifestSet != digestSet {
		return failure(2, "--evidence-manifest and --evidence-manifest-sha256 must be given together")
	}
	if digestSet && !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(*evidenceSHA) {
		return failure(2, "--evidence-manifest-sha256 requires the full 64-character lowercase SHA-256, given with --evidence-manifest")
	}
	var data []byte
	var err error
	requestPath := ""
	if *request == "-" {
		data, err = io.ReadAll(os.Stdin)
	} else {
		requestPath, err = filepath.Abs(*request)
		if err == nil {
			data, err = os.ReadFile(requestPath)
		}
	}
	if err != nil {
		return failure(2, fmt.Sprintf("read request: %v", err))
	}
	if !utf8.Valid(data) {
		if *request == "-" {
			return failure(2, "request from stdin must be UTF-8 text")
		}
		return failure(2, fmt.Sprintf("request file %s must be UTF-8 text", *request))
	}
	if strings.TrimSpace(string(data)) == "" {
		return failure(2, "request must be nonempty UTF-8 text")
	}
	s := sys.New()
	s.Stdout = os.Stderr
	stop := s.WatchSignals()
	defer stop()
	code, err := shape.Shape(context.Background(), s, shape.ShapeInput{Project: *project, Slug: *slug, Revise: *revise, Request: string(data), RequestPath: requestPath,
		EvidenceManifest: *evidenceManifest, EvidenceManifestSHA256: *evidenceSHA,
		Tools: verify.Tools{Node: s.Getenv("KOGEN_NODE"), Quint: s.Getenv("KOGEN_QUINT"), Cucumber: s.Getenv("KOGEN_CUCUMBER")}})
	if err != nil {
		if e, ok := sys.AsError(err); reviseSet && ok {
			return failure(code, strings.TrimSpace(e.Render()))
		}
		return failure(code, err.Error())
	}
	if code != 0 {
		description := fmt.Sprintf("Shape did not publish an Intent (exit %d)", code)
		if code == 5 {
			description = "Shape has pending questions or refused an existing Intent (exit 5)"
		}
		return failure(code, description)
	}
	dir := *project
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(s.Cwd, dir)
	}
	repo, err := git.Open(dir, s.Env)
	if err != nil {
		return failure(1, fmt.Sprintf("locate published Intent: %v", err))
	}
	path := filepath.Join(repo.Dir, ".kogen/intents", *slug, "intent.md")
	data, err = os.ReadFile(path)
	if err != nil {
		return failure(1, fmt.Sprintf("read published Intent: %v", err))
	}
	return result{Intent: &writtenIntent{Path: path, Content: string(data)}}
}
func main() { r := run(os.Args[1:]); _ = json.NewEncoder(os.Stdout).Encode(r); os.Exit(r.ExitCode) }
