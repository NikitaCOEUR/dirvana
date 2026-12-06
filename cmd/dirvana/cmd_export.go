package main

import (
	"context"

	dircli "github.com/NikitaCOEUR/dirvana/internal/cli"
	"github.com/urfave/cli/v3"
)

func newExportCmd(paths appPaths) *cli.Command {
	return &cli.Command{
		Name:  "export",
		Usage: "Export shell code for current folder",
		Flags: []cli.Flag{
			// Every installed hook passes --prev. What to clean up now
			// comes from the session state the shell carries, so the flag
			// only shows in debug logs; refusing it would break those hooks.
			&cli.StringFlag{
				Name:    "prev",
				Value:   "",
				Usage:   "Previous directory (accepted for installed hooks, no effect)",
				Sources: cli.EnvVars("DIRVANA_PREV"),
			},
		},
		Action: func(_ context.Context, cmd *cli.Command) error {
			return dircli.Export(dircli.ExportParams{
				LogLevel:  cmd.String("log-level"),
				PrevDir:   cmd.String("prev"),
				CachePath: paths.cache,
				AuthPath:  paths.auth,
			})
		},
	}
}
