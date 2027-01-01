package cli

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/Lucas-vdr-a11y/codex-audio-cli/internal/errs"
	"github.com/Lucas-vdr-a11y/codex-audio-cli/internal/spec"
)

// Invocation is the result of parsing a command line against the spec tree.
type Invocation struct {
	Node        *spec.Command
	Path        string
	Flags       map[string]any
	Positionals []string
	Provided    map[string]bool
	Help        bool
	Version     bool
}

// Parse walks args against the spec tree, collecting global and
// command-specific flags. Global flags may appear anywhere; command flags must
// follow their command.
func Parse(root *spec.Command, args []string) (*Invocation, error) {
	inv := &Invocation{
		Node:     root,
		Path:     "",
		Flags:    map[string]any{},
		Provided: map[string]bool{},
	}
	applyDefaults(inv, spec.GlobalFlags)
	applyDefaults(inv, root.Flags)

	node := root
	positionalOnly := false
	i := 0
	for i < len(args) {
		a := args[i]
		i++

		if !positionalOnly && a == "--" {
			positionalOnly = true
			continue
		}

		if !positionalOnly && (strings.HasPrefix(a, "-") && len(a) > 1) {
			name, raw, hasVal := splitFlag(a)
			if name == "h" || name == "help" {
				inv.Help = true
				continue
			}
			f, global := lookupFlag(node, name)
			if f == nil {
				return nil, errs.New(errs.Usage, fmt.Sprintf("unknown flag %q for %s", a, displayPath(node))).
					WithHint(fmt.Sprintf("run `codex-audio %s--help` to see the accepted flags", prefix(node)))
			}
			if f.Kind == spec.KindBool {
				v := true
				if hasVal {
					b, err := strconv.ParseBool(raw)
					if err != nil {
						return nil, errs.New(errs.Usage, fmt.Sprintf("flag --%s expects true or false, got %q", f.Name, raw))
					}
					v = b
				}
				inv.Flags[f.Name] = v
				inv.Provided[f.Name] = true
				if f.Name == "help" {
					inv.Help = v
				}
				if f.Name == "version" {
					inv.Version = v
				}
				continue
			}
			if !hasVal {
				if i >= len(args) || (strings.HasPrefix(args[i], "-") && len(args[i]) > 1) {
					return nil, errs.New(errs.Usage, fmt.Sprintf("flag --%s requires a value", f.Name)).
						WithHint("pass it as --" + f.Name + "=value or --" + f.Name + " value")
				}
				raw = args[i]
				i++
			}
			if err := setValue(inv, f, raw, global); err != nil {
				return nil, err
			}
			continue
		}

		if !positionalOnly {
			if child := findChild(node, a); child != nil {
				node = child
				applyDefaults(inv, node.Flags)
				continue
			}
			if isGroup(node) {
				return nil, errs.New(errs.Usage, fmt.Sprintf("unknown command %q for %s", a, displayPath(node))).
					WithHint("available commands: " + childNames(node) + "; run `codex-audio --help` or `codex-audio capabilities --json`")
			}
		}
		if isGroup(node) {
			return nil, errs.New(errs.Usage, fmt.Sprintf("unexpected argument %q before a subcommand", a))
		}
		inv.Positionals = append(inv.Positionals, a)
		continue
	}

	inv.Node = node
	inv.Path = node.Path

	if inv.Help || inv.Version {
		return inv, nil
	}
	if isGroup(inv.Node) {
		// A command group reached without a subcommand renders its help.
		inv.Help = true
		return inv, nil
	}

	if err := validate(inv); err != nil {
		return nil, err
	}
	return inv, nil
}

func applyDefaults(inv *Invocation, flags []spec.Flag) {
	for _, f := range flags {
		if _, ok := inv.Flags[f.Name]; ok {
			continue
		}
		switch f.Kind {
		case spec.KindStringArray:
			inv.Flags[f.Name] = []string{}
		default:
			if f.Default != nil {
				inv.Flags[f.Name] = f.Default
			}
		}
	}
}

func splitFlag(a string) (name, value string, hasValue bool) {
	if strings.HasPrefix(a, "--") {
		name = a[2:]
	} else {
		name = a[1:]
	}
	if k := strings.IndexByte(name, '='); k >= 0 {
		return name[:k], name[k+1:], true
	}
	return name, "", false
}

