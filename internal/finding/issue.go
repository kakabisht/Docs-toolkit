package finding

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// IssueForm is a GitHub issue form (.github/ISSUE_TEMPLATE/*.yml): the
// fields -f issue fills in, one issue per rule.
type IssueForm struct {
	File   string // where it was read from; "" for the built-in form
	Name   string
	Title  string // the title the form starts issues with, such as "[docs] "
	Labels []string
	Fields []IssueField
	// Titles are page titles by file, for the field that names the pages.
	Titles map[string]string
}

// IssueField is one field of an issue form.
type IssueField struct {
	Type     string // textarea, input, dropdown, checkboxes (markdown blocks are left out)
	ID       string
	Label    string
	Required bool
	Options  []string // dropdown and checkboxes
}

// DefaultIssueForm is used when a repository has no issue form.
func DefaultIssueForm() *IssueForm {
	return &IssueForm{Name: "Documentation issue", Fields: []IssueField{
		{Type: "textarea", ID: "change", Label: "What needs to be changed?", Required: true},
		{Type: "input", ID: "pages", Label: "Pages"},
		{Type: "textarea", ID: "context", Label: "Additional context"},
	}}
}

var docsForm = regexp.MustCompile(`(?i)doc`)

// LoadIssueForm reads the repository's issue form for docs problems from
// .github/ISSUE_TEMPLATE: one whose file name, name or labels mention docs,
// else the only form there is. It returns nil when there is none to choose.
func LoadIssueForm(root string) (*IssueForm, error) {
	var files []string
	for _, ext := range []string{"yml", "yaml"} {
		m, _ := filepath.Glob(filepath.Join(root, ".github", "ISSUE_TEMPLATE", "*."+ext))
		files = append(files, m...)
	}
	sort.Strings(files)
	var forms []*IssueForm
	for _, f := range files {
		if strings.EqualFold(filepath.Base(f), "config.yml") || strings.EqualFold(filepath.Base(f), "config.yaml") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		form, err := ParseIssueForm(b)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		if rel, err := filepath.Rel(root, f); err == nil {
			form.File = filepath.ToSlash(rel)
		}
		forms = append(forms, form)
	}
	// a form about docs, by file name first, then by name or label
	for _, pass := range []func(*IssueForm) bool{
		func(f *IssueForm) bool { return docsForm.MatchString(filepath.Base(f.File)) },
		func(f *IssueForm) bool { return docsForm.MatchString(f.Name + " " + strings.Join(f.Labels, " ")) },
	} {
		for _, f := range forms {
			if pass(f) {
				return f, nil
			}
		}
	}
	if len(forms) == 1 {
		return forms[0], nil
	}
	return nil, nil
}

// ParseIssueForm reads a GitHub issue form.
func ParseIssueForm(b []byte) (*IssueForm, error) {
	var raw struct {
		Name   string `yaml:"name"`
		Title  string `yaml:"title"`
		Labels any    `yaml:"labels"`
		Body   []struct {
			Type       string `yaml:"type"`
			ID         string `yaml:"id"`
			Attributes struct {
				Label   string `yaml:"label"`
				Options []any  `yaml:"options"`
			} `yaml:"attributes"`
			Validations struct {
				Required bool `yaml:"required"`
			} `yaml:"validations"`
		} `yaml:"body"`
	}
	if err := yaml.Unmarshal(b, &raw); err != nil {
		return nil, err
	}
	if len(raw.Body) == 0 {
		return nil, fmt.Errorf("not an issue form: no body fields")
	}
	f := &IssueForm{Name: raw.Name, Title: raw.Title}
	switch v := raw.Labels.(type) {
	case string:
		for _, l := range strings.Split(v, ",") {
			if l = strings.TrimSpace(l); l != "" {
				f.Labels = append(f.Labels, l)
			}
		}
	case []any:
		for _, l := range v {
			f.Labels = append(f.Labels, fmt.Sprint(l))
		}
	}
	for _, b := range raw.Body {
		if b.Type == "markdown" {
			continue
		}
		fd := IssueField{Type: b.Type, ID: b.ID, Label: b.Attributes.Label, Required: b.Validations.Required}
		for _, o := range b.Attributes.Options {
			switch o := o.(type) {
			case map[string]any:
				fd.Options = append(fd.Options, fmt.Sprint(o["label"]))
			default:
				fd.Options = append(fd.Options, fmt.Sprint(o))
			}
		}
		f.Fields = append(f.Fields, fd)
	}
	return f, nil
}

