package spec

import (
	"strings"
	"testing"
	"time"
)

func TestTreeIntegrity(t *testing.T) {
	root := Tree()
	seen := map[string]bool{}
	var paths []string

	Walk(root, func(c *Command) {
		if c == root {
			return
		}
		if c.Name == "" || c.Path == "" {
			t.Fatalf("command with empty name or path: %+v", c)
		}
		if seen[c.Path] {
			t.Fatalf("duplicate command path %q", c.Path)
		}
		seen[c.Path] = true
		paths = append(paths, c.Path)

		if c.Summary == "" {
			t.Errorf("%s: empty summary", c.Path)
		}
		if len(c.Subcommands) == 0 && c.Handler == "" && c.Output == "" {
			t.Errorf("%s: leaf command without output schema", c.Path)
		}
		if c.Output != "" {
			if _, ok := OutputSchemas[c.Output]; !ok {
				t.Errorf("%s: output schema %q not defined", c.Path, c.Output)
			}
		}

		flagNames := map[string]bool{}
		for _, g := range GlobalFlags {
			flagNames[g.Name] = true
		}
		for _, f := range c.Flags {
			if flagNames[f.Name] {
				t.Errorf("%s: flag %q shadows a global flag", c.Path, f.Name)
			}
			flagNames[f.Name] = true
			if f.Description == "" {
				t.Errorf("%s: flag --%s has no description", c.Path, f.Name)
			}
			switch f.Kind {
			case KindEnum:
				if len(f.Enum) < 2 {
					t.Errorf("%s: enum flag --%s needs at least two values", c.Path, f.Name)
				}
				if d, ok := f.Default.(string); ok && d != "" {
					if !contains(f.Enum, d) {
						t.Errorf("%s: default %q of enum flag --%s is not in the enum", c.Path, d, f.Name)
					}
				}
			case KindBool, KindString, KindInt, KindFloat, KindDuration, KindPath, KindStringArray:
			default:
				t.Errorf("%s: flag --%s has unknown kind %q", c.Path, f.Name, f.Kind)
			}
			if f.Kind == KindDuration {
				if d, ok := f.Default.(string); ok {
					if _, err := time.ParseDuration(d); err != nil {
						t.Errorf("%s: flag --%s has unparsable duration default %q", c.Path, f.Name, d)
					}
				}
			}
		}

		for _, alias := range c.Aliases {
			if strings.Contains(alias, " ") {
				t.Errorf("%s: alias %q must be a single token", c.Path, alias)
			}
		}
	})

	for _, want := range []string{
		"version", "capabilities",
		"auth status",
		"sound generate", "sound continue", "sound status", "sound get", "sound download", "sound history",
		"voices design", "voices list", "voices get", "voices preview", "voices save", "voices search",
		"sections", "transcript", "usage",
	} {
		if !seen[want] {
			t.Errorf("contract command %q missing from tree", want)
		}
	}
	if len(paths) == 0 {
		t.Fatal("no commands")
	}
}

func TestGenerateContract(t *testing.T) {
	root := Tree()
	var gen *Command
	Walk(root, func(c *Command) {
		if c.Path == "sound generate" {
			gen = c
		}
	})
	if gen == nil {
		t.Fatal("sound generate missing")
	}
	flags := map[string]Flag{}
	for _, f := range gen.Flags {
		flags[f.Name] = f
	}
	typ, ok := flags["type"]
	if !ok || !typ.Required || typ.Kind != KindEnum {
		t.Fatalf("--type must be a required enum, got %+v", typ)
	}
	want := []string{"music", "sfx", "ambience", "speech"}
	if strings.Join(typ.Enum, ",") != strings.Join(want, ",") {
		t.Fatalf("--type enum = %v, want %v", typ.Enum, want)
	}
	for _, name := range []string{"prompt", "prompt-file", "duration", "format", "voice", "instrumental", "language", "no-wait", "set"} {
		if _, ok := flags[name]; !ok {
			t.Errorf("sound generate is missing contract flag --%s", name)
		}
	}
}

func TestGlobalFlagsContract(t *testing.T) {
	names := map[string]bool{}
	for _, f := range GlobalFlags {
		names[f.Name] = true
	}
	for _, want := range []string{"json", "quiet", "out", "auth-file", "api-base", "timeout", "help", "version"} {
		if !names[want] {
			t.Errorf("global flag --%s missing", want)
		}
	}
}

func TestConfigModel(t *testing.T) {
	cfg := Config()
	if len(cfg.ResolutionOrder) != 4 {
		t.Fatalf("resolution order should have 4 layers, got %d", len(cfg.ResolutionOrder))
	}
	for _, k := range []string{"CODEX_AUDIO_AUTH_FILE", "CODEX_AUDIO_API_BASE", "CODEX_AUDIO_TIMEOUT"} {
		if _, ok := cfg.Env[k]; !ok {
			t.Errorf("env var %s not documented in config model", k)
		}
	}
}

func contains(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}
