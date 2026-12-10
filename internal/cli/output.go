package cli

import (
	"os"

	"github.com/foomo/squadron"
	"github.com/foomo/squadron/internal/ui"
	"github.com/foomo/squadron/internal/util"
)

// printResults writes the task results; text output was already rendered by the progress.
func printResults(sq *squadron.Squadron) error {
	return ui.Result(map[string]any{"results": sq.Results()}, nil)
}

// printOutput writes a text result, highlighted unless raw.
func printOutput(out string, raw bool) error {
	return ui.Result(map[string]string{"output": out}, func() string {
		if raw {
			return out
		}

		return util.Highlight(out)
	})
}

// writeOutput writes data to the given file.
func writeOutput(path string, data []byte) error {
	ui.Info("💾 | writing output to " + path)

	if err := os.WriteFile(path, data, 0600); err != nil {
		return err
	}

	return ui.Result(map[string]string{"file": path}, nil)
}
