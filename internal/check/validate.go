package check

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kakabisht/Docs-toolkit/internal/collector"
	"github.com/kakabisht/Docs-toolkit/internal/model"
)

// CodeValidator runs a local command on code examples, such as
// "otelcol-contrib validate --config=file:{file}" on Collector configs. An
// example the command rejects (non-zero exit) is reported as
// code-example-invalid with the command's error.
type CodeValidator struct {
	Name    string          // label in findings (default: the command's first word)
	Langs   map[string]bool // code block languages, lower case
	Match   *regexp.Regexp  // only examples whose text matches (nil: all)
	Skip    *regexp.Regexp  // examples whose text matches are not validated (fragments, placeholders)
	Command []string        // the command and its arguments; {file} is the example's file, else it is on stdin
	Timeout time.Duration   // per example (default 30s)
	// Prepare is "" to validate an example as written, or "collector" to
	// validate a minimal Collector config built from it (collector.Minimal)
	// and, with a rename map, the same config with the new component names.
	Prepare string
}

// Prepare values.
const PrepareCollector = "collector"

func (v CodeValidator) label() string {
	if v.Name != "" {
		return v.Name
	}
	return filepath.Base(v.Command[0])
}

// outcome is one validator run.
type outcome struct {
	msg string // the error to report
	bad bool
}

// verdict is what a validator said about an example with its old component
// names and with the new ones, for the deprecated-name findings in it.
type verdict struct {
	name     string
	old, new outcome
}

// validateExamples runs the configured validators on every matching example,
// four at a time.
func (c *checker) validateExamples(ctx context.Context) {
	if len(c.opt.Validators) == 0 {
		return
	}
	// run only what a finding can come of: code-example-invalid, or the
	// old and new names verdicts in deprecated-name findings
	_, invalidOn := c.e.Policy.Enabled("code-example-invalid")
	_, renamesOn := c.e.Policy.Enabled("deprecated-name")
	renamesOn = renamesOn && c.opt.Renames != nil
	if !invalidOn && !renamesOn {
		return
	}
	type example struct {
		file      string // where the example is written
		cb        model.CodeBlock
		v         CodeValidator
		inputs    []string // as written, then with the new names
		results   []outcome
		commented bool
	}
	var exs []*example
	seen := map[fileLine]bool{}
	for _, p := range c.s.Pages {
		if p.Err != "" {
			continue
		}
		for _, cb := range p.CodeBlocks {
			lang := strings.ToLower(cb.Lang)
			file := srcFile(p, cb.From)
			if k := (fileLine{file, cb.Line}); seen[k] || (c.e.Filter != nil && !c.e.Filter[file]) {
				continue // an included example validated on an earlier page, or not reported (--changed-only)
			} else {
				seen[k] = true
			}
			for _, v := range c.opt.Validators {
				if !v.Langs[lang] || (v.Match != nil && !v.Match.MatchString(cb.Content)) || (v.Skip != nil && v.Skip.MatchString(cb.Content)) {
					continue
				}
				ex := &example{file: file, cb: cb, v: v, inputs: []string{cb.Content}}
				if v.Prepare == PrepareCollector {
					cfg, err := collector.Minimal(cb.Content, func(t string) string { return c.kindOn(p, t) })
					var se *collector.StructureError
					switch {
					case errors.As(err, &se):
						c.e.Add("code-example-invalid", file, cb.LineOf(se.Line), 0, v.label(),
							fmt.Sprintf("The %s example is laid out wrong: %s", lang, se.Msg),
							"Indent the Collector sections under config:.")
						continue
					case err != nil:
						c.unvalidated++ // a fragment or not a Collector config
						continue
					}
					ex.inputs[0], ex.commented = cfg.String(), cfg.Commented
					if renamesOn {
						if r, ok := cfg.Rename(c.opt.Renames.New); ok {
							ex.inputs = append(ex.inputs, r.String())
						}
					}
				} else if renamesOn && (lang == "yaml" || lang == "yml") {
					if r, ok := c.renamedExample(file, cb); ok {
						ex.inputs = append(ex.inputs, r)
					}
				}
				if !invalidOn && len(ex.inputs) < 2 {
					continue // no old names, so no verdict to give
				}
				ex.results = make([]outcome, len(ex.inputs))
				exs = append(exs, ex)
			}
		}
	}
	if len(exs) == 0 {
		return
	}
	tmp, err := os.MkdirTemp("", "docsbot-validate-")
	if err != nil {
		c.e.Add("code-example-invalid", "", 0, 0, "", "Could not create a folder for the examples: "+err.Error(), "")
		return
	}
	defer os.RemoveAll(tmp)
	dir := c.opt.ValidateDir
	if dir == "" {
		dir = c.s.Root
	}
	type task struct {
		ex   *example
		i    int
		file string
	}
	work := make(chan task)
	var wg sync.WaitGroup
	for w := 0; w < 4; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for t := range work {
				t.ex.results[t.i] = runValidator(ctx, t.ex.v, t.ex.inputs[t.i], t.file, dir)
			}
		}()
	}
	n := 0