// role says what a field asks for, from its id and label.
func (fd IssueField) role() string {
	s := strings.ToLower(fd.ID + " " + fd.Label)
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(s, w) {
				return true
			}
		}
		return false
	}
	switch {
	case fd.Type == "checkboxes" || fd.Type == "dropdown":
		return "choice"
	case has("path", "page", "url", "location", "where", "file"):
		return "pages"
	case has("context", "additional", "evidence", "environment", "reproduc", "version"):
		return "context"
	case has("change", "what", "describe", "description", "problem", "issue", "summary", "detail"):
		return "change"
	}
	return ""
}

const maxIssueItems = 50

// Issue writes one issue per rule, its fields filled in from the repository's
// issue form (or the built-in one), in the order the form asks for them.
// Each field's text goes under a "### <label>" heading, which is how GitHub
// writes an issue made with a form: paste each section into its field, or
// the whole body into gh issue create --body-file.
func Issue(w io.Writer, fs []Finding, run *Run, form *IssueForm) error {
	if form == nil {
		form = DefaultIssueForm()
	}
	// only work in scope becomes an issue
	all := fs
	fs, out, decide := ByScope(fs)
	byRule := map[string][]Finding{}
	for _, f := range fs {
		byRule[f.Rule] = append(byRule[f.Rule], f)
	}
	defer func() {
		if len(out)+len(decide) > 0 {
			fmt.Fprintf(w, "\n---\n\nLeft out of these issues: %d of %d findings out of scope by the project's policy and %d that need a maintainer's decision. Run with -f text to list them.\n", len(out), len(all), len(decide))
		}
	}()
	rules := make([]string, 0, len(byRule))
	for r := range byRule {
		rules = append(rules, r)
	}
	sort.Slice(rules, func(i, j int) bool {
		a, b := byRule[rules[i]], byRule[rules[j]]
		if ra, rb := worst(a), worst(b); ra != rb {
			return ra > rb
		}
		if len(a) != len(b) {
			return len(a) > len(b)
		}
		return rules[i] < rules[j]
	})
	if len(rules) == 0 {
		fmt.Fprintln(w, "No findings: no issues to file.")
		return nil
	}
	from := "the built-in form (the repository has no docs issue form)"
	if form.File != "" {
		from = fmt.Sprintf("%s (%s)", form.Name, form.File)
	}
	for i, rule := range rules {
		group := byRule[rule]
		files := filesOf(group)
		summary := Rules[rule].Summary
		if summary == "" {
			summary = rule
		}
		if i > 0 {
			fmt.Fprint(w, "\n---\n\n")
		}
		fmt.Fprintf(w, "# Issue %d of %d: %s\n\n", i+1, len(rules), rule)
		fmt.Fprintf(w, "Title: %s%s: %s\n", form.Title, summary, where(len(group), len(files)))
		if len(form.Labels) > 0 {
			fmt.Fprintf(w, "Labels: %s\n", strings.Join(form.Labels, ", "))
		}
		fmt.Fprintf(w, "Form: %s\n", from)
		for _, fd := range form.Fields {
			fmt.Fprintf(w, "\n### %s\n\n", fd.Label)
			switch fd.role() {
			case "change":
				fmt.Fprint(w, changeText(rule, summary, group))
			case "pages":
				fmt.Fprintln(w, pagesText(files, form.Titles, fd.Type == "input"))
			case "context":
				fmt.Fprint(w, contextText(rule, group, run))
			case "choice":
				if fd.Type == "checkboxes" {
					for _, o := range fd.Options {
						fmt.Fprintf(w, "- [ ] %s\n", o)
					}
					fmt.Fprintln(w, "\n(Tick these yourself: docsbot doesn't confirm them.)")
				} else {
					fmt.Fprintf(w, "(Choose one: %s)\n", strings.Join(fd.Options, ", "))
				}
			default:
				if fd.Required {
					fmt.Fprintln(w, "(Fill this in: docsbot has nothing for it.)")
				} else {
					fmt.Fprintln(w, "_No response_")
				}
			}
		}
	}
	return nil
}

