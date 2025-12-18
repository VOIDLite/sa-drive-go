package cmd

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

var rootCmd = &cobra.Command{
	Use:   "sadrive",
	Short: "Service Account Drive CLI",
	Long: `SA Drive (Service Account Drive) - A CLI tool to manage Google Drive storage using service accounts.`,
}

func Execute() {
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
