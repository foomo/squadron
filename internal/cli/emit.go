package cli

import (
	"github.com/pkg/errors"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/foomo/squadron"
)

const emitterFlux = "flux"

func NewEmit(c *viper.Viper) *cobra.Command {
	x := viper.New()

	cmd := &cobra.Command{
		Use:   "emit [SQUADRON] [UNIT...]",
		Short: "render units as resources for a GitOps tool (emitter: flux) and optionally build and push",
		Example: "  squadron emit --emitter flux storefinder frontend backend --namespace demo -- --set global.foomo.squadron.fleet=demo\n" +
			"  squadron emit --emitter flux --namespace demo --build --push --emitter-push-args --insecure-registry --emitter-flux-reconcile",
		Args: cobra.MinimumNArgs(0),
		RunE: func(cmd *cobra.Command, args []string) error {
			if emitter := x.GetString("emitter"); emitter != emitterFlux {
				return errors.Errorf("unsupported emitter: %s", emitter)
			}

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

			// render before any build or push, so a config error stops the run early
			out, err := sq.Flux(cmd.Context(), x.GetString("emitter-namespace"), helmArgs)
			if err != nil {
				return errors.Wrap(err, "failed to render flux objects")
			}

			if x.GetBool("bake") {
				bakefile, err := sq.Bakefile(cmd.Context())
				if err != nil {
					return errors.Wrap(err, "failed to bake units")
				}

				if err := sq.Bake(cmd.Context(), bakefile, x.GetStringSlice("bake-args")); err != nil {
					return errors.Wrap(err, "failed to bake units")
				}
			}

			if x.GetBool("build") {
				if err := sq.Build(cmd.Context(), x.GetStringSlice("build-args"), x.GetInt("parallel")); err != nil {
					return errors.Wrap(err, "failed to build units")
				}
			}

			output := x.GetString("output")

			if x.GetBool("push") {
				if err := sq.Push(cmd.Context(), x.GetStringSlice("push-args"), x.GetInt("parallel")); err != nil {
					return errors.Wrap(err, "failed to push units")
				}

				// the flux artifact goes last: it references the images pushed above
				if err := sq.PushFlux(cmd.Context(), out, x.GetStringSlice("emitter-push-args")); err != nil {
					return errors.Wrap(err, "failed to push flux artifact")
				}
			}

			if x.GetBool("emitter-flux-reconcile") {
				if err := sq.ReconcileFlux(cmd.Context(), x.GetString("emitter-namespace")); err != nil {
					return errors.Wrap(err, "failed to reconcile flux")
				}
			}

			if output == "" && (x.GetBool("push") || x.GetBool("emitter-flux-reconcile")) {
				return printResults(sq)
			}

			if output != "" {
				return writeOutput(output, []byte(out))
			}

			return printOutput(out, x.GetBool("raw"))
		},
	}

	flags := cmd.Flags()

	addNamespaceFlag(flags, x)
	addTagsFlag(flags, x)
	addOutputFlag(flags, x)
	addRawFlag(flags, x)
	addBakeFlag(flags, x)
	addBakeArgsFlag(flags, x)
	addBuildFlag(flags, x)
	addBuildArgsFlag(flags, x)
	addPushFlag(flags, x)
	addPushArgsFlag(flags, x)
	addParallelFlag(flags, x)

	flags.String("emitter", "", "emitter to render the units for (flux)")
	_ = x.BindPFlag("emitter", flags.Lookup("emitter"))
	_ = cmd.MarkFlagRequired("emitter")

	flags.String("emitter-namespace", "", "namespace of the emitted objects (default: flux.namespace from the config, else flux-system)")
	_ = x.BindPFlag("emitter-namespace", flags.Lookup("emitter-namespace"))

	flags.Bool("emitter-flux-reconcile", false, "after the push, reconcile the flux-operator sync Kustomization (named after --emitter-namespace) with its source; needs cluster access")
	_ = x.BindPFlag("emitter-flux-reconcile", flags.Lookup("emitter-flux-reconcile"))

	flags.StringArray("emitter-push-args", nil, "additional emitter push args, after flux.pushArgs (flux push artifact, e.g. --insecure-registry)")
	_ = x.BindPFlag("emitter-push-args", flags.Lookup("emitter-push-args"))

	return cmd
}
