package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/kakabisht/Docs-toolkit/internal/pages"
)

func newProposalsCmd() *cobra.Command {
	var repo string
	c := &cobra.Command{
		Use:   "proposals",
		Short: "Review edits proposed over MCP: list, show, apply or reject them",
		Long: `An agent connected to "docsbot mcp serve --propose" can propose edits to
pages but never change them. Each proposal is checked against the repository
and kept in .docsbot/proposals as ID.json and ID.patch (a unified diff that
git apply also accepts). A person reviews it here.

apply writes the page only if it hasn't changed since the proposal was made;
otherwise reject it and ask for a new one. Applied and rejected proposals move
to .docsbot/proposals/applied and rejected, so the record stays.`,
		Example: `  docsbot proposals list
  docsbot proposals show 0003
  docsbot proposals apply 0003
  docsbot proposals reject 0004 --repo ~/work/docs-repo`,
	}
	c.PersistentFlags().StringVar(&repo, "repo", ".", "the folder docsbot mcp serve was given; proposals are looked for there and in its parents")
	store := func() (*pages.Store, error) {
		abs, err := filepath.Abs(repo)
		if err != nil {
			return nil, err
		}
		for d := abs; ; d = filepath.Dir(d) {
			if fi, err := os.Stat(filepath.Join(d, filepath.FromSlash(pages.ProposalsDir))); err == nil && fi.IsDir() {
				return &pages.Store{Root: d}, nil
			}
			if filepath.Dir(d) == d {
				return &pages.Store{Root: abs}, nil
			}
		}
	}
	list := &cobra.Command{
		Use:   "list",
		Short: "List open proposals",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := textOrJSON(); err != nil {
				return err
			}
			s, err := store()
			if err != nil {
				return err
			}
			ps, err := s.List()
			if err != nil {
				return err
			}
			w, done, err := out()
			if err != nil {
				return err
			}
			defer done()
			type row struct {
				ID      string `json:"id"`
				File    string `json:"file"`
				Created string `json:"created"`
				Summary string `json:"summary"`
				Stale   bool   `json:"stale"`
			}
			var rows []row
			for _, p := range ps {
				stale, err := s.Stale(p)
				if err != nil && !errors.Is(err, os.ErrNotExist) {
					return err
				}
				rows = append(rows, row{p.ID, p.File, p.Created.Format("2006-01-02 15:04"), p.Summary, stale || err != nil})
			}
			if gf.format == "json" {
				if rows == nil {
					rows = []row{}
				}
				enc := json.NewEncoder(w)
				enc.SetIndent("", "  ")
				return enc.Encode(rows)
			}
			if len(rows) == 0 {
				fmt.Fprintf(w, "No open proposals in %s\n", s.Dir())
				return nil
			}
			for _, r := range rows {
				mark := ""
				if r.Stale {
					mark = "  [stale: the page changed since]"
				}
				fmt.Fprintf(w, "%s  %s  %s  %s%s\n", r.ID, r.Created, r.File, r.Summary, mark)
			}
			return nil
		},
	}
	show := &cobra.Command{
		Use:   "show ID",
		Short: "Print a proposal: its summary, new findings and diff",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := store()
			if err != nil {
				return err
			}
			p, err := s.Load(args[0])
			if err != nil {
				return &exitError{code: ExitError, msg: "error: " + err.Error()}
			}
			diff, err := s.Patch(p.ID)
			if err != nil {
				return err
			}
			w, done, err := out()
			if err != nil {
				return err
			}
			defer done()
			fmt.Fprintf(w, "proposal %s: %s\n%s\ncreated %s, on rev %s\n", p.ID, p.File, p.Summary, p.Created.Format("2006-01-02 15:04 MST"), p.BaseRev)
			if stale, err := s.Stale(p); err == nil && stale {
				fmt.Fprintln(w, "stale: the page changed since; apply will refuse it")
			}
			if len(p.Findings) > 0 {
				fmt.Fprintln(w, "\nnew findings:")
				for _, f := range p.Findings {
					fmt.Fprintf(w, "  L%d %s %s: %s\n", f.Line, f.Severity, f.Rule, f.Message)
				}
			}
			fmt.Fprintf(w, "\n%s", diff)
			return nil
		},
	}
	decide := func(use, short string, do func(*pages.Store, string) (*pages.Proposal, error)) *cobra.Command {
		return &cobra.Command{
			Use:   use + " ID...",
			Short: short,
			Args:  cobra.MinimumNArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				s, err := store()
				if err != nil {
					return err
				}
				for _, id := range args {
					p, err := do(s, id)
					if err != nil {
						var r *pages.Refusal
						if errors.As(err, &r) {
							return &exitError{code: ExitError, msg: fmt.Sprintf("error: %s: %s. %s", id, r.Message, r.Fix)}
						}
						return &exitError{code: ExitError, msg: fmt.Sprintf("error: %s: %v", id, err)}
					}
					progress("%s %s: %s", p.Status, p.ID, p.File)
				}
				return nil
			},
		}
	}
	apply := decide("apply", "Write proposals to their pages, unless a page changed since", (*pages.Store).Apply)
	reject := decide("reject", "Close proposals without changing their pages", (*pages.Store).Reject)
	c.AddCommand(list, show, apply, reject)
	return c
}