send:
	for _, ex := range exs {
		for i := range ex.inputs {
			if ctx.Err() != nil {
				break send
			}
			n++
			work <- task{ex, i, filepath.Join(tmp, "example-"+strconv.Itoa(n)+ext(strings.ToLower(ex.cb.Lang)))}
		}
	}
	close(work)
	wg.Wait()
	if ctx.Err() != nil {
		return
	}
	c.validated += len(exs)
	if c.verdicts == nil {
		c.verdicts = map[fileLine]verdict{}
	}
	for _, ex := range exs {
		file, lang, name := ex.file, strings.ToLower(ex.cb.Lang), ex.v.label()
		old := ex.results[0]
		if len(ex.results) > 1 {
			c.verdicts[fileLine{file, ex.cb.Line}] = verdict{name, old, ex.results[1]}
		}
		if !old.bad {
			continue
		}
		msg := fmt.Sprintf("The %s example fails %s", lang, name)
		switch {
		case len(ex.results) > 1 && ex.results[1].bad:
			msg += " with the old and the new component names alike"
		case len(ex.results) > 1:
			msg += " with its old component names, and passes with the new ones"
		}
		if ex.commented {
			msg += " (in commented-out YAML)"
		}
		if unset := unsetVars(ex.cb.Content); len(unset) > 0 {
			msg += " (it reads environment variables that weren't set when docsbot ran: " + strings.Join(unset, ", ") + ")"
		}
		hint := fmt.Sprintf("Run %s on the example for the full error. If it is a fragment on purpose, exclude it with the validator's skip pattern.", strings.Join(ex.v.Command, " "))
		if ex.v.Prepare == PrepareCollector {
			hint = fmt.Sprintf("Run %s for the full error. docsbot validated a minimal config built from the example: components its pipelines name but it leaves out are dropped, and an empty pipeline gets %s.", strings.Join(ex.v.Command, " "), collector.Filler)
		}
		c.e.Add("code-example-invalid", file, ex.cb.LineOf(1), 0, name, msg+": "+old.msg, hint)
	}
}

// ext is the file extension an example in lang is written with.
func ext(lang string) string {
	switch lang {
	case "yml":
		return ".yaml"
	case "":
		return ".txt"
	}
	return "." + lang
}

// runValidator writes content to file and runs the validator on it in dir.
func runValidator(ctx context.Context, v CodeValidator, content, file, dir string) outcome {
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		return outcome{"could not write the example: " + err.Error(), true}
	}
	timeout := v.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	args := make([]string, 0, len(v.Command))
	usesFile := false
	for _, a := range v.Command {
		if strings.Contains(a, "{file}") {
			usesFile = true
			a = strings.ReplaceAll(a, "{file}", file)
		}
		args = append(args, a)
	}
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Dir = dir
	if !usesFile {
		cmd.Stdin = strings.NewReader(content)
	}
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	switch {
	case err == nil:
		return outcome{}
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return outcome{fmt.Sprintf("timed out after %s", timeout), true}
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		return outcome{"could not run it: " + err.Error(), true}
	}
	return outcome{errorLines(strings.ReplaceAll(out.String(), file, "<example>")), true}
}

// errorLines picks what a person needs from a tool's output: the lines that
// mention an error, or else the last line, at most 300 characters.
func errorLines(out string) string {
	var picked, all []string
	details := false // the last line picked introduces details on the next lines
	for _, l := range strings.Split(out, "\n") {
		l = strings.TrimSpace(validValues.ReplaceAllString(l, ""))
		if l == "" {
			continue
		}
		all = append(all, l)
		if details || strings.Contains(strings.ToLower(l), "error") || strings.Contains(strings.ToLower(l), "invalid") {
			picked = append(picked, l)
			details = strings.HasSuffix(l, ":")
		}
	}
	if len(picked) == 0 && len(all) > 0 {
		picked = all[len(all)-1:]
	}
	if len(picked) == 0 {
		return "it exited with an error and printed nothing"
	}
	// a nested error names its cause last: keep the start and the end
	s := strings.Join(picked, " ")
	if r := []rune(s); len(r) > 400 {
		s = string(r[:150]) + " … " + string(r[len(r)-250:])
	}
	return s
}

// envRef matches an environment variable in a config: ${env:NAME},
// ${NAME}, with an optional :-default.
var envRef = regexp.MustCompile(`\$\{(?:env:)?([A-Za-z_][A-Za-z0-9_]*)(:-[^}]*)?\}`)

// unsetVars lists the environment variables an example reads, without a
// default, that aren't set: a validator sees them empty, which can be why
// the example fails.
func unsetVars(src string) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range envRef.FindAllStringSubmatch(src, -1) {
		if name := m[1]; m[2] == "" && !seen[name] && os.Getenv(name) == "" {
			seen[name] = true
			out = append(out, name)
		}
	}
	return out
}

// validValues matches the list of every valid value some tools add to an
// error, such as the Collector's component types: hundreds of names.
var validValues = regexp.MustCompile(`\s*\(valid values: \[[^\]]*\]\)`)

// SplitCommand splits a command line into words, keeping quoted words
// whole. It doesn't expand anything: no shell runs the command.
func SplitCommand(s string) ([]string, error) {
	var words []string
	var cur strings.Builder
	inWord := false
	var quote rune
	for _, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '"' || r == '\'':
			quote, inWord = r, true
		case r == ' ' || r == '\t' || r == '\n':
			if inWord {
				words = append(words, cur.String())
				cur.Reset()
				inWord = false
			}
		default:
			cur.WriteRune(r)
			inWord = true
		}
	}
	if quote != 0 {
		return nil, fmt.Errorf("unclosed %c quote in %q", quote, s)
	}
	if inWord {
		words = append(words, cur.String())
	}
	if len(words) == 0 {
		return nil, fmt.Errorf("empty command")
	}
	return words, nil
}
