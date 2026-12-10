package cli

import (
	"strconv"

	"charm.land/lipgloss/v2/table"
	"github.com/pkg/errors"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/foomo/squadron/internal/ui"

	"github.com/foomo/squadron"
)

func NewStatus(c *viper.Viper) *cobra.Command {
	x := viper.New()

	cmd := &cobra.Command{
		Use:     "status [SQUADRON] [UNIT...]",
		Short:   "installs the squadron or given units",
		Example: "  squadron status storefinder frontend backend --namespace demo",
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

			rows, err := sq.Status(cmd.Context(), helmArgs, x.GetInt("parallel"))
			if err != nil {
				return err
			}

			return ui.Result(rows, func() string {
				t := table.New().Headers("Name", "Revision", "Status", "User", "Branch", "Commit", "Squadron", "Last deployed", "Notes")
				for _, r := range rows {
					t.Row(r.Name, strconv.Itoa(r.Revision), r.Status, r.User, r.Branch, r.Commit, r.Squadron, r.LastDeployed, r.Notes)
				}

				return t.String()
			})
		},
	}

	flags := cmd.Flags()

	addParallelFlag(flags, x)
	addNamespaceFlag(flags, x)
	addTagsFlag(flags, x)

	return cmd
}
