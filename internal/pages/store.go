package pages

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kakabisht/Docs-toolkit/internal/finding"
)

// ProposalsDir is where proposals are kept, relative to the repository root.
const ProposalsDir = ".docsbot/proposals"

// Proposal is an edit to one page that waits for a person to apply it.
type Proposal struct {
	ID       string            `json:"id"`
	File     string            `json:"file"`     // the page, from the repository root
	BaseRev  string            `json:"base_rev"` // the page's revision the edit was made on
	Rev      string            `json:"rev"`      // the page's revision once applied
	Summary  string            `json:"summary,omitempty"`
	Ops      []Op              `json:"ops"`
	Findings []finding.Finding `json:"findings,omitempty"` // new findings the edit brings, below error severity
	Created  time.Time         `json:"created"`
	Status   string            `json:"status,omitempty"` // empty while open, then applied or rejected
	Content  string            `json:"content"`          // the whole page once applied
}

// Store keeps proposals as files: ID.json (the proposal) and ID.patch (a
// unified diff a person can read or `git apply`). Applied and rejected
// proposals move to the applied/ and rejected/ folders, so ids are never
// reused.
//
// The store lives in the repository it serves, and a branch can commit
// symlinks under .docsbot to send a proposal's diff to ~/.bashrc. So every
// file operation goes through an os.Root on the repository, which refuses
// paths that leave it; new files are created with O_EXCL, which refuses a
// name that exists, a symlink included; the store's folders must be real
// folders; and proposal files are read only when they are regular files.
type Store struct {
	Root string // repository root
	mu   sync.Mutex
}

// Dir is the folder that holds open proposals.
func (s *Store) Dir() string { return filepath.Join(s.Root, filepath.FromSlash(ProposalsDir)) }

// dir is ProposalsDir relative to the root, as os.Root's methods take it.
var dir = filepath.FromSlash(ProposalsDir)

var idRe = regexp.MustCompile(`^\d{4,}$`)

// open opens the repository root and checks that the store's folders that
// exist are folders, not symlinks.
func (s *Store) open() (*os.Root, error) {
	r, err := os.OpenRoot(s.Root)
	if err != nil {
		return nil, err
	}
	for _, d := range []string{filepath.Dir(dir), dir, filepath.Join(dir, "applied"), filepath.Join(dir, "rejected")} {
		fi, err := r.Lstat(d)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err == nil && !fi.IsDir() {
			err = fmt.Errorf("%s is not a folder (a symlink or a file?): DocsBot keeps proposals only in a real folder; remove it and try again", filepath.Join(s.Root, d))
		}
		if err != nil {
			r.Close()
			return nil, err
		}
	}
	return r, nil
}

// readFile reads a regular file under the root, never through a symlink.
func readFile(r *os.Root, name string) ([]byte, error) {
	fi, err := r.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file (a symlink?)", name)
	}
	return r.ReadFile(name)
}

// create writes a new file under the root. O_EXCL refuses a name that
// exists, so nothing is written through a planted symlink.
func create(r *os.Root, name string, b []byte) error {
	f, err := r.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		r.Remove(name)
	}
	return err
}

// entries lists a folder under the root: none when it doesn't exist.
func entries(r *os.Root, d string) ([]fs.DirEntry, error) {
	f, err := r.Open(d)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return f.ReadDir(-1)
}

// Save gives p the next id and writes it with its diff.
func (s *Store) Save(p *Proposal, diff string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.open()
	if err != nil {
		return err
	}
	defer r.Close()
	// the next id is above every id in use, whatever the file's extension
	next := 1
	for _, d := range []string{dir, filepath.Join(dir, "applied"), filepath.Join(dir, "rejected")} {
		es, _ := entries(r, d)
		for _, e := range es {
			id, _, _ := strings.Cut(e.Name(), ".")
			if n, err := strconv.Atoi(id); err == nil && idRe.MatchString(id) && n >= next {
				next = n + 1
			}
		}
	}
	p.ID = fmt.Sprintf("%04d", next)
	if err := r.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	name := filepath.Join(dir, p.ID)
	if err := create(r, name+".json", append(b, '\n')); err != nil {
		return err
	}
	if err := create(r, name+".patch", []byte(diff)); err != nil {
		r.Remove(name + ".json")
		return err
	}
	return nil
}

// List returns the open proposals, oldest first.
func (s *Store) List() ([]*Proposal, error) {
	r, err := s.open()
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer r.Close()
	es, err := entries(r, dir)
	if err != nil {
		return nil, err
	}
	var ps []*Proposal
	for _, e := range es {
		if id := strings.TrimSuffix(e.Name(), ".json"); !e.IsDir() && idRe.MatchString(id) {
			p, err := s.load(r, id)
			if err != nil {
				return nil, err
			}
			ps = append(ps, p)
		}
	}
	sort.Slice(ps, func(i, j int) bool { return ps[i].ID < ps[j].ID })
	return ps, nil
}

