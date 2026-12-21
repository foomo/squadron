package cli

import (
	"github.com/pkg/errors"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/foomo/squadron"
)

const (
	emitterFlux         = "flux"
	emitterFluxUmbrella = "flux-umbrella"
)

func NewEmit(c *viper.Viper) *cobra.Command {
	x := viper.New()

	cmd := &cobra.Command{
		Use:   "emit [SQUADRON] [UNIT...]",
		Short: "render units as resources for a GitOps tool (emitter: flux, flux-umbrella) and optionally build and push",
		Example: "  squadron emit --emitter flux storefinder frontend backend --namespace demo -- --set global.foomo.squadron.fleet=demo\n" +
			"  squadron emit --emitter flux storefinder frontend --namespace demo --build --push --emitter-push-args --insecure-registry --emitter-flux-reconcile\n" +
			"  squadron emit --emitter flux-umbrella --namespace demo --push --emitter-flux-reconcile",
		Args: cobra.MinimumNArgs(0),
		RunE: func(cmd *cobra.Command, args []string) error {
			emitter := x.GetString("emitter")
			umbrella := emitter == emitterFluxUmbrella

			switch {
			case emitter != emitterFlux && !umbrella:
				return errors.Errorf("unsupported emitter: %s", emitter)
			case umbrella && (x.GetBool("bake") || x.GetBool("build")):
				return errors.New("--bake and --build are unsupported for emitter flux-umbrella: the umbrella references no images")
			}

			sq := squadron.New(cwd, x.GetString("namespace"), c.GetStringSlice("file"))

			if err := sq.MergeConfigFiles(cmd.Context()); err != nil {
				return errors.Wrap(err, "failed to merge config files")
			}

			args, helmArgs := parseExtraArgs(args)
			if umbrella && len(helmArgs) > 0 {
				return errors.New("passthrough args are unsupported for emitter flux-umbrella")
			}

			squadronName, unitNames := parseSquadronAndUnitNames(args)
			if err := sq.FilterConfig(cmd.Context(), squadronName, unitNames, x.GetStringSlice("tags")); err != nil {
				return errors.Wrap(err, "failed to filter config")
			}

			if err := sq.RenderConfig(cmd.Context()); err != nil {
				return errors.Wrap(err, "failed to render config")
			}

			fluxNamespace := x.GetString("emitter-namespace")

			// render before any build or push, so a config error stops the run early
			var (
				units []squadron.FluxUnit
				out   string
				err   error
			)

			if umbrella {
				out, err = sq.FluxUmbrella(cmd.Context(), fluxNamespace)
			} else {
				units, err = sq.Flux(cmd.Context(), fluxNamespace, helmArgs)
				for i, u := range units {
					if i > 0 {
						out += "---\n"
					}

					out += u.YAML
				}
			}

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

			switch {
			case !x.GetBool("push"):
			case umbrella:
				if err := sq.PushFluxUmbrella(cmd.Context(), out, x.GetStringSlice("emitter-push-args")); err != nil {
					return errors.Wrap(err, "failed to push flux umbrella artifact")
				}
			default:
				if err := sq.Push(cmd.Context(), x.GetStringSlice("push-args"), x.GetInt("parallel")); err != nil {
					return errors.Wrap(err, "failed to push units")
				}

				// the flux artifacts go last: they reference the images pushed above
				if err := sq.PushFlux(cmd.Context(), units, x.GetStringSlice("emitter-push-args")); err != nil {
					return errors.Wrap(err, "failed to push flux artifacts")
				}
			}

			if x.GetBool("emitter-flux-reconcile") {
				if umbrella {
					err = sq.ReconcileFluxUmbrella(cmd.Context(), fluxNamespace)
				} else {
					err = sq.ReconcileFlux(cmd.Context(), fluxNamespace, units)
				}

				if err != nil {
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

	flags.String("emitter", "", "emitter to render the units for: flux (one artifact per unit) or flux-umbrella (the objects that pull in the unit artifacts)")
	_ = x.BindPFlag("emitter", flags.Lookup("emitter"))
	_ = cmd.MarkFlagRequired("emitter")

	flags.String("emitter-namespace", "", "namespace of the emitted objects (default: flux.namespace from the config, else flux-system)")
	_ = x.BindPFlag("emitter-namespace", flags.Lookup("emitter-namespace"))

	flags.Bool("emitter-flux-reconcile", false, "after the push, reconcile with source: flux the umbrella Kustomization of each unit, flux-umbrella the flux-operator sync Kustomization (named after --emitter-namespace); needs cluster access")
	_ = x.BindPFlag("emitter-flux-reconcile", flags.Lookup("emitter-flux-reconcile"))

	flags.StringArray("emitter-push-args", nil, "additional emitter push args, after flux.pushArgs (flux push artifact, e.g. --insecure-registry)")
	_ = x.BindPFlag("emitter-push-args", flags.Lookup("emitter-push-args"))

	return cmd
}
