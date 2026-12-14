package cli

import (
	"fmt"
	"log/slog"
	"os"
	"runtime/debug"
	"strings"

	cowsay "github.com/Code-Hex/Neo-cowsay/v2"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/foomo/squadron/internal/ui"
	"github.com/foomo/squadron/internal/util"
)

var (
	cwd string
)

// NewRoot represents the base command when called without any subcommands
func NewRoot() *cobra.Command {
	root := &cobra.Command{
		Use:           "squadron",
		Short:         "Docker compose for kubernetes",
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			if err := ui.Setup(ui.Options{
				Format: viper.GetString("format"),
				Debug:  viper.GetBool("debug"),
			}); err != nil {
				return err
			}

			if cmd.Name() == "help" || cmd.Name() == "init" || cmd.Name() == "version" {
				return nil
			}

			return util.ValidatePath(".", &cwd)
		},
	}

	flags := root.PersistentFlags()
	flags.BoolP("debug", "d", false, "show all output")

	_ = viper.BindPFlag("debug", root.PersistentFlags().Lookup("debug"))

	flags.String("format", "", "output format: text or json (default: json when run by a coding agent, otherwise text)")
	_ = viper.BindPFlag("format", flags.Lookup("format"))
	_ = viper.BindEnv("format", "SQUADRON_FORMAT")

	flags.StringSliceP("file", "f", []string{"squadron.yaml"}, "specify alternative squadron files")

	root.AddCommand(
		NewUp(NewViper(root)),
		NewDiff(NewViper(root)),
		NewDown(NewViper(root)),
		NewBake(NewViper(root)),
		NewBuild(NewViper(root)),
		NewPush(NewViper(root)),
		NewList(NewViper(root)),
		NewRollback(NewViper(root)),
		NewStatus(NewViper(root)),
		NewConfig(NewViper(root)),
		NewVersion(NewViper(root)),
		NewCompletion(NewViper(root)),
		NewTemplate(NewViper(root)),
		NewFlux(NewViper(root)),
		NewPostRenderer(NewViper(root)),
		NewSchema(NewViper(root)),
	)

	return root
}

func NewViper(root *cobra.Command) *viper.Viper {
	c := viper.New()
	_ = c.BindPFlag("file", root.PersistentFlags().Lookup("file"))

	return c
}

func Execute() {
	root := NewRoot()

	say := func(msg string) string {
		if say, cerr := cowsay.Say(msg, cowsay.BallonWidth(80)); cerr == nil {
			msg = say
		}

		return msg
	}

	code := 0

	defer func() {
		if r := recover(); r != nil {
			slog.Error("panic", "error", r, "stack", string(debug.Stack()))

			if ui.JSON() {
				_ = ui.Result(map[string]any{"error": fmt.Sprintf("%v", r)}, nil)
			} else {
				_, _ = fmt.Fprintln(ui.Stderr, say("It's time to panic"))
				_, _ = fmt.Fprintf(ui.Stderr, "%v\n%s\n", r, debug.Stack())
			}

			code = 1
		}

		os.Exit(code)
	}()

	if err := root.Execute(); err != nil {
		if ui.JSON() {
			slog.Error(err.Error())

			msgs := util.ErrorMessages(err)
			_ = ui.Result(map[string]any{"error": err.Error(), "causes": msgs}, nil)
		} else {
			ui.Error(util.SprintError(err))
		}

		code = 1
	}
}

// parseExtraArgs ...
func parseExtraArgs(args []string) (out []string, extraArgs []string) { //nolint:nonamedreturns
	for i, arg := range args {
		if strings.HasPrefix(arg, "--") && i > 0 {
			return args[:i], args[i:]
		} else if strings.HasPrefix(arg, "--") {
			return nil, args
		}
	}

	return args, nil
}

func parseSquadronAndUnitNames(args []string) (squadron string, units []string) { //nolint:nonamedreturns
	if len(args) == 0 {
		return "", nil
	}

	if len(args) > 0 {
		squadron = args[0]
	}

	if len(args) > 1 {
		units = args[1:]
	}

	return squadron, units
}