// Load reads an open proposal.
func (s *Store) Load(id string) (*Proposal, error) {
	if !idRe.MatchString(id) {
		return nil, fmt.Errorf("proposal id %q: want digits, such as 0003", id)
	}
	r, err := s.open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return s.load(r, id)
}

func (s *Store) load(r *os.Root, id string) (*Proposal, error) {
	if !idRe.MatchString(id) {
		return nil, fmt.Errorf("proposal id %q: want digits, such as 0003", id)
	}
	b, err := readFile(r, filepath.Join(dir, id+".json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("no open proposal %s in %s", id, s.Dir())
	}
	if err != nil {
		return nil, fmt.Errorf("proposal %s: %w", id, err)
	}
	var p Proposal
	if err := json.Unmarshal(b, &p); err != nil {
		return nil, fmt.Errorf("proposal %s: %w", id, err)
	}
	p.ID = id // the file name is the id, whatever the JSON says
	return &p, nil
}

// Patch returns an open proposal's diff.
func (s *Store) Patch(id string) (string, error) {
	if !idRe.MatchString(id) {
		return "", fmt.Errorf("proposal id %q: want digits, such as 0003", id)
	}
	r, err := s.open()
	if err != nil {
		return "", err
	}
	defer r.Close()
	if _, err := s.load(r, id); err != nil {
		return "", err
	}
	b, err := readFile(r, filepath.Join(dir, id+".patch"))
	return string(b), err
}

// Stale reports whether the page changed since the proposal was made.
func (s *Store) Stale(p *Proposal) (bool, error) {
	r, err := s.open()
	if err != nil {
		return false, err
	}
	defer r.Close()
	return stale(r, p)
}

func stale(r *os.Root, p *Proposal) (bool, error) {
	name, err := pageName(p)
	if err != nil {
		return false, err
	}
	b, err := r.ReadFile(name)
	if err != nil {
		return false, err
	}
	return Rev(b) != p.BaseRev, nil
}

// pageName is the proposal's page relative to the root. The os.Root refuses
// a path that leaves the repository anyway; this says why in plain words.
func pageName(p *Proposal) (string, error) {
	name := filepath.Clean(filepath.FromSlash(p.File))
	if rel := filepath.ToSlash(name); rel == ".." || strings.HasPrefix(rel, "../") || filepath.IsAbs(name) || strings.HasPrefix(p.File, "/") {
		return "", fmt.Errorf("proposal %s names a file outside the repository: %s", p.ID, p.File)
	}
	return name, nil
}

// Apply writes an open proposal to its page, unless the page changed since
// the proposal was made, and moves the proposal to applied/.
func (s *Store) Apply(id string) (*Proposal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	p, err := s.load(r, id)
	if err != nil {
		return nil, err
	}
	name, err := pageName(p)
	if err != nil {
		return nil, err
	}
	fi, err := r.Stat(name)
	if err != nil {
		return nil, err
	}
	isStale, err := stale(r, p)
	if err != nil {
		return nil, err
	}
	if isStale {
		return nil, &Refusal{Code: CodeStaleRev, Message: fmt.Sprintf("%s changed since proposal %s was made", p.File, id), Fix: "Reject it and ask for a new proposal, or apply the .patch by hand."}
	}
	// refuse before the page is written, not after
	if err := s.free(r, p, "applied"); err != nil {
		return nil, err
	}
	if err := r.WriteFile(name, []byte(p.Content), fi.Mode().Perm()); err != nil {
		return nil, err
	}
	p.Status = "applied"
	return p, move(r, p, "applied")
}

// Reject moves an open proposal to rejected/ without touching its page.
func (s *Store) Reject(id string) (*Proposal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	p, err := s.load(r, id)
	if err != nil {
		return nil, err
	}
	if err := s.free(r, p, "rejected"); err != nil {
		return nil, err
	}
	p.Status = "rejected"
	return p, move(r, p, "rejected")
}

// free reports an error when the proposal's place in the to/ folder is taken.
func (s *Store) free(r *os.Root, p *Proposal, to string) error {
	name := filepath.Join(dir, to, p.ID+".json")
	_, err := r.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err == nil {
		return fmt.Errorf("%s already exists: move it away, then try again", filepath.Join(s.Root, name))
	}
	return err
}

func move(r *os.Root, p *Proposal, to string) error {
	d := filepath.Join(dir, to)
	if err := r.MkdirAll(d, 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	if err := create(r, filepath.Join(d, p.ID+".json"), append(b, '\n')); err != nil {
		return err
	}
	if err := r.Rename(filepath.Join(dir, p.ID+".patch"), filepath.Join(d, p.ID+".patch")); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return r.Remove(filepath.Join(dir, p.ID+".json"))
}
