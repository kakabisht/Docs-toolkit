package readiness

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// AfdocsResult is the subset of `afdocs check --format json --score` docsbot reads.
type AfdocsResult struct {
	URL     string `json:"url"`
	SpecURL string `json:"specUrl"`
	Results []struct {
		ID       string `json:"id"`
		Category string `json:"category"`
		Status   string `json:"status"`
		Message  string `json:"message"`
	} `json:"results"`
	Summary struct {
		Total int `json:"total"`
		Pass  int `json:"pass"`
		Warn  int `json:"warn"`
		Fail  int `json:"fail"`
		Skip  int `json:"skip"`
		Error int `json:"error"`
	} `json:"summary"`
	TestedPages int            `json:"testedPages"`
	Scoring     *AfdocsScoring `json:"scoring"`
}

// AfdocsScoring mirrors afdocs' ScoreResult.
type AfdocsScoring struct {
	Overall        float64 `json:"overall"`
	Grade          string  `json:"grade"`
	CategoryScores map[string]struct {
		Score *float64 `json:"score"`
		Grade *string  `json:"grade"`
	} `json:"categoryScores"`
	CheckScores map[string]struct {
		EarnedScore      float64 `json:"earnedScore"`
		MaxScore         float64 `json:"maxScore"`
		ScoreDisplayMode string  `json:"scoreDisplayMode"`
	} `json:"checkScores"`
	Cap *struct {
		Cap     float64 `json:"cap"`
		CheckID string  `json:"checkId"`
		Reason  string  `json:"reason"`
	} `json:"cap"`
	Diagnostics []struct {
		ID         string `json:"id"`
		Severity   string `json:"severity"`
		Message    string `json:"message"`
		Resolution string `json:"resolution"`
	} `json:"diagnostics"`
	Resolutions map[string]string `json:"resolutions"`
}

// ErrAfdocsMissing means the afdocs command could not be found.
var ErrAfdocsMissing = errors.New("afdocs not available")

// AfdocsAvailable reports whether the first word of cmd is on PATH.
func AfdocsAvailable(cmd string) bool {
	f := strings.Fields(cmd)
	if len(f) == 0 {
		return false
	}
	_, err := exec.LookPath(f[0])
	return err == nil
}

// RunAfdocs runs afdocs against url and parses its JSON. afdocs exits non-zero
// when checks fail, so a parsable report on stdout counts as success.
func RunAfdocs(ctx context.Context, cmd, url string, extra []string, timeout time.Duration) (*AfdocsResult, error) {
	f := strings.Fields(cmd)
	if len(f) == 0 {
		return nil, ErrAfdocsMissing
	}
	if _, err := exec.LookPath(f[0]); err != nil {
		return nil, fmt.Errorf("%w: %s not on PATH", ErrAfdocsMissing, f[0])
	}
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	args := append(f[1:], "check", url, "--format", "json", "--score", "--quiet")
	args = append(args, extra...)
	c := exec.CommandContext(ctx, f[0], args...)
	var stdout, stderr bytes.Buffer
	c.Stdout, c.Stderr = &stdout, &stderr
	runErr := c.Run()
	out := bytes.TrimSpace(stdout.Bytes())
	if i := bytes.IndexByte(out, '{'); i > 0 {
		out = out[i:] // npx may print notices before the JSON
	}
	var res AfdocsResult
	if len(out) > 0 && json.Unmarshal(out, &res) == nil && (len(res.Results) > 0 || res.Scoring != nil) {
		return &res, nil
	}
	msg := strings.TrimSpace(stderr.String())
	if len(msg) > 500 {
		msg = msg[len(msg)-500:]
	}
	if runErr != nil {
		return nil, fmt.Errorf("afdocs failed: %v: %s", runErr, msg)
	}
	return nil, fmt.Errorf("afdocs returned no JSON report: %s", msg)
}

var pagesOf = regexp.MustCompile(`(\d+) of (\d+) pages`)

// Reconcile drops afdocs diagnostics that afdocs' own check results
// contradict, and returns a note for each. markdown-partially-discoverable
// says HTML pages carry no llms.txt directive; it is dropped when
// llms-txt-directive-html found the directive on most pages.
func (af *AfdocsResult) Reconcile() []string {
	if af == nil || af.Scoring == nil {
		return nil
	}
	found, of := 0, 0
	for _, r := range af.Results {
		if r.ID != "llms-txt-directive-html" {
			continue
		}
		if m := pagesOf.FindStringSubmatch(r.Message); m != nil {
			found, _ = strconv.Atoi(m[1])
			of, _ = strconv.Atoi(m[2])
		} else if r.Status == "pass" {
			found, of = 1, 1
		}
	}
	if of == 0 || found*2 <= of {
		return nil
	}
	var notes []string
	kept := af.Scoring.Diagnostics[:0]
	for _, d := range af.Scoring.Diagnostics {
		if d.ID == "markdown-partially-discoverable" && strings.Contains(strings.ToLower(d.Message), "no agent-facing directive") {
			notes = append(notes, fmt.Sprintf("Left out afdocs diagnostic %s: it says HTML pages have no llms.txt directive, but afdocs' llms-txt-directive-html check found one on %d of %d pages.", d.ID, found, of))
			continue
		}
		kept = append(kept, d)
	}
	af.Scoring.Diagnostics = kept
	return notes
}

// RawScore is afdocs' score before any cap: earned over possible points,
// leaving out checks that did not apply.
func (s *AfdocsScoring) RawScore() float64 {
	if s == nil {
		return 0
	}
	if s.Cap == nil || len(s.CheckScores) == 0 {
		return s.Overall
	}
	return s.pointsScore()
}

// pointsScore is earned over possible points, without checks that did not apply.
func (s *AfdocsScoring) pointsScore() float64 {
	var earned, max float64
	for _, c := range s.CheckScores {
		if c.ScoreDisplayMode == "notApplicable" {
			continue
		}
		earned += c.EarnedScore
		max += c.MaxScore
	}
	if max == 0 {
		return s.Overall
	}
	return 100 * earned / max
}