func worst(fs []Finding) int {
	r := 0
	for _, f := range fs {
		r = max(r, f.Severity.Rank())
	}
	return r
}

func filesOf(fs []Finding) []string {
	seen := map[string]bool{}
	var out []string
	for _, f := range fs {
		if f.File != "" && !seen[f.File] {
			seen[f.File] = true
			out = append(out, f.File)
		}
	}
	return out
}

func where(n, files int) string {
	if files <= 1 {
		return count(n, "finding")
	}
	return fmt.Sprintf("%s on %d pages", count(n, "finding"), files)
}

func changeText(rule, summary string, fs []Finding) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s (docsbot rule `%s`, %s):\n\n", summary, rule, count(len(fs), "finding"))
	hints := map[string]bool{}
	for i, f := range fs {
		if i == maxIssueItems {
			fmt.Fprintf(&b, "- and %d more: run the command under Additional context to list them all\n", len(fs)-maxIssueItems)
			break
		}
		loc := "`" + f.File + "`"
		if f.Line > 0 {
			loc += fmt.Sprintf(" line %d", f.Line)
		}
		fmt.Fprintf(&b, "- %s: %s\n", loc, f.Message)
		if f.Excerpt != "" {
			fmt.Fprintf(&b, "  `%s`\n", strings.ReplaceAll(f.Excerpt, "`", "'"))
		}
		hints[f.Hint] = true
	}
	delete(hints, "")
	if len(hints) == 1 {
		for h := range hints {
			fmt.Fprintf(&b, "\n%s\n", h)
		}
	}
	return b.String()
}

func pagesText(files []string, titles map[string]string, oneLine bool) string {
	name := func(f string) string {
		if t := titles[f]; t != "" {
			return fmt.Sprintf("%s — %q", f, t)
		}
		return f
	}
	if len(files) == 1 {
		return name(files[0])
	}
	if oneLine {
		shown := files[:min(len(files), 10)]
		s := strings.Join(shown, ", ")
		if len(files) > len(shown) {
			s += fmt.Sprintf(" and %d more (listed under the first field)", len(files)-len(shown))
		}
		return s
	}
	var b strings.Builder
	for _, f := range files {
		fmt.Fprintf(&b, "- %s\n", name(f))
	}
	return strings.TrimRight(b.String(), "\n")
}

func contextText(rule string, fs []Finding, run *Run) string {
	var b strings.Builder
	if run == nil {
		fmt.Fprintf(&b, "Found by docsbot (rule `%s`).\n", rule)
		return b.String()
	}
	at := ""
	if run.Commit != "" {
		at = " at commit " + shortSHA(run.Commit)
	}
	fmt.Fprintf(&b, "Found by %s %s%s (rule `%s`, %s). To reproduce:\n\n", run.Tool, run.Version, at, rule, strings.ToLower(string(fs[0].Severity)))
	fmt.Fprintf(&b, "```sh\n%s\n```\n", run.Command)
	if lines := run.Lines(); len(lines) > 1 {
		b.WriteString("\n")
		for _, l := range lines[1:] {
			fmt.Fprintf(&b, "- %s\n", l)
		}
	}
	return b.String()
}
