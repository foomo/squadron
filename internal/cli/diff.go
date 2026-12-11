package cli

import (
	"github.com/pkg/errors"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/foomo/squadron"
	"github.com/foomo/squadron/internal/ui"
	"github.com/foomo/squadron/internal/util"
)

func NewDiff(c *viper.Viper) *cobra.Command {
	x := viper.New()

	cmd := &cobra.Command{
		Use:     "diff [SQUADRON] [UNIT...]",
		Short:   "shows the diff between the installed and local chart",
		Example: "  squadron diff storefinder frontend backend --namespace demo",
		RunE: func(cmd *cobra.Command, args []string) error {
			sq := squadron.New(cwd, x.GetString("namespace"), c.GetStringSlice("file"))

			if err := sq.MergeConfigFiles(cmd.Context()); err != nil {
				return errors.Wrap(err, "failed to merge config files")
			}

			args, helmArgs := parseExtraArgs(args)

			squadronName, unitNames := parseSquadronAndUnitNames(args)
			if err := sq.FilterConfig(cmd.Context(), squadronName, unitNames, x.GetStringSlice("tags")); err != nil {
				return errors.Wrap(err, "failed to filter config")
			}

			if err := sq.RenderConfig(cmd.Context()); err != nil {
				return errors.Wrap(err, "failed to render config")
			}

			if err := sq.UpdateLocalDependencies(cmd.Context(), x.GetInt("parallel")); err != nil {
				return errors.Wrap(err, "failed to update dependencies")
			}

			out, unchanged, err := sq.Diff(cmd.Context(), helmArgs, x.GetInt("parallel"), x.GetBool("full"))
			if err != nil {
				return err
			}

			for _, name := range unchanged {
				ui.SuccessStat("📜 | "+name, "± 0")
			}

			if out == "" && !ui.JSON() {
				return nil
			}

			return ui.Result(map[string]any{"output": out, "unchanged": unchanged}, func() string {
				if x.GetBool("raw") {
					return out
				}

				return util.HighlightDiff(out)
			})
		},
	}

	flags := cmd.Flags()

	addNamespaceFlag(flags, x)
	addParallelFlag(flags, x)
	addTagsFlag(flags, x)
	addRawFlag(flags, x)
	flags.Bool("full", false, "show the full manifests instead of only the changed lines")
	_ = x.BindPFlag("full", flags.Lookup("full"))

	return cmd
}
