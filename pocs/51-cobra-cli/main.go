package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

func main() {
	root := &cobra.Command{
		Use:           "zero [-c WORKSPACE] COMMAND",
		SilenceUsage:  true,
		SilenceErrors: false,
	}
	root.PersistentFlags().StringP("context", "c", "", "workspace")

	up := &cobra.Command{
		Use:   "up",
		Short: "Start or continue the workspace's sandbox.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			fmt.Println("up ok")
			return nil
		},
	}
	up.Flags().Bool("approve", false, "accept wider rules without asking")
	up.Flags().Bool("vm", false, "a MicroVM sandbox instead of a container")
	up.Flags().Int("max-input", 0, "size limit for input directories, MiB")

	copilot := &cobra.Command{
		Use:                "copilot [ARGS...]",
		Short:              "up, then the Copilot CLI in the sandbox",
		DisableFlagParsing: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			fmt.Println("copilot passes:", args)
			return nil
		},
	}

	ctx := &cobra.Command{Use: "ctx"}
	ctx.AddCommand(&cobra.Command{
		Use:  "rename OLD NEW",
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			fmt.Println("rename", args)
			return nil
		},
	})

	root.AddCommand(up, copilot, ctx)
	if err := root.Execute(); err != nil {
		os.Exit(2)
	}
}
