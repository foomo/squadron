package cli

import (
	"github.com/pkg/errors"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/foomo/squadron"
	"github.com/foomo/squadron/internal/ui"
)

func NewFlux(c *viper.Viper) *cobra.Command {
	x := viper.New()

	cmd := &cobra.Command{
		Use:     "flux [SQUADRON] [UNIT...]",
		Short:   "render units as Flux HelmRelease, HelmRepository and OCIRepository objects",
		Example: "  squadron flux storefinder frontend backend --namespace demo --flux-namespace flux-system -- --set global.foomo.squadron.fleet=demo\n  squadron flux --namespace demo --push oci://registry.example.com/flux/demo:latest",
		Args:    cobra.MinimumNArgs(0),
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

			out, err := sq.Flux(cmd.Context(), x.GetString("flux-namespace"), helmArgs)
			if err != nil {
				return errors.Wrap(err, "failed to render flux objects")
			}

			output := x.GetString("output")

			if artifact := x.GetString("push"); artifact != "" {
				if err := sq.PushFlux(cmd.Context(), out, artifact); err != nil {
					return errors.Wrap(err, "failed to push flux artifact")
				}

				if output == "" {
					return ui.Result(map[string]string{"artifact": artifact}, nil)
				}
			}

			if output != "" {
				return writeOutput(output, []byte(out))
			}

			return printOutput(out, x.GetBool("raw"))
		},
	}

	flags := cmd.Flags()

	addNamespaceFlag(flags, x)
	addOutputFlag(flags, x)
	addTagsFlag(flags, x)
	addRawFlag(flags, x)

	flags.String("flux-namespace", "flux-system", "namespace of the emitted Flux objects")
	_ = x.BindPFlag("flux-namespace", flags.Lookup("flux-namespace"))

	flags.String("push", "", "push the output as OCI artifact with the flux CLI (oci://registry/repository:tag)")
	_ = x.BindPFlag("push", flags.Lookup("push"))

	return cmd
}
