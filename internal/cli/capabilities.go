package cli

import (
	"fmt"
	"sort"
	"strings"

	"github.com/Lucas-vdr-a11y/codex-audio-cli/internal/errs"
	"github.com/Lucas-vdr-a11y/codex-audio-cli/internal/spec"
	"github.com/Lucas-vdr-a11y/codex-audio-cli/internal/version"
)

const capabilitiesSchemaVersion = "1.0"

type cliInfo struct {
	Name        string `json:"name"`
	Version     string `json:"version"`
	Commit      string `json:"commit"`
	BuildDate   string `json:"build_date"`
	Description string `json:"description"`
}

type commandDoc struct {
	Path           string      `json:"path"`
	Kind           string      `json:"kind"`
	Status         string      `json:"status"`
	Summary        string      `json:"summary"`
	Description    string      `json:"description,omitempty"`
	Aliases        []string    `json:"aliases,omitempty"`
	Args           []spec.Arg  `json:"args,omitempty"`
	Flags          []spec.Flag `json:"flags,omitempty"`
	Subcommands    []string    `json:"subcommands,omitempty"`
	Output         string      `json:"output,omitempty"`
	Example        string      `json:"example,omitempty"`
	Network        bool        `json:"network"`
	Mutates        bool        `json:"mutates"`
	WritesFiles    bool        `json:"writes_files"`
	FlagsInherited string      `json:"flags_inherited_from"`
}

type envelopeDoc struct {
	Success map[string]any `json:"success"`
	Error   map[string]any `json:"error"`
	Notes   []string       `json:"notes"`
}

type capabilitiesDoc struct {
	SchemaVersion string             `json:"schema_version"`
	CLI           cliInfo            `json:"cli"`
	GlobalFlags   []spec.Flag        `json:"global_flags"`
	Commands      []commandDoc       `json:"commands"`
	Envelopes     envelopeDoc        `json:"envelopes"`
	ExitCodes     []errs.ExitCodeRow `json:"exit_codes"`
	ErrorCodes    map[string]any     `json:"error_codes"`
	Config        spec.ConfigModel   `json:"config"`
	Auth          map[string]any     `json:"auth"`
	OutputSchemas map[string]any     `json:"output_schemas"`
}

var examples = map[string]string{
	"sound generate": `codex-audio sound generate --type music --prompt "warm lo-fi piano loop, 60 bpm" --duration 30 --out ./audio --json`,
	"sound continue": `codex-audio sound continue <id> --prompt "bigger drums" --json`,
	"sound status":   `codex-audio sound status <id> --json`,
	"sound get":      `codex-audio sound get <id> --json`,
	"sound download": `codex-audio sound download <id> --out ./audio --json`,
	"sound history":  `codex-audio sound history --query "piano" --limit 10 --json`,
	"voices design":  `codex-audio voices design --prompt "warm Dutch male narrator, 40s" --name narrator --save --json`,
	"voices list":    `codex-audio voices list --limit 20 --json`,
	"voices preview": `codex-audio voices preview <id> --text "Hallo, dit is een test." --out ./audio --json`,
	"voices save":    `codex-audio voices save <id> --name narrator --json`,
	"voices search":  `codex-audio voices search --query "female english" --json`,
	"sections":       `codex-audio sections <id> --json`,
	"transcript":     `codex-audio transcript <id> --words --json`,
	"usage":          `codex-audio usage --json`,
	"auth status":    `codex-audio auth status --json`,
	"capabilities":   `codex-audio capabilities --json`,
	"version":        `codex-audio version --json`,
}

