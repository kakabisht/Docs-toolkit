package finding

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"sort"
	"strings"
)

// Formats lists the supported reporter names.
var Formats = []string{"text", "json", "github", "sarif", "junit", "issue"}

// Write prints a report in the named format. Each format carries the run
// summary, when there is one.
func Write(w io.Writer, format string, rep Report) error {
	fs := rep.Findings
	tool, version := "docsbot", ""
	if rep.Run != nil {
		tool, version = rep.Run.Tool, rep.Run.Version
	}
	switch format {
	case "text", "":
		return Text(w, fs, rep.Run)
	case "json":
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false) // excerpts quote HTML: keep it readable
		c := Counts(fs)
		summary := map[string]int{"error": c[Error], "warning": c[Warning], "info": c[Info], "total": len(fs)}
		if in, out, decide := ByScope(fs); len(out)+len(decide) > 0 {
			summary["in_scope"], summary["out_of_scope"], summary["needs_decision"] = len(in), len(out), len(decide)
		}
		doc := map[string]any{
			"summary":  summary,
			"findings": nonNil(fs),
		}
		if rep.Run != nil {
			doc["run"] = rep.Run
			if rep.Run.Baseline != nil {
				doc["baseline"] = nonNil(rep.Known)
			}
		}
		return enc.Encode(doc)
	case "github":
		return GitHub(w, fs, rep.Run)
	case "sarif":
		return SARIF(w, fs, tool, version, rep.Run)
	case "junit":
		return JUnit(w, fs, tool, rep.Run)
	case "issue":
		return Issue(w, fs, rep.Run, rep.Issue)
	}
	return fmt.Errorf("unknown format %q (%s)", format, strings.Join(Formats, ", "))
}

func nonNil(fs []Finding) []Finding {
	if fs == nil {
		return []Finding{}
	}
	return fs
}

// Text groups findings by file for people reading a terminal, and ends with
// the run summary.
func Text(w io.Writer, fs []Finding, run *Run) error {
	in, out, decide := ByScope(fs)
	if len(out)+len(decide) == 0 {
		textFindings(w, fs)
	} else {
		// three lists, so what is left to do is apart from what isn't
		for i, part := range []struct {
			title string
			fs    []Finding
		}{{"In scope", in}, {"Out of scope by the project's policy", out}, {"Needs a maintainer's decision", decide}} {
			if len(part.fs) == 0 {
				continue
			}
			if i > 0 {
				fmt.Fprintln(w)
			}
			fmt.Fprintf(w, "== %s (%d) ==\n\n", part.title, len(part.fs))
			textFindings(w, part.fs)
		}
	}
	c := Counts(fs)
	if len(fs) > 0 {
		fmt.Fprintln(w)
	}
	fmt.Fprintf(w, "%s, %s, %d info\n", plural(c[Error], "error"), plural(c[Warning], "warning"), c[Info])
	writeRunText(w, run)
	return nil
}

// ByScope splits findings into those in scope, those out of scope by the
// project's policy, and those that need a maintainer's decision.
func ByScope(fs []Finding) (in, out, decide []Finding) {
	for _, f := range fs {
		switch f.Scope {
		case ScopeOut:
			out = append(out, f)
		case ScopeDecide:
			decide = append(decide, f)
		default:
			in = append(in, f)
		}
	}
	return
}

func textFindings(w io.Writer, fs []Finding) {
	cur := "\x00"
	for _, f := range fs {
		if f.File != cur {
			if cur != "\x00" {
				fmt.Fprintln(w)
			}
			cur = f.File
			name := f.File
			if name == "" {
				name = "(site)"
			}
			fmt.Fprintln(w, name)
		}
		loc := ""
		if f.Line > 0 {
			loc = fmt.Sprintf("%d", f.Line)
			if f.Column > 0 {
				loc += fmt.Sprintf(":%d", f.Column)
			}
		}
		fmt.Fprintf(w, "  %-7s %-8s %s  [%s]\n", loc, f.Severity, f.Message, f.Rule)
		if f.Excerpt != "" {
			fmt.Fprintf(w, "  %-7s %-8s > %s\n", "", "", f.Excerpt)
		}
		if f.Hint != "" {
			fmt.Fprintf(w, "  %-7s %-8s hint: %s\n", "", "", f.Hint)
		}
	}
}

// GitHub writes workflow commands that GitHub Actions shows as annotations,
// and the run summary as a notice.
func GitHub(w io.Writer, fs []Finding, run *Run) error {
	if lines := run.Lines(); len(lines) > 0 {
		fmt.Fprintf(w, "::notice title=%s::%s\n", ghEscapeProp("docsbot run"), ghEscapeData(strings.Join(lines, "\n")))
	}
	for _, f := range fs {
		level := map[Severity]string{Error: "error", Warning: "warning", Info: "notice"}[f.Severity]
		var props []string
		if f.File != "" && !strings.Contains(f.File, "://") {
			props = append(props, "file="+ghEscapeProp(f.File))
		}
		if f.Line > 0 {
			props = append(props, fmt.Sprintf("line=%d", f.Line))
		}
		if f.Column > 0 {
			props = append(props, fmt.Sprintf("col=%d", f.Column))
		}
		props = append(props, "title="+ghEscapeProp(f.Rule))
		msg := f.Message
		if f.Hint != "" {
			msg += "\n" + f.Hint
		}
		fmt.Fprintf(w, "::%s %s::%s\n", level, strings.Join(props, ","), ghEscapeData(msg))
	}
	return nil
}

