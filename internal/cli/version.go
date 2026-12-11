package cli

import (
	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/foomo/squadron/internal/ui"
)

var version = "latest"

func NewVersion(c *viper.Viper) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "version",
		Short: "show version information",
		RunE: func(cmd *cobra.Command, args []string) error {
			return ui.Result(map[string]string{"version": version}, func() string { return version })
		},
	}

	return cmd
}
