package git

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Mirrors manages bare mirrors of repositories on local disk. Only branches
// and tags are fetched (not e.g. GitHub's refs/pull/*), so the mined history
// is what the repository itself contains.
//
// Sync and Remove are serialised per repository with a local file lock
// (<mirror_dir>/<id>.git.lock) so long git fetches never hold database
// connections; reads (Log, RevList, Refs) run concurrently and are safe
// alongside a fetch.
type Mirrors struct {
	dir string
	git string
}

func NewMirrors(dir, gitBinary string) *Mirrors {
	return &Mirrors{dir: dir, git: gitBinary}
}

func (m *Mirrors) Path(repoID int64) string {
	return filepath.Join(m.dir, fmt.Sprintf("%d.git", repoID))
}

func (m *Mirrors) lockPath(repoID int64) string {
	return filepath.Join(m.dir, fmt.Sprintf("%d.git.lock", repoID))
}

// lock takes an exclusive advisory file lock (flock) for the repository and
// returns its release function.
func (m *Mirrors) lock(ctx context.Context, repoID int64) (func(), error) {
	if err := os.MkdirAll(m.dir, 0o755); err != nil {
		return nil, fmt.Errorf("create mirror dir: %w", err)
	}
	f, err := os.OpenFile(m.lockPath(repoID), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, fmt.Errorf("open mirror lock: %w", err)
	}
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() {
				_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
				_ = f.Close()
			}, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EAGAIN) && !errors.Is(err, syscall.EINTR) {
			_ = f.Close()
			return nil, fmt.Errorf("lock mirror: %w", err)
		}
		select {
		case <-ctx.Done():
			_ = f.Close()
			return nil, ctx.Err()
		case <-time.After(25 * time.Millisecond):
		}
	}
}