func ghEscapeData(s string) string {
	return strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A").Replace(s)
}

func ghEscapeProp(s string) string {
	return strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A", ":", "%3A", ",", "%2C").Replace(s)
}

// SARIF writes a SARIF 2.1.0 log for code-scanning tools. The run summary
// goes in the run's invocation and properties.
func SARIF(w io.Writer, fs []Finding, tool, version string, run *Run) error {
	used := map[string]bool{}
	for _, f := range fs {
		used[f.Rule] = true
	}
	var ids []string
	for id := range used {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var rules []map[string]any
	for _, id := range ids {
		r := Rules[id]
		rules = append(rules, map[string]any{
			"id":                   id,
			"shortDescription":     map[string]string{"text": r.Summary},
			"defaultConfiguration": map[string]string{"level": sarifLevel(r.Severity)},
		})
	}
	var results []map[string]any
	for _, f := range fs {
		res := map[string]any{
			"ruleId":  f.Rule,
			"level":   sarifLevel(f.Severity),
			"message": map[string]string{"text": strings.TrimSpace(f.Message + " " + f.Hint)},
		}
		if f.File != "" {
			region := map[string]int{}
			if f.Line > 0 {
				region["startLine"] = f.Line
			}
			if f.Column > 0 {
				region["startColumn"] = f.Column
			}
			loc := map[string]any{"artifactLocation": map[string]string{"uri": f.File}}
			if len(region) > 0 {
				reg := map[string]any{}
				for k, v := range region {
					reg[k] = v
				}
				if f.Excerpt != "" {
					reg["snippet"] = map[string]string{"text": f.Excerpt}
				}
				loc["region"] = reg
			}
			res["locations"] = []map[string]any{{"physicalLocation": loc}}
		}
		results = append(results, res)
	}
	if results == nil {
		results = []map[string]any{}
	}
	if rules == nil {
		rules = []map[string]any{}
	}
	sr := map[string]any{
		"tool":    map[string]any{"driver": map[string]any{"name": tool, "version": version, "rules": rules}},
		"results": results,
	}
	if run != nil {
		sr["invocations"] = []map[string]any{{"commandLine": run.Command, "executionSuccessful": true}}
		props := *run
		props.URLs = nil // the per-URL list is in the JSON report
		sr["properties"] = map[string]any{"docsbot": props}
		if run.Commit != "" {
			sr["versionControlProvenance"] = []map[string]any{{"repositoryUri": firstNonEmpty(run.Source, "."), "revisionId": run.Commit}}
		}
	}
	doc := map[string]any{
		"$schema": "https://json.schemastore.org/sarif-2.1.0.json",
		"version": "2.1.0",
		"runs":    []map[string]any{sr},
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(doc)
}

func sarifLevel(s Severity) string {
	switch s {
	case Error:
		return "error"
	case Warning:
		return "warning"
	}
	return "note"
}

// JUnit writes one test case per file; findings at warning or above fail it.
// The run summary goes in the suite's properties.
func JUnit(w io.Writer, fs []Finding, tool string, run *Run) error {
	type property struct {
		Name  string `xml:"name,attr"`
		Value string `xml:"value,attr"`
	}
	type failure struct {
		Message string `xml:"message,attr"`
		Type    string `xml:"type,attr"`
		Text    string `xml:",chardata"`
	}
	type tc struct {
		Name     string    `xml:"name,attr"`
		Class    string    `xml:"classname,attr"`
		Failures []failure `xml:"failure"`
	}
	type suite struct {
		XMLName    xml.Name   `xml:"testsuite"`
		Name       string     `xml:"name,attr"`
		Tests      int        `xml:"tests,attr"`
		Failures   int        `xml:"failures,attr"`
		Properties []property `xml:"properties>property,omitempty"`
		Cases      []tc       `xml:"testcase"`
	}
	byFile := map[string][]Finding{}
	var files []string
	for _, f := range fs {
		if _, ok := byFile[f.File]; !ok {
			files = append(files, f.File)
		}
		byFile[f.File] = append(byFile[f.File], f)
	}
	s := suite{Name: tool}
	for i, l := range run.Lines() {
		name := "run"
		if i > 0 {
			name = fmt.Sprintf("run.%d", i)
		}
		s.Properties = append(s.Properties, property{name, l})
	}
	for _, file := range files {
		c := tc{Name: file, Class: tool}
		for _, f := range byFile[file] {
			if f.Severity.Rank() < Warning.Rank() {
				continue
			}
			c.Failures = append(c.Failures, failure{Message: f.Message, Type: f.Rule, Text: fmt.Sprintf("%s:%d:%d %s %s", f.File, f.Line, f.Column, f.Message, f.Hint)})
		}
		if len(c.Failures) > 0 {
			s.Failures++
		}
		s.Cases = append(s.Cases, c)
	}
	s.Tests = len(s.Cases)
	io.WriteString(w, xml.Header)
	enc := xml.NewEncoder(w)
	enc.Indent("", "  ")
	if err := enc.Encode(s); err != nil {
		return err
	}
	_, err := io.WriteString(w, "\n")
	return err
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

func firstNonEmpty(s ...string) string {
	for _, x := range s {
		if x != "" {
			return x
		}
	}
	return ""
}
