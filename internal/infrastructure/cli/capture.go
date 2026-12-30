package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

var (
	captureFile   string
	captureDryRun bool
	captureJSON   bool
	captureChecks bool
	captureNotes  []string
	captureReason string
	captureCreate bool
)

var captureCmd = &cobra.Command{
	Use:   "capture [FILE]",
	Args:  captureArgs,
	Short: "Record features, requirements and tasks in one write (YAML or JSON)",
	Long: `Record intent at whatever size it arrives: one task, a few, or a whole plan
with the features and requirements behind it.

Every item is keyed by id and upserted; fields left out keep their current
value, so the same shape edits an item. A requirement gets its task
automatically. The capture is all or nothing: if any item is invalid, nothing
is written and each rejection is reported.

roady gives each new task its id (task- and eight letters and digits). The id
you write on a new task is a name that holds inside this document only, so
that depends_on can point at it; the answer says which id each name got. In
the same way task-<requirement id> names the task of a requirement listed in
the document. An id of a task that is in the plan means that task.

Under a name of your own, a title that a task already has (ignoring case and
outer spaces, as roady add does) is that task: it is edited like one named by
its id, and the answer says it was there already. So sending the same document
again changes nothing. A task renamed in the meantime is not found by its old
title, which then adds a task.

Reads FILE (or --file FILE), or stdin when no file is given. On stdin it gives
up when nothing arrives within a minute; - as the file waits as long as it
takes:

  roady capture plan.yaml

  roady capture <<'EOF'
  features:
    - id: invoices
      title: Invoice generation
      requirements:
        - id: seq-numbers
          title: Sequential gap-free invoice numbers per year
          priority: high
          check:
            run: go test ./internal/invoice -run TestNumbering
  tasks:
    - id: migration
      title: Migrate existing invoice numbers
      requirement: seq-numbers
      depends_on: [task-seq-numbers]
    - id: docs
      title: Document the numbering scheme
      feature_id: invoices
      depends_on: [migration]
  EOF

To defer a task, submit the new depends_on lists for both the deferred task
and any tasks that should stop waiting for it in the same capture. Use
--reason to record why the dependencies changed.

Planning kept in prose — a decisions log, open threads, a status page — is
for a model to read. --from-notes prints a prompt with those notes and the
capture format; your model answers with the document, which you capture:

  roady capture --from-notes memory/decisions.md --from-notes memory/open-threads.md`,
	RunE: func(cmd *cobra.Command, args []string) error {
		root, err := getProjectRoot()
		if err != nil {
			return fmt.Errorf("resolve project path: %w", err)
		}
		if len(captureNotes) > 0 {
			return notesPrompt(cmd, root)
		}
		source := captureFile
		if len(args) > 0 {
			source = args[0]
		}
		raw, err := readCaptureInput(cmd, source)
		if err != nil {
			return err
		}
		doc, err := parseCaptureDoc(raw)
		if err != nil {
			return err
		}

		ws, err := planStoreFor(root)
		if err != nil {
			return err
		}
		svc := application.NewCaptureService(ws.Repo, ws.Audit)
		actor := resolveCurrentOwner(gitConfigUserName)
		if actor == "" {
			actor = "unknown-human"
		}
		result, err := svc.Capture(doc, application.CaptureOptions{
			Actor: actor, DryRun: captureDryRun, Origin: planning.OriginHuman,
			AllowCheckChange: captureChecks, Note: strings.TrimSpace(captureReason), CreateLabels: captureCreate,
		})
		if err != nil {
			return MapError(fmt.Errorf("capture failed: %w", err))
		}
		if captureJSON {
			enc := json.NewEncoder(cmd.OutOrStdout())
			enc.SetIndent("", "  ")
			if err := enc.Encode(result); err != nil {
				return err
			}
		} else {
			printCaptureResult(cmd.OutOrStdout(), result)
		}
		if len(result.Rejected) > 0 {
			os.Exit(1)
		}
		return nil
	},
}

// parseCaptureDoc accepts YAML or JSON; JSON is valid YAML, so one decoder
// covers both. Unknown fields are refused, so a misspelt key is reported
// rather than silently dropped.
func parseCaptureDoc(raw []byte) (application.CaptureDoc, error) {
	var doc application.CaptureDoc
	if len(strings.TrimSpace(string(raw))) == 0 {
		return doc, fmt.Errorf("nothing to capture: provide YAML or JSON in a file or on stdin")
	}
	dec := yaml.NewDecoder(strings.NewReader(string(raw)))
	dec.KnownFields(true)
	if err := dec.Decode(&doc); err != nil {
		return doc, fmt.Errorf("parse capture document: %w", explainCaptureError(err))
	}
	return doc, nil
}

