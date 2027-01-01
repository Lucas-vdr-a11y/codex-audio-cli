package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/Lucas-vdr-a11y/codex-audio-cli/internal/config"
	"github.com/Lucas-vdr-a11y/codex-audio-cli/internal/errs"
	"github.com/Lucas-vdr-a11y/codex-audio-cli/internal/spec"
	"github.com/Lucas-vdr-a11y/codex-audio-cli/internal/version"
)

type meta struct {
	CLIVersion string   `json:"cli_version"`
	ElapsedMS  int64    `json:"elapsed_ms"`
	ExitCode   int      `json:"exit_code"`
	Warnings   []string `json:"warnings,omitempty"`
}

type envelope struct {
	OK      bool        `json:"ok"`
	Command string      `json:"command"`
	Data    any         `json:"data,omitempty"`
	Error   *errs.Error `json:"error,omitempty"`
	Meta    meta        `json:"meta"`
}

// Run executes one codex-audio invocation and returns the process exit code.
func Run(args []string, stdout, stderr io.Writer) int {
	start := time.Now()
	root := spec.Tree()

	inv, perr := Parse(root, args)
	if perr != nil {
		return fail(stdout, stderr, jsonRequested(args), commandGuess(root, args), perr, start)
	}

	if inv.Version {
		return ok(stdout, jsonRequested(args), "version", versionInfo(), func() string {
			if b, _ := inv.Flags["short"].(bool); b && inv.Node.Name == "version" {
				return version.String()
			}
			return version.Full()
		}, start)
	}
	if inv.Help {
		if inv.Node.Path == "" {
			writeText(stdout, rootHelp())
		} else {
			writeText(stdout, commandHelp(inv.Node))
		}
		return 0
	}

	switch inv.Node.Handler {
	case spec.HandlerVersion:
		short, _ := inv.Flags["short"].(bool)
		return ok(stdout, jsonRequested(args), "version", versionInfo(), func() string {
			if short {
				return version.String()
			}
			return version.Full()
		}, start)
	case spec.HandlerCapabilities:
		filter, _ := inv.Flags["command"].(string)
		doc, err := buildCapabilities(filter)
		if err != nil {
			return fail(stdout, stderr, jsonRequested(args), canonicalPath(inv.Node), err, start)
		}
		return ok(stdout, jsonRequested(args), canonicalPath(inv.Node), doc, func() string {
			return capabilitiesText(doc)
		}, start)
	}

	// Contract-only command: report honestly instead of faking output.
	if inv.Node.Handler == "" {
		err := errs.New(errs.NotImplemented,
			fmt.Sprintf("`codex-audio %s` is not implemented yet", inv.Path)).
			WithHint("this command is defined in the CLI contract but has no handler in this build; see `codex-audio capabilities --json` for its schema")
		err.Details = map[string]any{
			"command": canonicalPath(inv.Node),
			"status":  inv.Node.Status(),
			"spec":    "specs/cli-contract.md",
		}
		return fail(stdout, stderr, jsonRequested(args), canonicalPath(inv.Node), err, start)
	}

	cfg, cerr := config.Resolve(config.Input{Flags: inv.Flags, Provided: inv.Provided})
	if cerr != nil {
		return fail(stdout, stderr, jsonRequested(args), canonicalPath(inv.Node), cerr, start)
	}
	h, found := handlers[string(inv.Node.Handler)]
	if !found {
		err := errs.New(errs.NotImplemented,
			fmt.Sprintf("`codex-audio %s` has no registered handler", inv.Path))
		return fail(stdout, stderr, jsonRequested(args), canonicalPath(inv.Node), err, start)
	}
	ctx, cancel := context.WithTimeout(context.Background(), cfg.Timeout)
	defer cancel()
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sigCh)
	go func() {
		select {
		case <-sigCh:
			cancel()
		case <-ctx.Done():
		}
	}()
	sess := &session{inv: inv, cfg: cfg, ctx: ctx}
	data, text, herr := h(ctx, sess)
	if herr != nil {
		return fail(stdout, stderr, cfg.JSON || jsonRequested(args), canonicalPath(inv.Node), herr, start)
	}
	if text == nil {
		text = func() string { return "" }
	}
	if cfg.Quiet {
		text = func() string { return "" }
	}
	return ok(stdout, cfg.JSON || jsonRequested(args), canonicalPath(inv.Node), data, text, start)
}

func versionInfo() map[string]any {
	return map[string]any{
		"version":    version.Version,
		"commit":     version.Commit,
		"build_date": version.Date,
		"go_version": runtime.Version(),
		"os":         runtime.GOOS,
		"arch":       runtime.GOARCH,
	}
}

func ok(stdout io.Writer, jsonMode bool, command string, data any, text func() string, start time.Time) int {
	if jsonMode {
		writeJSON(stdout, envelope{
			OK:      true,
			Command: command,
			Data:    data,
			Meta:    meta{CLIVersion: version.Version, ElapsedMS: time.Since(start).Milliseconds(), ExitCode: 0},
		})
		return 0
	}
	writeText(stdout, text())
	return 0
}

func fail(stdout, stderr io.Writer, jsonMode bool, command string, e error, start time.Time) int {
	var se *errs.Error
	if !errors.As(e, &se) {
		se = errs.Wrap(errs.Internal, e.Error(), e)
	}
	if se.Code == errs.Usage && se.Hint == "" {
		se.Hint = "run `codex-audio --help` for usage, or `codex-audio capabilities --json` for the full parameter schema"
	}
	code := se.ExitCode()
	if jsonMode {
		writeJSON(stdout, envelope{
			OK:      false,
			Command: command,
			Error:   se,
			Meta:    meta{CLIVersion: version.Version, ElapsedMS: time.Since(start).Milliseconds(), ExitCode: code},
		})
		return code
	}
	fmt.Fprintf(stderr, "error: %s: %s\n", se.Code, se.Message)
	if se.Hint != "" {
		fmt.Fprintf(stderr, "hint: %s\n", se.Hint)
	}
	return code
}

func writeJSON(w io.Writer, v any) {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func writeText(w io.Writer, s string) {
	if !strings.HasSuffix(s, "\n") {
		s += "\n"
	}
	_, _ = io.WriteString(w, s)
}

// jsonRequested lets error reporting honour --json even when parsing failed.
func jsonRequested(args []string) bool {
	for _, a := range args {
		if a == "--json" {
			return true
		}
		if strings.HasPrefix(a, "--json=") {
			return strings.TrimPrefix(a, "--json=") != "false" && strings.TrimPrefix(a, "--json=") != "0"
		}
	}
	switch os.Getenv("CODEX_AUDIO_JSON") {
	case "1", "true", "TRUE", "yes":
		return true
	}
	return false
}

// commandGuess reconstructs the deepest known command path from raw args, for
// error envelopes when Parse could not produce an invocation.
func commandGuess(root *spec.Command, args []string) string {
	node := root
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			continue
		}
		child := findChild(node, a)
		if child == nil {
			break
		}
		node = child
	}
	return canonicalPath(node)
}

func canonicalPath(c *spec.Command) string {
	if c == nil || c.Path == "" {
		return "codex-audio"
	}
	return strings.ReplaceAll(c.Path, " ", ".")
}