func buildCapabilities(filter string) (*capabilitiesDoc, error) {
	root := spec.Tree()
	doc := &capabilitiesDoc{
		SchemaVersion: capabilitiesSchemaVersion,
		CLI: cliInfo{
			Name:        "codex-audio",
			Version:     version.Version,
			Commit:      version.Commit,
			BuildDate:   version.Date,
			Description: root.Summary,
		},
		GlobalFlags:   spec.GlobalFlags,
		ExitCodes:     errs.ExitCodes(),
		ErrorCodes:    errorCodeDocs(),
		Config:        spec.Config(),
		Auth:          spec.AuthModel(),
		OutputSchemas: spec.OutputSchemas,
		Envelopes: envelopeDoc{
			Success: map[string]any{
				"ok":      map[string]any{"type": "boolean", "const": true},
				"command": map[string]any{"type": "string", "description": "Canonical command path, e.g. sound.generate."},
				"data":    map[string]any{"type": "object", "description": "Command result. Schema name is listed per command under output and in output_schemas."},
				"meta": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"cli_version": map[string]any{"type": "string"},
						"elapsed_ms":  map[string]any{"type": "integer"},
						"exit_code":   map[string]any{"type": "integer"},
						"warnings":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					},
				},
			},
			Error: map[string]any{
				"ok":      map[string]any{"type": "boolean", "const": false},
				"command": map[string]any{"type": "string", "description": "Command path that failed, or the best parse of the requested path."},
				"error": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"code":      map[string]any{"type": "string"},
						"message":   map[string]any{"type": "string"},
						"hint":      map[string]any{"type": "string"},
						"retryable": map[string]any{"type": "boolean"},
						"details":   map[string]any{"type": "object"},
					},
					"required": []string{"code", "message", "retryable"},
				},
				"meta": map[string]any{"type": "object"},
			},
			Notes: []string{
				"With --json the envelope is the only thing written to stdout, for both success and failure.",
				"Exit code equals meta.exit_code and is never 0 when ok is false.",
				"Human (non-JSON) mode writes success text to stdout and `error: <code>: <message>` plus optional hint to stderr.",
				"data is always present on success (an empty object for commands with no payload).",
			},
		},
	}

	cmdPath := strings.TrimSpace(filter)
	var walk func(c *spec.Command)
	walk = func(c *spec.Command) {
		for _, sub := range c.Subcommands {
			if sub.Path != "" {
				doc.Commands = append(doc.Commands, commandDocFrom(sub))
			}
			walk(sub)
		}
	}
	walk(root)

	if cmdPath != "" {
		var matched []commandDoc
		for _, c := range doc.Commands {
			if c.Path == cmdPath || strings.HasPrefix(c.Path, cmdPath+" ") {
				matched = append(matched, c)
			}
		}
		if len(matched) == 0 {
			known := make([]string, 0, len(doc.Commands))
			for _, c := range doc.Commands {
				if c.Kind == "command" || c.Kind == "group" {
					known = append(known, c.Path)
				}
			}
			sort.Strings(known)
			return nil, errs.New(errs.Usage, fmt.Sprintf("unknown command path %q", cmdPath)).
				WithHint("known paths: " + strings.Join(known, ", "))
		}
		doc.Commands = matched
	}
	return doc, nil
}

func commandDocFrom(c *spec.Command) commandDoc {
	kind := "command"
	if c.Status() == "group" {
		kind = "group"
	}
	subs := make([]string, 0, len(c.Subcommands))
	for _, s := range c.Subcommands {
		subs = append(subs, s.Name)
	}
	return commandDoc{
		Path:           c.Path,
		Kind:           kind,
		Status:         c.Status(),
		Summary:        c.Summary,
		Description:    c.Description,
		Aliases:        c.Aliases,
		Args:           c.Args,
		Flags:          c.Flags,
		Subcommands:    subs,
		Output:         c.Output,
		Example:        examples[c.Path],
		Network:        c.Network,
		Mutates:        c.Mutates,
		WritesFiles:    c.WritesFiles,
		FlagsInherited: "global_flags",
	}
}

func errorCodeDocs() map[string]any {
	retry := errs.RetryableByCode()
	descriptions := map[errs.Code]string{
		errs.Internal:          "unexpected internal failure; a bug in the CLI",
		errs.Usage:             "invalid command line: unknown command or flag, missing or invalid argument, bad --set",
		errs.NotImplemented:    "command exists in the contract but is not wired up in this build yet",
		errs.AuthMissing:       "no Codex auth file, or no usable token inside it",
		errs.AuthExpired:       "access token expired and could not be used as-is",
		errs.AuthInvalid:       "auth file unreadable or malformed, or the service rejected the token as invalid",
		errs.AuthRefreshFailed: "token refresh was attempted and failed; a fresh `codex login` is needed",
		errs.PermissionDenied:  "credentials are valid but the account or plan may not use this feature (HTTP 403)",
		errs.NotFound:          "generation, voice or other resource id does not exist (HTTP 404)",
		errs.RateLimited:       "throttled or out of allowance (HTTP 429); retry later",
		errs.Network:           "DNS, TLS or connection failure before a complete response",
		errs.Timeout:           "the command or a request exceeded --timeout",
		errs.Service:           "backend error (HTTP 5xx) or an error payload from the service",
		errs.GenerationFailed:  "the generation itself failed on the service side (status failed)",
		errs.Protocol:          "the backend response did not match the known shape; the service may have changed",
		errs.Conflict:          "the action conflicts with current state (job not finished, file exists without --force)",
		errs.Interrupted:       "aborted by SIGINT or SIGTERM",
	}
	out := make(map[string]any, len(descriptions))
	for code, desc := range descriptions {
		out[string(code)] = map[string]any{
			"exit_code": errs.ExitCode(code),
			"retryable": retry[string(code)],
			"message":   desc,
		}
	}
	return out
}

func capabilitiesText(doc *capabilitiesDoc) string {
	var b strings.Builder
	fmt.Fprintf(&b, "codex-audio capabilities (contract schema %s, cli %s)\n\n", doc.SchemaVersion, doc.CLI.Version)
	b.WriteString("Commands:\n")
	for _, c := range doc.Commands {
		if c.Kind == "group" {
			continue
		}
		fmt.Fprintf(&b, "  %-18s %-11s %s\n", c.Path, c.Status, c.Summary)
	}
	b.WriteString("\nRun `codex-audio capabilities --json` for the full machine-readable contract:\ncommands, flags, output schemas, envelopes, exit codes, error codes, config and auth model.\n")
	return b.String()
}
