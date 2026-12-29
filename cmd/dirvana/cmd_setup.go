package main

import (
	"context"
	"fmt"

	"github.com/NikitaCOEUR/dirvana/internal/setup"
	shellpkg "github.com/NikitaCOEUR/dirvana/internal/shell"
	"github.com/urfave/cli/v3"
)

func shellFlag() cli.Flag {
	return &cli.StringFlag{
		Name:    "shell",
		Value:   "auto",
		Usage:   "Shell type: bash, zsh, fish, or auto",
		Sources: cli.EnvVars("DIRVANA_SHELL"),
	}
}

// targetShell is the shell named as an argument, the way 'dirvana status'
// suggests ("dirvana setup zsh"), or else by --shell
func targetShell(cmd *cli.Command) string {
	if name := cmd.Args().First(); name != "" {
		return name
	}
	return shellpkg.Detect(cmd.String("shell"))
}

func newHookCmd() *cli.Command {
	return &cli.Command{
		Name:      "hook",
		Usage:     "Print shell hook code for manual installation",
		ArgsUsage: "[bash|zsh|fish]",
		Flags: []cli.Flag{
			shellFlag(),
		},
		Action: func(_ context.Context, cmd *cli.Command) error {
			sh := targetShell(cmd)
			hookCode, err := shellpkg.GenerateHookCode(sh, shellpkg.BinaryPath())
			if err != nil {
				return fmt.Errorf("failed to generate hook code: %w", err)
			}

			// The file the shell actually reads: ZDOTDIR and XDG_CONFIG_HOME
			// move it, and fish has no ~/.fishrc
			rcFile, err := setup.GetRCFilePath(sh)
			if err != nil {
				return err
			}
			fmt.Printf("# Add this to %s:\n\n", rcFile)
			fmt.Println(hookCode)

			return nil
		},
	}
}

func newSetupCmd() *cli.Command {
	return &cli.Command{
		Name:      "setup",
		Usage:     "Automatically install or uninstall shell hook",
		ArgsUsage: "[bash|zsh|fish]",
		Flags: []cli.Flag{
			shellFlag(),
			&cli.BoolFlag{
				Name:    "uninstall",
				Aliases: []string{"u"},
				Usage:   "Uninstall the shell hook instead of installing it",
			},
		},
		Action: func(_ context.Context, cmd *cli.Command) error {
			sh := targetShell(cmd)

			var result *setup.Result
			var err error

			if cmd.Bool("uninstall") {
				result, err = setup.UninstallHook(sh)
			} else {
				result, err = setup.InstallHook(sh)
			}

			if err != nil {
				return err
			}

			fmt.Println(result.Message)
			if result.Updated && !cmd.Bool("uninstall") {
				fmt.Println("\nTo activate in current shell, run:")
				fmt.Printf("  source %s\n", result.RCFile)
			}

			return nil
		},
	}
}
