package shape

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-loop/sys"
)

type staticPassKey struct{ name, command, digest, version string }
type staticPass struct {
	check staticCheck
	round int
}

var staticInputCD = regexp.MustCompile(`^\(cd[ \t]+([a-zA-Z0-9_./-]+)[ \t]+&&[ \t]+([^\n]+)\)$`)
var staticInputWord = regexp.MustCompile(`^[a-zA-Z0-9_./,:=+@%-]+$`)

func staticInputScope(command string) (root, version string) {
	root, body := ".", strings.TrimSpace(command)
	if m := staticInputCD.FindStringSubmatch(body); m != nil {
		if !filepath.IsLocal(m[1]) || strings.HasPrefix(m[1], "-") {
			return "", ""
		}
		root, body = path.Clean(m[1]), m[2]
	}
	words := strings.Fields(body)
	if len(words) == 0 || strings.ContainsAny(body, "\r\n") {
		return "", ""
	}
	for _, word := range words {
		if !staticInputWord.MatchString(word) {
			return "", ""
		}
	}
	switch {
	case words[0] == "gofmt":
		return root, "go version"
	case len(words) >= 2 && words[0] == "go" && (words[1] == "vet" || words[1] == "build"):
		return root, "go version"
	case len(words) >= 2 && words[0] == "mix" && (words[1] == "format" || words[1] == "compile"):
		return root, "elixir --version"
	}
	return "", ""
}

// Read exact Git blobs in one bounded batch per scope; never read mutable copy files for a key.
func (g *staticGateRunner) staticScopeHash(ctx context.Context, entries []git.TreeEntry, root, command string) (string, bool) {
	var selected []git.TreeEntry
	for _, e := range entries {
		// A non-directory entry at or above the project root makes its scope unreliable.
		if root != "." && (e.Path == root || strings.HasPrefix(root, e.Path+"/")) {
			return "", false
		}
		if root != "." && !strings.HasPrefix(e.Path, root+"/") && !slices.Contains(staticLockNames, path.Base(e.Path)) {
			continue
		}
		if e.Type != "blob" || (e.Mode != "100644" && e.Mode != "100755") {
			return "", false
		}
		selected = append(selected, e)
	}
	sort.Slice(selected, func(i, j int) bool { return selected[i].Path < selected[j].Path })
	var ids strings.Builder
	for _, e := range selected {
		fmt.Fprintln(&ids, e.Object)
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "cat-file", "--batch")
	cmd.Dir, cmd.Env, cmd.Stdin, cmd.WaitDelay = g.repo.Dir, g.repo.Env, strings.NewReader(ids.String()), time.Second
	piped, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return "", false
	}
	defer func() { cancel(); _ = cmd.Wait() }()
	r := bufio.NewReader(piped)
	hash := sha256.New()
	fmt.Fprintf(hash, "%d:%s", len(command), command)
	for _, e := range selected {
		header, err := r.ReadString('\n')
		f := strings.Fields(header)
		if err != nil || len(f) != 3 || f[0] != e.Object || f[1] != "blob" {
			return "", false
		}
		n, err := strconv.ParseInt(f[2], 10, 64)
		if err != nil || n < 0 {
			return "", false
		}
		fmt.Fprintf(hash, "%d:%s%d:", len(e.Path), e.Path, n)
		if _, err := io.CopyN(hash, r, n); err != nil {
			return "", false
		}
		if b, err := r.ReadByte(); err != nil || b != '\n' {
			return "", false
		}
	}
	if _, err := r.ReadByte(); err != io.EOF {
		return "", false
	}
	if cmd.Wait() != nil {
		return "", false
	}
	return hex.EncodeToString(hash.Sum(nil)), true
}

func (g *staticGateRunner) reusePasses(ctx context.Context, run *staticRun) []staticPassKey {
	keys := make([]staticPassKey, len(run.Checks))
	if g.passes == nil {
		return keys
	}
	entries, err := g.repo.TreeEntries(run.Tree)
	if err != nil {
		return keys
	}
	sums, versions := map[[2]string]string{}, map[[2]string]string{}
	for i := range run.Checks {
		c := &run.Checks[i]
		if c.Status == staticNotRun {
			continue
		}
		root, command := staticInputScope(c.Run)
		if command == "" {
			continue
		}
		scope := [2]string{root, c.Run}
		sum, known := sums[scope]
		if !known {
			sum, _ = g.staticScopeHash(ctx, entries, root, c.Run)
			sums[scope] = sum
		}
		if sum == "" {
			continue
		}
		vk := [2]string{root, command}
		version, known := versions[vk]
		if !known {
			res, err := g.s.RunContext(ctx, command, filepath.Join(g.root, filepath.FromSlash(root)), sys.Options{Timeout: 5 * time.Second, KillGroupOnExit: true})
			_, unavailable := staticUnavailableReason(res)
			if err == nil && res.Status == 0 && !unavailable && strings.TrimSpace(res.Output) != "" {
				version = res.Output
			}
			versions[vk] = version
		}
		if version == "" {
			continue
		}
		keys[i] = staticPassKey{c.Name, c.Run, sum, version}
		if pass, ok := g.passes[keys[i]]; ok && pass.round < g.round {
			*c = pass.check
			c.Reused, c.WallMS, c.BaseWallMS = true, 0, 0
			g.progress(fmt.Sprintf("kogen: static check %s reused from round %d", c.Name, pass.round))
		}
	}
	return keys
}

func (g *staticGateRunner) staticTreeFiles(tree string, paths []string) ([]staticFile, error) {
	entries, err := g.repo.TreeEntries(tree)
	if err != nil {
		return nil, err
	}
	files := []staticFile{}
	for _, p := range paths {
		i := slices.IndexFunc(entries, func(e git.TreeEntry) bool { return e.Path == p })
		if i < 0 || (entries[i].Mode != "100644" && entries[i].Mode != "100755") {
			continue
		}
		content, err := g.repo.OK("cat-file", "blob", entries[i].Object)
		if err != nil {
			return nil, err
		}
		files = append(files, staticFile{p, ContentHash([]byte(content))})
	}
	return files, nil
}