// printExisting says which entries were tasks already, and under what names.
func printExisting(w io.Writer, r *application.CaptureResult) {
	for _, id := range r.Existing {
		var names []string
		for name, taken := range r.IDs {
			if taken == id && !strings.Contains(name, "#") {
				names = append(names, name)
			}
		}
		slices.Sort(names)
		text := planning.Ref(id, r.Titles[id]) + " was there already"
		if len(names) > 0 {
			text += " (" + strings.Join(names, ", ") + " in this capture)"
		}
		_, _ = fmt.Fprintf(w, "  = %s\n", text)
	}
}

func printCaptureResult(w io.Writer, r *application.CaptureResult) {
	defer printExisting(w, r)
	switch {
	case len(r.Rejected) > 0:
		_, _ = fmt.Fprintln(w, "Nothing written: the capture was rejected.")
		for _, rej := range r.Rejected {
			_, _ = fmt.Fprintf(w, "  ✗ %s: %s\n", planning.Annotate(rej.Item, r.Titles), rej.Reason)
		}
		return
	case !r.Changed():
		_, _ = fmt.Fprintf(w, "No changes (%d item(s) already as captured).\n", r.Unchanged)
		return
	case r.DryRun:
		_, _ = fmt.Fprintln(w, "Dry run — nothing written. Would apply:")
	default:
		_, _ = fmt.Fprintln(w, "Captured:")
	}
	names := map[string]string{} // task id -> the name the capture gave it
	for name, id := range r.IDs {
		if !strings.Contains(name, "#") { // a step of a plan file has no name of its own
			names["task:"+id] = name
		}
	}
	line := func(sign, item string) {
		text := planning.Annotate(item, r.Titles)
		if name := names[item]; name != "" && sign == "+" {
			text += " (" + name + " in this capture)"
		}
		_, _ = fmt.Fprintf(w, "  %s %s\n", sign, text)
	}
	for _, c := range r.Created {
		line("+", c)
	}
	for _, u := range r.Updated {
		line("~", u)
	}
	if r.DryRun && len(r.IDs) > 0 {
		_, _ = fmt.Fprintln(w, "  (new tasks get their ids when they are written)")
	}
	if r.Unchanged > 0 {
		_, _ = fmt.Fprintf(w, "  (%d unchanged)\n", r.Unchanged)
	}
	if r.PlanApproval != "" {
		_, _ = fmt.Fprintf(w, "Plan %s: %s", r.PlanID, r.PlanApproval)
		if r.ApprovalReason != "" {
			_, _ = fmt.Fprintf(w, " (%s)", r.ApprovalReason)
		}
		_, _ = fmt.Fprintln(w)
	}
}

func init() {
	captureCmd.Flags().StringVarP(&captureFile, "file", "f", "", "The capture document; the same as naming FILE")
	captureCmd.Flags().BoolVar(&captureDryRun, "dry-run", false, "Report what would change without writing")
	captureCmd.Flags().BoolVar(&captureCreate, "create-labels", false, "Define labels the project does not have yet instead of refusing them")
	captureCmd.Flags().BoolVar(&captureJSON, "json", false, "Print the result as JSON")
	captureCmd.Flags().StringVar(&captureReason, "reason", "", "Record why the plan changed in its audit history")
	captureCmd.Flags().StringSliceVar(&captureNotes, "from-notes", nil, "Print a prompt that turns these markdown notes (files or a directory) into a capture document; writes nothing")
	captureCmd.Flags().BoolVar(&captureChecks, "change-checks", false, "Allow removing or changing the acceptance check of work already started (reopens done tasks; recorded as an override)")
	RootCmd.AddCommand(captureCmd)
}

// notesPrompt prints the request that turns planning notes into a capture
// document. Nothing is written: the caller's model answers, and the answer
// is captured like any other document.
func notesPrompt(cmd *cobra.Command, root string) error {
	notes, err := application.ReadNotes(root, captureNotes)
	if err != nil {
		return err
	}
	services, err := loadServicesForCurrentDir()
	if err != nil {
		return err
	}
	req, err := services.Prompt.NotesToCapture(cmd.Context(), notes)
	if err != nil {
		return MapError(err)
	}
	return printPromptRequest(req, captureJSON)
}
