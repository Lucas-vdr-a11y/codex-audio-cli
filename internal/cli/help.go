package cli

import (
	"fmt"
	"strings"

	"github.com/Lucas-vdr-a11y/codex-audio-cli/internal/errs"
	"github.com/Lucas-vdr-a11y/codex-audio-cli/internal/spec"
	"github.com/Lucas-vdr-a11y/codex-audio-cli/internal/version"
)

func rootHelp() string {
	var b strings.Builder
	root := spec.Tree()
	fmt.Fprintf(&b, "codex-audio %s — %s\n\n", version.String(), root.Summary)
	fmt.Fprintf(&b, "%s\n\n", wrap(root.Description, 96, ""))

	b.WriteString("USAGE\n")
	b.WriteString("  codex-audio <command> [subcommand] [flags]\n")
	b.WriteString("  codex-audio --help | --version\n\n")

	b.WriteString("COMMANDS\n")
	type row struct{ left, right string }
	var rows []row
	var collect func(c *spec.Command)
	collect = func(c *spec.Command) {
		for _, sub := range c.Subcommands {
			if len(sub.Subcommands) > 0 {
				rows = append(rows, row{sub.Path, sub.Summary})
				collect(sub)
			} else {
				rows = append(rows, row{sub.Path, sub.Summary})
			}
		}
	}
	collect(root)
	width := 0
	for _, r := range rows {
		if len(r.left) > width {
			width = len(r.left)
		}
	}
	for _, r := range rows {
		fmt.Fprintf(&b, "  %-*s  %s\n", width, r.left, r.right)
	}
	b.WriteString("\n")

	b.WriteString("GLOBAL FLAGS (accepted by every command, before or after the command name)\n")
	b.WriteString(renderFlags(spec.GlobalFlags, false))
	b.WriteString("\nDISCOVERY\n")
	b.WriteString("  codex-audio capabilities --json        complete machine-readable contract\n")
	b.WriteString("  codex-audio <command> --help           help for one command\n\n")

	b.WriteString("EXIT CODES\n")
	for _, row := range errs.ExitCodes() {
		fmt.Fprintf(&b, "  %-3d %-18s %s\n", row.ExitCode, row.Name, row.Meaning)
	}
	b.WriteString("\nWith --json every result, success or failure, is one JSON envelope on stdout; stderr stays empty.\n")
	return b.String()
}

func commandHelp(c *spec.Command) string {
	var b strings.Builder
	fmt.Fprintf(&b, "codex-audio %s — %s\n\n", c.Path, c.Summary)
	if c.Description != "" {
		b.WriteString(wrap(c.Description, 96, ""))
		b.WriteString("\n\n")
	}

	b.WriteString("USAGE\n  ")
	b.WriteString(usageLine(c))
	b.WriteString("\n\n")

	if len(c.Args) > 0 {
		b.WriteString("ARGUMENTS\n")
		for _, a := range c.Args {
			req := ""
			if a.Required {
				req = " (required)"
			}
			fmt.Fprintf(&b, "  <%s>%s\n      %s\n", a.Name, req, a.Description)
		}
		b.WriteString("\n")
	}

	if len(c.Subcommands) > 0 {
		b.WriteString("SUBCOMMANDS\n")
		width := 0
		for _, sub := range c.Subcommands {
			if len(sub.Name) > width {
				width = len(sub.Name)
			}
		}
		for _, sub := range c.Subcommands {
			fmt.Fprintf(&b, "  %-*s  %s\n", width, sub.Name, sub.Summary)
		}
		b.WriteString("\n")
	}

	if len(c.Flags) > 0 {
		b.WriteString("FLAGS\n")
		b.WriteString(renderFlags(c.Flags, true))
		b.WriteString("\n")
	}

	b.WriteString("GLOBAL FLAGS\n")
	b.WriteString(renderFlags(spec.GlobalFlags, false))
	b.WriteString("\n")

	if c.Output != "" {
		fmt.Fprintf(&b, "OUTPUT (--json data schema)\n  %s — see `codex-audio capabilities --json` → output_schemas.%s\n\n", c.Output, c.Output)
	}

	b.WriteString("STATUS\n")
	switch c.Status() {
	case "implemented":
		b.WriteString("  implemented\n")
	case "group":
		b.WriteString("  group — run a subcommand, or see SUBCOMMANDS above\n")
	default:
		b.WriteString("  planned — part of the v0.1 contract, backend not wired yet; returns not_implemented (exit 3)\n")
	}
	fmt.Fprintf(&b, "  network: %s   mutates remote state: %s   writes local files: %s\n", yesNo(c.Network), yesNo(c.Mutates), yesNo(c.WritesFiles))

	if len(c.Aliases) > 0 {
		fmt.Fprintf(&b, "\nALIASES\n  %s\n", strings.Join(c.Aliases, ", "))
	}
	return b.String()
}

func usageLine(c *spec.Command) string {
	if len(c.Subcommands) > 0 && c.Handler == "" {
		if c.Path == "" {
			return "codex-audio <command> [subcommand] [flags]"
		}
		return fmt.Sprintf("codex-audio %s <subcommand> [flags]", c.Path)
	}
	parts := []string{"codex-audio", c.Path}
	for _, f := range c.Flags {
		if f.Required {
			parts = append(parts, "--"+f.Name, flagPlaceholder(f))
		}
	}
	parts = append(parts, "[flags]")
	for _, a := range c.Args {
		parts = append(parts, "<"+a.Name+">")
	}
	return strings.Join(parts, " ")
}

func flagPlaceholder(f spec.Flag) string {
	if f.Kind == spec.KindBool {
		return ""
	}
	if len(f.Enum) > 0 {
		return "<" + strings.Join(f.Enum, "|") + ">"
	}
	return "<" + string(f.Kind) + ">"
}

func renderFlags(flags []spec.Flag, markRequired bool) string {
	type line struct{ left, right string }
	lines := make([]line, 0, len(flags))
	width := 0
	for _, f := range flags {
		left := "  "
		if f.Short != "" {
			left += "-" + f.Short + ", "
		} else {
			left += "    "
		}
		left += "--" + f.Name
		if ph := flagPlaceholder(f); ph != "" {
			left += " " + ph
		}
		right := f.Description
		var notes []string
		if markRequired && f.Required {
			notes = append(notes, "required")
		}
		if f.Repeatable {
			notes = append(notes, "repeatable")
		}
		if f.Default != nil {
			notes = append(notes, fmt.Sprintf("default: %v", f.Default))
		}
		if len(notes) > 0 {
			right += " (" + strings.Join(notes, ", ") + ")"
		}
		if len(left) > width {
			width = len(left)
		}
		lines = append(lines, line{left, right})
	}
	var b strings.Builder
	for _, l := range lines {
		fmt.Fprintf(&b, "%-*s  %s\n", width, l.left, l.right)
	}
	return b.String()
}

func wrap(s string, width int, indent string) string {
	if s == "" {
		return ""
	}
	words := strings.Fields(s)
	var b strings.Builder
	lineLen := 0
	for i, w := range words {
		if i > 0 && lineLen+1+len(w) > width {
			b.WriteString("\n" + indent)
			lineLen = 0
		} else if i > 0 {
			b.WriteString(" ")
			lineLen++
		}
		b.WriteString(w)
		lineLen += len(w)
	}
	return b.String()
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}
