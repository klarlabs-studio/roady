package cli

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/spf13/cobra"
)

var doctorCmd = &cobra.Command{
	Use:   "doctor",
	Args:  cobra.NoArgs,
	Short: "Check the health of the Roady environment",
	RunE: func(cmd *cobra.Command, args []string) error {
		fmt.Println("Running Roady Doctor...")
		if !doctorFix { // --fix changes the plan: roady's work, so nothing is asked
			defer printReleaseNotice(cmd.Context(), cmd.ErrOrStderr())
		}

		cwd, err := getProjectRoot()
		if err != nil {
			return fmt.Errorf("resolve project path: %w", err)
		}
		store, err := planStoreFor(cwd)
		if err != nil {
			return err
		}
		repo := store.Repo

		hasIssues := false
		check := func(name string, fn func() error) {
			fmt.Printf("Checking %s... ", name)
			if err := fn(); err != nil {
				fmt.Printf("FAIL\n  Error: %v\n", err)
				hasIssues = true
			} else {
				fmt.Printf("PASS\n")
			}
		}

		check("Initialization", func() error {
			if !repo.IsInitialized() {
				return fmt.Errorf(".roady directory not found (run 'roady init')")
			}
			return nil
		})

		check("Spec File", func() error {
			sp, err := repo.LoadSpec()
			if err != nil {
				return err
			}
			// The same judgement as `roady spec validate`: a spec it rejects
			// is not healthy because it parses.
			if errs := sp.Validate(); len(errs) > 0 {
				msgs := make([]string, len(errs))
				for i, e := range errs {
					msgs[i] = e.Error()
				}
				return fmt.Errorf("%s (fix .roady/spec.yaml; `roady spec validate` lists the same)", strings.Join(msgs, "; "))
			}
			return nil
		})

		check("Policy File", func() error {
			_, err := repo.LoadPolicy()
			return err
		})

		check("Plan File", func() error {
			_, err := repo.LoadPlan()
			return err
		})

		check("Execution State", func() error {
			state, err := repo.LoadState()
			if err != nil {
				return err
			}
			if state.ProjectID == "unknown" {
				return fmt.Errorf("project ID is 'unknown' in state.json")
			}
			return nil
		})

		if path, shared := repo.StateLocation(); shared {
			fmt.Printf("ℹ️  Execution state is shared by all worktrees: %s (.roady/state.json is a mirror)\n", path)
		}

		check("Audit Trail", func() error {
			path, err := repo.ResolvePath("events.jsonl")
			if err != nil {
				return err
			}
			_, err = os.Stat(path)
			return err
		})

		check("Audit Integrity", func() error {
			// The same judgement as `roady audit verify`: entries this build
			// cannot check (unhashed, or hashed before hash_algo existed) are
			// history, not evidence. Counting them as violations made doctor
			// fail a log that verify calls intact.
			findings, err := application.NewAuditService(repo).VerifyIntegrityDetailed()
			if err != nil {
				return err
			}
			alteration, unchecked := 0, 0
			for _, f := range findings {
				if f.Kind.EvidencesAlteration() || f.Kind.Unexplained() {
					alteration++
				} else {
					unchecked++
				}
			}
			if alteration > 0 {
				return fmt.Errorf("%d finding(s) that may mean the log was altered (run 'roady audit verify')", alteration)
			}
			if unchecked > 0 {
				fmt.Printf("ℹ️  %d older audit entries cannot be checked by this build; none is evidence of alteration\n", unchecked)
			}
			return nil
		})

		if doctorFix {
			fixes, err := application.NewPlanService(repo, store.Audit).RepairFeatureLinks()
			if err != nil {
				return MapError(fmt.Errorf("repair feature links: %w", err))
			}
			if len(fixes) > 0 {
				fmt.Printf("🔧 Pointed %d task(s) at their feature ids instead of titles: %s\n", len(fixes), sampleIDs(sortedKeys(fixes), 5))
			}
		}

		if plan, err := repo.LoadPlan(); err == nil && plan != nil {
			if sp, err := repo.LoadSpec(); err == nil {
				if fixes := application.TitleLinkedTasks(sp, plan); len(fixes) > 0 {
					fmt.Printf("⚠️  %d task(s) name their feature by its title instead of its id, so drift cannot trace them: %s\n   Run `roady doctor --fix` to repair the links; it changes no intent and keeps the plan's approval.\n",
						len(fixes), sampleIDs(sortedKeys(fixes), 5))
				}
			}
			if ids := application.StatusTitledTasks(plan); len(ids) > 0 {
				fmt.Printf("⚠️  %d task(s) are titled with a status word, so what they are was overwritten: %s\n   Retitle each with `roady edit <id> --title \"...\"`; record progress with `roady task complete`.\n",
					len(ids), sampleIDs(ids, 5))
			}
		}

		if hasIssues {
			fmt.Println("\nissues found! Please fix them before continuing.")
			return fmt.Errorf("doctor found issues")
		}
		fmt.Println("\nEverything looks good!")
		return nil
	},
}

var doctorFix bool

func init() {
	doctorCmd.Flags().BoolVar(&doctorFix, "fix", false, "Repair what can be repaired without changing intent: tasks that name their feature by title")
	RootCmd.AddCommand(doctorCmd)
}

// sortedKeys returns m's keys in order.
func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// sampleIDs names the first n ids and counts the rest.
func sampleIDs(ids []string, n int) string {
	if len(ids) <= n {
		return strings.Join(ids, ", ")
	}
	return fmt.Sprintf("%s, … %d more", strings.Join(ids[:n], ", "), len(ids)-n)
}
