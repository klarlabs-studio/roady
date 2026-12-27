package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/spf13/cobra"
)

// stdinPatience is how long capture waits for the first byte on a stdin
// nobody asked for by name. An agent's shell leaves stdin open and silent, and
// a command that forgot its file then waited for ever.
var stdinPatience = time.Minute

const captureCalls = "roady capture FILE, or roady capture - to read stdin for as long as it takes"

// captureArgs allows one document from one place.
func captureArgs(cmd *cobra.Command, args []string) error {
	if len(args) == 0 {
		return nil
	}
	if len(captureNotes) > 0 {
		return fmt.Errorf("unexpected %q: give each notes file its own --from-notes", args[0])
	}
	if len(args) > 1 {
		return fmt.Errorf("capture reads one document, got %d: %q", len(args), args)
	}
	if captureFile != "" {
		return fmt.Errorf("two documents given, %q and --file %q: capture reads one", args[0], captureFile)
	}
	return nil
}

// readCaptureInput reads the document from the named file, or from stdin when
// the name is empty or "-".
func readCaptureInput(cmd *cobra.Command, name string) ([]byte, error) {
	switch name {
	case "-":
		return readAllCapture(cmd.InOrStdin())
	case "":
		return readUnnamedStdin(cmd.InOrStdin())
	}
	raw, err := os.ReadFile(name) // #nosec G304 -- user-named input file
	if err != nil {
		return nil, fmt.Errorf("read capture: %w", err)
	}
	return raw, nil
}

func readAllCapture(in io.Reader) ([]byte, error) {
	raw, err := io.ReadAll(in)
	if err != nil {
		return nil, fmt.Errorf("read capture: %w", err)
	}
	return raw, nil
}

func readUnnamedStdin(in io.Reader) ([]byte, error) {
	if in == os.Stdin && stdinIsTTY() {
		return nil, errors.New("nothing to capture: use " + captureCalls)
	}
	buffered := bufio.NewReader(in)
	first := make(chan error, 1)
	go func() {
		_, err := buffered.Peek(1)
		first <- err
	}()
	select {
	case err := <-first:
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("read capture: %w", err)
		}
		return readAllCapture(buffered)
	case <-time.After(stdinPatience):
		// The reader above stays blocked; the process ends with this error.
		return nil, fmt.Errorf("nothing arrived on stdin in %s: use %s", stdinPatience, captureCalls)
	}
}