// MirroredRepositories lists the repository IDs that have a mirror on disk.
// Temporary directories of clones in progress are skipped.
func (m *Mirrors) MirroredRepositories() ([]int64, error) {
	entries, err := os.ReadDir(m.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var ids []int64
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".git")
		if !ok || !e.IsDir() {
			continue
		}
		if id, err := strconv.ParseInt(name, 10, 64); err == nil {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// Remove deletes the repository's mirror, under its lock.
func (m *Mirrors) Remove(ctx context.Context, repoID int64) error {
	unlock, err := m.lock(ctx, repoID)
	if err != nil {
		return err
	}
	defer unlock()
	return os.RemoveAll(m.Path(repoID))
}

// Sync clones the repository if it isn't mirrored yet, then fetches. When new
// objects are fetched, it runs incremental mirror maintenance (repack +
// commit-graph) under the same mirror lock.
func (m *Mirrors) Sync(ctx context.Context, repoID int64, url string, auth *CloneAuth) error {
	unlock, err := m.lock(ctx, repoID)
	if err != nil {
		return err
	}
	defer unlock()

	path := m.Path(repoID)
	isNew := false
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		if err := m.initMirror(ctx, path, url); err != nil {
			return err
		}
		isNew = true
	} else if err != nil {
		return err
	}

	var beforeRefs []byte
	if !isNew {
		beforeRefs, _ = m.run(ctx, nil, nil, "-C", path, "for-each-ref", "refs/heads", "refs/tags")
	}
	if _, err := m.run(ctx, nil, nil, "-C", path, "config", "fetch.writeCommitGraph", "true"); err != nil {
		return err
	}
	if _, err := m.run(ctx, nil, nil, "-C", path, "remote", "set-url", "origin", url); err != nil {
		return err
	}
	if _, err := m.run(ctx, authEnv(auth), nil, "-C", path, "fetch", "--prune", "--quiet", "origin"); err != nil {
		return err
	}

	changed := isNew
	if !changed {
		afterRefs, err := m.run(ctx, nil, nil, "-C", path, "for-each-ref", "refs/heads", "refs/tags")
		changed = err == nil && !bytes.Equal(beforeRefs, afterRefs)
	}
	if changed {
		// Best-effort incremental maintenance packs loose objects, repacks
		// packfiles incrementally (since gc.auto=0), and keeps the commit-graph
		// fresh for rev-list/log.
		_, _ = m.run(ctx, nil, nil, "-C", path, "maintenance", "run",
			"--task=loose-objects", "--task=incremental-repack", "--task=commit-graph")
	}
	return nil
}

// initMirror creates an empty bare repository configured to fetch branches and
// tags. It is built in a temporary directory and renamed into place so a
// crashed clone never leaves a half-initialised mirror behind.
func (m *Mirrors) initMirror(ctx context.Context, path, url string) error {
	if err := os.MkdirAll(m.dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(m.dir, filepath.Base(path)+".tmp-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)

	steps := [][]string{
		{"init", "--bare", "--quiet", tmp},
		{"-C", tmp, "remote", "add", "origin", url},
		{"-C", tmp, "config", "remote.origin.fetch", "+refs/heads/*:refs/heads/*"},
		{"-C", tmp, "config", "--add", "remote.origin.fetch", "+refs/tags/*:refs/tags/*"},
		{"-C", tmp, "config", "gc.auto", "0"},
		{"-C", tmp, "config", "fetch.writeCommitGraph", "true"},
	}
	for _, args := range steps {
		if _, err := m.run(ctx, nil, nil, args...); err != nil {
			return err
		}
	}
	return os.Rename(tmp, path)
}

type Ref struct {
	Name string
	SHA  string // commit the ref points to (annotated tags are peeled)
}

func (m *Mirrors) Refs(ctx context.Context, repoID int64) ([]Ref, error) {
	out, err := m.run(ctx, nil, nil, "-C", m.Path(repoID), "for-each-ref",
		"--format=%(refname)%00%(objectname)%00%(*objectname)", "refs/heads", "refs/tags")
	if err != nil {
		return nil, err
	}
	var refs []Ref
	for line := range strings.Lines(string(out)) {
		parts := strings.Split(strings.TrimRight(line, "\n"), "\x00")
		if len(parts) != 3 {
			continue
		}
		sha := parts[1]
		if parts[2] != "" {
			sha = parts[2]
		}
		refs = append(refs, Ref{Name: parts[0], SHA: sha})
	}
	return refs, nil
}

// RevList returns every commit reachable from branches and tags.
func (m *Mirrors) RevList(ctx context.Context, repoID int64) ([]string, error) {
	cmd := m.command(ctx, nil, "-C", m.Path(repoID), "rev-list", "--branches", "--tags")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	var shas []string
	sc := bufio.NewScanner(stdout)
	for sc.Scan() {
		shas = append(shas, sc.Text())
	}
	if err := cmd.Wait(); err != nil {
		return nil, gitError(err, stderr.Bytes(), "rev-list")
	}
	return shas, sc.Err()
}

// Log mines the given commits.
func (m *Mirrors) Log(ctx context.Context, repoID int64, shas []string) ([]LogEntry, error) {
	cmd := m.command(ctx, nil, append([]string{"-C", m.Path(repoID)}, logArgs()...)...)
	cmd.Stdin = strings.NewReader(strings.Join(shas, "\n") + "\n")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	var entries []LogEntry
	perr := ParseLog(stdout, func(e LogEntry) error {
		entries = append(entries, e)
		return nil
	})
	if perr != nil {
		_, _ = io.Copy(io.Discard, stdout)
	}
	if err := cmd.Wait(); err != nil {
		return nil, gitError(err, stderr.Bytes(), "log")
	}
	return entries, perr
}

// Diffs streams the diffs of the given commits to fn, one commit at a time.
func (m *Mirrors) Diffs(ctx context.Context, repoID int64, shas []string, fn func(CommitDiffs) error) error {
	cmd := m.command(ctx, nil, append([]string{"-C", m.Path(repoID)}, diffArgs()...)...)
	cmd.Stdin = strings.NewReader(strings.Join(shas, "\n") + "\n")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	perr := ParseDiffs(stdout, fn)
	if perr != nil {
		_, _ = io.Copy(io.Discard, stdout)
	}
	if err := cmd.Wait(); err != nil {
		return gitError(err, stderr.Bytes(), "log --patch")
	}
	return perr
}

func (m *Mirrors) command(ctx context.Context, env []string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, m.git, args...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	cmd.Env = append(cmd.Env, env...)
	return cmd
}

func (m *Mirrors) run(ctx context.Context, env []string, stdin io.Reader, args ...string) ([]byte, error) {
	cmd := m.command(ctx, env, args...)
	cmd.Stdin = stdin
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, gitError(err, stderr.Bytes(), args...)
	}
	return out, nil
}

func gitError(err error, stderr []byte, args ...string) error {
	return fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, bytes.TrimSpace(stderr))
}

// authEnv passes credentials through environment-based git config, so they
// never appear in process arguments or in the mirror's config file.
func authEnv(a *CloneAuth) []string {
	if a == nil {
		return nil
	}
	basic := base64.StdEncoding.EncodeToString([]byte(a.Username + ":" + a.Password))
	return []string{
		"GIT_CONFIG_COUNT=1",
		"GIT_CONFIG_KEY_0=http.extraHeader",
		"GIT_CONFIG_VALUE_0=Authorization: Basic " + basic,
	}
}
