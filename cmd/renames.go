package cmd

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/kakabisht/Docs-toolkit/internal/renames"
)

func newRenamesCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "renames",
		Short: "Build the rename map that check uses to report old component names",
	}
	c.AddCommand(newRenamesBuild())
	return c
}

func newRenamesBuild() *cobra.Command {
	c := &cobra.Command{
		Use:   "build DIR...",
		Short: "Build a rename map from components' metadata.yaml files",
		Long: `Reads every metadata.yaml under the folders given (local clones of the
component repositories, such as opentelemetry-collector and
opentelemetry-collector-contrib at the version your docs describe) and writes
a rename map: for each component whose deprecated_type field records an old
name, the old and new names by kind (receiver, processor, exporter, connector,
extension), plus every current type.

Nothing is fetched. Point check at the map with check.renames in docsbot.yml
or --renames; rule deprecated-name then reports the old names in config
examples, pipeline lists, commented-out YAML and inline code.`,
		Args: cobra.MinimumNArgs(1),
		Example: `  docsbot renames build ../opentelemetry-collector ../opentelemetry-collector-contrib -o renames.yaml
  docsbot check --renames renames.yaml --only examples`,
		RunE: func(cmd *cobra.Command, args []string) error {
			for _, d := range args {
				if fi, err := os.Stat(d); err != nil || !fi.IsDir() {
					return fmt.Errorf("%s is not a folder", d)
				}
			}
			m, files, err := renames.Build(args...)
			if err != nil {
				return err
			}
			if files == 0 {
				return fmt.Errorf("no component metadata.yaml files under %s", strings.Join(args, ", "))
			}
			b, err := m.Marshal()
			if err != nil {
				return err
			}
			w, done, err := out()
			if err != nil {
				return err
			}
			if _, err := w.Write(b); err != nil {
				done()
				return err
			}
			progress("read %d component metadata.yaml files: %d renames", files, m.Count())
			return done()
		},
	}
	return c
}
