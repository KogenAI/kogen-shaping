package shape

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/KogenAI/kogen-loop/provider"
)

// These closed projections carry identities and hashes, not the content or navigation
// metadata from which they were assembled.
type inputEntry struct {
	Kind           string  `json:"kind"`
	ID             string  `json:"id"`
	Revision       any     `json:"revision"`
	SHA256         *string `json:"sha256"`
	Disposition    string  `json:"disposition"`
	Reason         string  `json:"reason"`
	SuppliedSHA256 *string `json:"supplied_sha256"`
}

type inputRequest struct {
	Revision    *string `json:"revision"`
	SHA256      string  `json:"sha256"`
	Disposition string  `json:"disposition"`
	Reason      string  `json:"reason"`
}

type inputManifest struct {
	Version int          `json:"version"`
	Request inputRequest `json:"request"`
	Entries []inputEntry `json:"entries"`
}

func inputRevision(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func includedInput(kind, id string, revision any, body string) inputEntry {
	digest := ContentHash([]byte(body))
	return inputEntry{Kind: kind, ID: id, Revision: revision, SHA256: &digest, Disposition: "selected", Reason: "included"}
}

func documentInput(path, head, body string, available bool) inputEntry {
	id := ContentHash([]byte("repo:" + path))
	if !available {
		return inputEntry{Kind: "document", ID: id, Revision: inputRevision(head), Disposition: "skipped", Reason: "not_available"}
	}
	return includedInput("document", id, inputRevision(head), body)
}

func scalarRevision(raw json.RawMessage) any {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var value any
	if dec.Decode(&value) == nil {
		switch value.(type) {
		case string, bool, json.Number:
			return value
		}
	}
	return nil
}

// legacyPinnedDocuments recovers the pinned document bodies from a transcript saved
// before checkpoints carried assembly metadata. It never consults today's README.
func legacyPinnedDocuments(transcript []any, request, head string) []inputEntry {
	message, _ := transcript[0].(map[string]any)
	blocks, _ := message["content"].([]any)
	if len(blocks) == 0 {
		return nil
	}
	block, _ := blocks[0].(map[string]any)
	text, _ := block["text"].(string)
	text, ok := strings.CutPrefix(text, "# Request\n\n"+request+"\n\n")
	if !ok {
		return nil
	}
	_, docs, ok := strings.Cut(text, "\n\n# Project instructions (README.md)\n\n")
	if !ok {
		return nil
	}
	const testingHeading = "\n\n# Testing rules (docs/testing-rules.md)\n\n"
	boundary := strings.LastIndex(docs, testingHeading)
	if boundary < 0 {
		return nil
	}
	readme := docs[:boundary]
	testing, _, ok := strings.Cut(docs[boundary+len(testingHeading):], "\n\n# Configured commands (.kogen/project.yaml)\n")
	if !ok {
		return nil
	}
	return []inputEntry{
		documentInput("README.md", head, readme, readme != missingReadme),
		documentInput("docs/testing-rules.md", "", testing, true),
	}
}

func contextManifest(request, revision string, pinned, advisory []inputEntry) inputManifest {
	entries := append(slices.Clone(pinned), advisory...)
	compare := func(a, b inputEntry) int {
		return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.ID, b.ID))
	}
	slices.SortStableFunc(entries, compare)
	entries = slices.CompactFunc(entries, func(a, b inputEntry) bool { return compare(a, b) == 0 })
	if entries == nil {
		entries = []inputEntry{}
	}
	return inputManifest{Version: 1, Request: inputRequest{
		Revision: inputRevision(revision), SHA256: ContentHash([]byte(request)), Disposition: "selected", Reason: "included",
	}, Entries: entries}
}

// inputDispatch belongs to a single native main conversation. Its context is passed
// only to Respond, not to checkers, and is followed across provider retries.
type inputDispatch struct {
	once           sync.Once
	ev             *Evidence
	kind, identity string
	manifest       inputManifest
}

type inputDispatchKey struct{}

func (d *inputDispatch) context(ctx context.Context) context.Context {
	return context.WithValue(ctx, inputDispatchKey{}, d)
}

type inputTransport struct{ next http.RoundTripper }

func (t inputTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	// Respond's JSON POST is the assembled inference request. Token refresh is a
	// form POST and must not count, even if it happens under the same context.
	if d, ok := req.Context().Value(inputDispatchKey{}).(*inputDispatch); ok &&
		req.Method == http.MethodPost && req.Header.Get("Content-Type") == "application/json" {
		d.once.Do(func() {
			d.ev.Record(map[string]any{"event": "context_inputs", "kind": d.kind,
				"invocation_id": d.identity, "input_manifest": d.manifest})
		})
	}
	return t.next.RoundTrip(req)
}

// withInputTransport keeps the caller's client and transport intact. The pinned
// provider's implicit HTTP client is private; when there is no supplied HTTP
// client, keep its dial, TLS, pooling and compression settings in the run's client.
// The request-scoped receipt never changes a request or waits for a response.
func withInputTransport(client *provider.Client) *provider.Client {
	var wire http.Client
	if client.HTTP == nil {
		wire.Transport = &http.Transport{
			DialContext:         (&net.Dialer{Timeout: 30 * time.Second}).DialContext,
			TLSHandshakeTimeout: 30 * time.Second,
			DisableCompression:  true,
			MaxIdleConnsPerHost: 4,
			IdleConnTimeout:     90 * time.Second,
		}
	} else {
		wire = *client.HTTP
	}
	base := wire.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	wire.Transport = inputTransport{next: base}
	return &provider.Client{HTTP: &wire, Now: client.Now, Sleep: client.Sleep, Cache: client.Cache,
		Locker: client.Locker, Input: client.Input, Version: client.Version, ResponseBudget: client.ResponseBudget}
}
