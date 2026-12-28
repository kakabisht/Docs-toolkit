package cmd

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/spf13/pflag"
	"gopkg.in/yaml.v3"
)

const skillsDir = "../skills"

var (
	skillName    = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	codeFence    = regexp.MustCompile("(?ms)^\\s*```[a-z]*\n(.*?)^\\s*```")
	inlineCode   = regexp.MustCompile("`([^`\n]+)`")
	skillToolRow = regexp.MustCompile("(?m)^\\| `([a-z_]+)`")
)

// skillFiles returns every SKILL.md, by folder name.
func skillFiles(t *testing.T) map[string]string {
	t.Helper()
	paths, _ := filepath.Glob(filepath.Join(skillsDir, "*", "SKILL.md"))
	if len(paths) == 0 {
		t.Fatal("no skills/*/SKILL.md")
	}
	files := map[string]string{}
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		files[filepath.Base(filepath.Dir(p))] = string(b)
	}
	return files
}

// Assistants skip a skill whose front matter breaks the Agent Skills format
// (agentskills.io), without telling the reader why.
func TestSkillFrontMatter(t *testing.T) {
	for dir, text := range skillFiles(t) {
		parts := strings.SplitN(text, "---\n", 3)
		if len(parts) != 3 || parts[0] != "" {
			t.Errorf("%s: SKILL.md must start with front matter", dir)
			continue
		}
		var fm struct {
			Name          string `yaml:"name"`
			Description   string `yaml:"description"`
			Compatibility string `yaml:"compatibility"`
		}
		if err := yaml.Unmarshal([]byte(parts[1]), &fm); err != nil {
			t.Errorf("%s: %v", dir, err)
			continue
		}
		if fm.Name != dir || len(fm.Name) > 64 || !skillName.MatchString(fm.Name) {
			t.Errorf("%s: name %q must be the folder's name, in lower case with single hyphens", dir, fm.Name)
		}
		if n := len(fm.Description); n == 0 || n > 1024 {
			t.Errorf("%s: description has %d characters, want 1 to 1024", dir, n)
		}
		if n := len(fm.Compatibility); n > 500 {
			t.Errorf("%s: compatibility has %d characters, want at most 500", dir, n)
		}
	}
}

// skillCommands returns the docsbot commands in a skill's code, as arguments.
func skillCommands(text string) [][]string {
	var code []string
	for _, m := range codeFence.FindAllStringSubmatch(text, -1) {
		code = append(code, strings.Split(m[1], "\n")...)
	}
	for _, m := range inlineCode.FindAllStringSubmatch(codeFence.ReplaceAllString(text, ""), -1) {
		code = append(code, m[1])
	}
	var cmds [][]string
	for _, line := range code {
		line, _, _ = strings.Cut(line, " #")
		words := strings.Fields(line)
		for i, w := range words {
			// also the server command in "claude mcp add docs -- docsbot ..."
			if w == "docsbot" && (i == 0 || words[i-1] == "--") {
				cmds = append(cmds, words[i+1:])
				break
			}
		}
	}
	return cmds
}

// A skill tells an assistant which commands to run, so each one must exist and
// take the flags and arguments the skill gives it.
func TestSkillCommands(t *testing.T) {
	t.Cleanup(func() { gf = globalFlags{} })
	for dir, text := range skillFiles(t) {
		cmds := skillCommands(text)
		if len(cmds) == 0 {
			t.Errorf("%s: names no docsbot command", dir)
		}
		for _, args := range cmds {
			if err := parseCommand(args); err != nil {
				t.Errorf("%s: docsbot %s: %v", dir, strings.Join(args, " "), err)
			}
		}
	}
	for _, bad := range []string{"chekc docs", "check docs --ofline", "links a b", "proposals aply 0001"} {
		if parseCommand(strings.Fields(bad)) == nil {
			t.Errorf("docsbot %s was accepted", bad)
		}
	}
}

// parseCommand resolves a command, its flags and its arguments, and runs nothing.
func parseCommand(args []string) error {
	root := newRoot()
	root.InitDefaultVersionFlag()
	c, rest, err := root.Find(args)
	if err != nil {
		return err
	}
	if err := c.ParseFlags(rest); err != nil && err != pflag.ErrHelp {
		return err
	}
	if c.HasSubCommands() && !c.Runnable() && c.Flags().NArg() > 0 {
		return &exitError{code: ExitError, msg: "no such subcommand: " + c.Flags().Arg(0)}
	}
	return c.ValidateArgs(c.Flags().Args())
}

// The tools a skill lists must be ones the server offers.
func TestSkillTools(t *testing.T) {
	help := newMCPServeCmd().Long
	for dir, text := range skillFiles(t) {
		for _, m := range skillToolRow.FindAllStringSubmatch(text, -1) {
			if !regexp.MustCompile(`(?m)^  ` + m[1] + ` +\{`).MatchString(help) {
				t.Errorf("%s: docsbot mcp serve has no tool %s", dir, m[1])
			}
		}
	}
}

// The commands a skill runs by default are the ones that stay off the network.
func TestSkillChecksOffline(t *testing.T) {
	for dir, text := range skillFiles(t) {
		for _, m := range codeFence.FindAllStringSubmatch(text, -1) {
			for _, line := range strings.Split(m[1], "\n") {
				f := strings.Fields(line)
				if len(f) > 1 && f[0] == "docsbot" && (f[1] == "check" || f[1] == "links") && !strings.Contains(line, "--offline") {
					t.Errorf("%s: %q can use the network", dir, line)
				}
			}
		}
	}
}