func lookupFlag(node *spec.Command, name string) (*spec.Flag, bool) {
	for i := range spec.GlobalFlags {
		f := &spec.GlobalFlags[i]
		if f.Name == name || (f.Short != "" && f.Short == name) {
			return f, true
		}
	}
	for i := range node.Flags {
		f := &node.Flags[i]
		if f.Name == name || (f.Short != "" && f.Short == name) {
			return f, false
		}
	}
	return nil, false
}

func setValue(inv *Invocation, f *spec.Flag, raw string, global bool) error {
	var val any
	switch f.Kind {
	case spec.KindInt:
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return errs.New(errs.Usage, fmt.Sprintf("flag --%s expects an integer, got %q", f.Name, raw))
		}
		val = n
	case spec.KindFloat:
		n, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return errs.New(errs.Usage, fmt.Sprintf("flag --%s expects a number, got %q", f.Name, raw))
		}
		val = n
	case spec.KindDuration:
		d, err := time.ParseDuration(raw)
		if err != nil || d <= 0 {
			return errs.New(errs.Usage, fmt.Sprintf("flag --%s expects a positive duration such as 30s or 5m, got %q", f.Name, raw))
		}
		val = raw
	case spec.KindEnum:
		ok := false
		for _, e := range f.Enum {
			if e == raw {
				ok = true
				break
			}
		}
		if !ok {
			return errs.New(errs.Usage, fmt.Sprintf("flag --%s must be one of %s, got %q", f.Name, strings.Join(f.Enum, "|"), raw)).
				WithHint("see `codex-audio capabilities --json` for enumerated values")
		}
		val = raw
	case spec.KindStringArray:
		if f.Name == "set" && (!strings.Contains(raw, "=") || strings.HasPrefix(raw, "=")) {
			return errs.New(errs.Usage, fmt.Sprintf("--set expects key=value, got %q", raw))
		}
		cur, _ := inv.Flags[f.Name].([]string)
		inv.Flags[f.Name] = append(cur, raw)
		inv.Provided[f.Name] = true
		return nil
	default:
		val = raw
	}
	inv.Flags[f.Name] = val
	inv.Provided[f.Name] = true
	return nil
}

func validate(inv *Invocation) error {
	node := inv.Node
	for _, f := range node.Flags {
		if f.Required && !inv.Provided[f.Name] {
			return errs.New(errs.Usage, fmt.Sprintf("%s requires --%s", displayPath(node), f.Name)).
				WithHint(fmt.Sprintf("run `codex-audio %s--help`", prefix(node)))
		}
	}
	required := 0
	for _, a := range node.Args {
		if a.Required {
			required++
		}
	}
	if len(inv.Positionals) < required {
		missing := node.Args[len(inv.Positionals)].Name
		return errs.New(errs.Usage, fmt.Sprintf("%s requires the argument <%s>", displayPath(node), missing)).
			WithHint(fmt.Sprintf("run `codex-audio %s--help`", prefix(node)))
	}
	if len(inv.Positionals) > len(node.Args) {
		return errs.New(errs.Usage, fmt.Sprintf("unexpected argument %q for %s", inv.Positionals[len(node.Args)], displayPath(node))).
			WithHint(fmt.Sprintf("run `codex-audio %s--help`", prefix(node)))
	}
	if node.Name == "generate" {
		if inv.Provided["prompt"] && inv.Provided["prompt-file"] {
			return errs.New(errs.Usage, "use either --prompt or --prompt-file, not both")
		}
		if !inv.Provided["prompt"] && !inv.Provided["prompt-file"] {
			return errs.New(errs.Usage, "sound generate requires --prompt <text> or --prompt-file <path>").
				WithHint("example: codex-audio sound generate --type music --prompt \"warm lo-fi piano loop\" --json")
		}
	}
	return nil
}

func findChild(node *spec.Command, name string) *spec.Command {
	for _, c := range node.Subcommands {
		if c.Name == name {
			return c
		}
		for _, a := range c.Aliases {
			if a == name {
				return c
			}
		}
	}
	return nil
}

func isGroup(node *spec.Command) bool {
	return node.Handler == "" && len(node.Subcommands) > 0
}

func childNames(node *spec.Command) string {
	names := make([]string, 0, len(node.Subcommands))
	for _, c := range node.Subcommands {
		names = append(names, c.Name)
	}
	return strings.Join(names, ", ")
}

func displayPath(node *spec.Command) string {
	if node.Path == "" {
		return "codex-audio"
	}
	return "codex-audio " + node.Path
}

func prefix(node *spec.Command) string {
	if node.Path == "" {
		return ""
	}
	return node.Path + " "
}
