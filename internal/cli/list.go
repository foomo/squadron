package cli

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"charm.land/lipgloss/v2/tree"

	"github.com/pkg/errors"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/foomo/squadron"
	"github.com/foomo/squadron/internal/config"
	"github.com/foomo/squadron/internal/ui"
)

func NewList(c *viper.Viper) *cobra.Command {
	x := viper.New()

	cmd := &cobra.Command{
		Use:     "list [SQUADRON]",
		Short:   "list squadron units",
		Example: "  squadron list storefinder",
		Args:    cobra.MinimumNArgs(0),
		RunE: func(cmd *cobra.Command, args []string) error {
			sq := squadron.New(cwd, "", c.GetStringSlice("file"))

			if err := sq.MergeConfigFiles(cmd.Context()); err != nil {
				return errors.Wrap(err, "failed to merge config files")
			}

			squadronName, unitNames := parseSquadronAndUnitNames(args)
			if err := sq.FilterConfig(cmd.Context(), squadronName, unitNames, x.GetStringSlice("tags")); err != nil {
				return errors.Wrap(err, "failed to filter config")
			}

			if err := sq.RenderConfig(cmd.Context()); err != nil {
				return errors.Wrap(err, "failed to render config")
			}

			var list []listSquadron

			_ = sq.Config().Squadrons.Iterate(cmd.Context(), func(ctx context.Context, key string, value config.Map[*config.Unit]) error {
				item := listSquadron{Name: key}

				err := value.Iterate(ctx, func(ctx context.Context, k string, v *config.Unit) error {
					unit := listUnit{
						Name:     k,
						Tags:     v.Tags.SortedStrings(),
						Chart:    v.Chart.String(),
						Priority: v.Priority,
						Builds:   map[string]listImage{},
						Bakes:    map[string]listImage{},
					}
					for name, build := range v.Builds {
						unit.Builds[name] = listImage{Tags: build.Tag, Dependencies: build.Dependencies}
					}

					for name, bake := range v.Bakes {
						unit.Bakes[name] = listImage{Tags: bake.Tags}
					}

					item.Units = append(item.Units, unit)

					return nil
				})

				list = append(list, item)

				return err
			})

			return ui.Result(list, func() string {
				root := tree.Root("Squadron")

				for _, s := range list {
					st := tree.Root(s.Name)

					for _, u := range s.Units {
						ut := tree.Root(u.Name)

						if x.GetBool("with-tags") && len(u.Tags) > 0 {
							ut.Child("🏷️: " + strings.Join(u.Tags, ","))
						}

						if x.GetBool("with-charts") && u.Chart != "" {
							ut.Child("📑: " + u.Chart)
						}

						if x.GetBool("with-priority") && u.Chart != "" {
							ut.Child(fmt.Sprintf("☝️: %d", u.Priority))
						}

						if x.GetBool("with-bakes") {
							for _, name := range slices.Sorted(maps.Keys(u.Bakes)) {
								ut.Child(tree.Root("📦: " + name).Child(u.Bakes[name].Tags))
							}
						}

						if x.GetBool("with-builds") {
							for _, name := range slices.Sorted(maps.Keys(u.Builds)) {
								b := u.Builds[name]

								bt := tree.Root("📦: " + name).Child(b.Tags)
								for _, dependency := range b.Dependencies {
									bt.Child("🗃️: " + dependency)
								}

								ut.Child(bt)
							}
						}

						st.Child(ut)
					}

					root.Child(st)
				}

				return root.String()
			})
		},
	}

	flags := cmd.Flags()

	addOutputFlag(flags, x)
	addTagsFlag(flags, x)

	flags.Bool("with-tags", false, "include tags")
	_ = x.BindPFlag("with-tags", flags.Lookup("with-tags"))

	flags.Bool("with-charts", false, "include charts")
	_ = x.BindPFlag("with-charts", flags.Lookup("with-charts"))

	flags.Bool("with-priority", false, "include priority")
	_ = x.BindPFlag("with-priority", flags.Lookup("with-priority"))

	flags.Bool("with-builds", false, "include builds")
	_ = x.BindPFlag("with-builds", flags.Lookup("with-builds"))

	flags.Bool("with-bakes", false, "include bakes")
	_ = x.BindPFlag("with-bakes", flags.Lookup("with-bakes"))

	return cmd
}

type listSquadron struct {
	Name  string     `json:"name"`
	Units []listUnit `json:"units"`
}

type listUnit struct {
	Name     string               `json:"name"`
	Tags     []string             `json:"tags,omitempty"`
	Chart    string               `json:"chart,omitempty"`
	Priority int                  `json:"priority"`
	Builds   map[string]listImage `json:"builds,omitempty"`
	Bakes    map[string]listImage `json:"bakes,omitempty"`
}

type listImage struct {
	Tags         []string `json:"tags,omitempty"`
	Dependencies []string `json:"dependencies,omitempty"`
}
