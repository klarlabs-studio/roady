package cli

import (
	"errors"
	"fmt"
	"os"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

var (
	Version     = "dev"
	Commit      = "none"
	Date        = "unknown"
	projectPath string
)

// RootCmd represents the base command when called without any subcommands
var RootCmd = &cobra.Command{
	Use:           "roady",
	Version:       Version,
	SilenceErrors: true,
	SilenceUsage:  true,
	Short:         "A planning-first system of record for software work",
	Long: `Roady is a planning-first system of record for software work.
It helps individuals and teams answer:
1. What are we building?
2. Why are we building it?
3. What should happen next?`,
}

// Execute adds all child commands to the root command and sets flags appropriately.
// This is called by main.main(). It only needs to happen once to the RootCmd.
func Execute() error {
	var err error
	if _, set := os.LookupEnv("ROADY_PROJECT"); set {
		err = errors.New("unset ROADY_PROJECT and run roady project adopt")
	} else {
		assignCommandGroups()
		err = RootCmd.Execute()
	}
	if err == nil {
		return nil
	}

	var cliErr *CLIError
	if errors.As(err, &cliErr) {
		fmt.Fprintf(os.Stderr, "Error: %s%s\n", cliErr.Message, errorLegend(cliErr.Message+"\n"+cliErr.Hint))
		if cliErr.Hint != "" {
			fmt.Fprintf(os.Stderr, "Hint:  %s\n", cliErr.Hint)
		}
	} else {
		fmt.Fprintf(os.Stderr, "Error: %v%s\n", err, errorLegend(err.Error()))
	}

	return err
}

func init() {
	RootCmd.PersistentFlags().StringVarP(&projectPath, "path", "C", "",
		"Path to the roady project directory (defaults to current directory)")
	RootCmd.SetFlagErrorFunc(repositoryFlagError)
}

func repositoryFlagError(_ *cobra.Command, err error) error {
	var unknown *pflag.NotExistError
	if !errors.As(err, &unknown) {
		return err
	}
	name := unknown.GetSpecifiedName()
	if name == "project" || (name == "P" && unknown.GetSpecifiedShortnames() != "") {
		return errors.New("the project selector referred to a separate plan. Run roady project adopt")
	}
	return err
}
