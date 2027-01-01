package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Lucas-vdr-a11y/codex-audio-cli/internal/spec"
	"github.com/Lucas-vdr-a11y/codex-audio-cli/internal/version"
)

func run(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errBuf bytes.Buffer
	code = Run(args, &out, &errBuf)
	return code, out.String(), errBuf.String()
}

type jsonEnvelope struct {
	OK      bool           `json:"ok"`
	Command string         `json:"command"`
	Data    map[string]any `json:"data"`
	Error   *struct {
		Code      string         `json:"code"`
		Message   string         `json:"message"`
		Hint      string         `json:"hint"`
		Retryable bool           `json:"retryable"`
		Details   map[string]any `json:"details"`
	} `json:"error"`
	Meta struct {
		CLIVersion string `json:"cli_version"`
		ExitCode   int    `json:"exit_code"`
	} `json:"meta"`
}

func decode(t *testing.T, s string) jsonEnvelope {
	t.Helper()
	var e jsonEnvelope
	if err := json.Unmarshal([]byte(s), &e); err != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", err, s)
	}
	return e
}

func TestVersionFlag(t *testing.T) {
	code, out, errOut := run(t, "--version")
	if code != 0 || errOut != "" {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
	if !strings.Contains(out, version.Version) {
		t.Fatalf("version output %q does not contain %q", out, version.Version)
	}
}

func TestVersionCommandJSON(t *testing.T) {
	code, out, errOut := run(t, "version", "--json")
	if code != 0 || errOut != "" {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
	e := decode(t, out)
	if !e.OK || e.Command != "version" {
		t.Fatalf("unexpected envelope: %+v", e)
	}
	if e.Data["version"] != version.Version {
		t.Fatalf("data.version = %v", e.Data["version"])
	}
}

func TestRootHelp(t *testing.T) {
	for _, args := range [][]string{{"--help"}, {}, {"-h"}} {
		code, out, _ := run(t, args...)
		if code != 0 {
			t.Fatalf("%v: code=%d", args, code)
		}
		for _, want := range []string{"USAGE", "COMMANDS", "GLOBAL FLAGS", "EXIT CODES", "capabilities --json"} {
			if !strings.Contains(out, want) {
				t.Errorf("%v: root help missing %q", args, want)
			}
		}
	}
}

func TestEveryCommandHelp(t *testing.T) {
	root := spec.Tree()
	spec.Walk(root, func(c *spec.Command) {
		if c == root {
			return
		}
		args := append(strings.Fields(c.Path), "--help")
		code, out, _ := run(t, args...)
		if code != 0 {
			t.Errorf("%s --help exited %d", c.Path, code)
		}
		if !strings.Contains(out, "USAGE") || !strings.Contains(out, "codex-audio "+c.Path) {
			t.Errorf("%s --help missing usage line:\n%s", c.Path, out)
		}
	})
}

func TestCapabilitiesJSON(t *testing.T) {
	code, out, errOut := run(t, "capabilities", "--json")
	if code != 0 || errOut != "" {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
	var doc struct {
		SchemaVersion string `json:"schema_version"`
		GlobalFlags   []struct {
			Name string `json:"name"`
		} `json:"global_flags"`
		Commands []struct {
			Path   string `json:"path"`
			Status string `json:"status"`
			Flags  []struct {
				Name     string   `json:"name"`
				Type     string   `json:"type"`
				Enum     []string `json:"enum"`
				Required bool     `json:"required"`
			} `json:"flags"`
			Output string `json:"output"`
		} `json:"commands"`
		ExitCodes  []map[string]any `json:"exit_codes"`
		ErrorCodes map[string]struct {
			ExitCode  int  `json:"exit_code"`
			Retryable bool `json:"retryable"`
		} `json:"error_codes"`
		Config struct {
			ResolutionOrder []string `json:"resolution_order"`
		} `json:"config"`
		OutputSchemas map[string]any `json:"output_schemas"`
	}
	// The envelope wraps the capability document under data.
	e := decode(t, out)
	if !e.OK || e.Command != "capabilities" {
		t.Fatalf("unexpected envelope: %+v", e)
	}
	raw, _ := json.Marshal(e.Data)
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("capabilities data: %v", err)
	}
	if doc.SchemaVersion == "" {
		t.Fatal("schema_version missing")
	}
	if len(doc.GlobalFlags) != len(spec.GlobalFlags) {
		t.Errorf("global flags: got %d want %d", len(doc.GlobalFlags), len(spec.GlobalFlags))
	}
	paths := map[string]bool{}
	for _, c := range doc.Commands {
		paths[c.Path] = true
		if c.Status == "" {
			t.Errorf("%s: missing status", c.Path)
		}
		if c.Output != "" {
			if _, ok := doc.OutputSchemas[c.Output]; !ok {
				t.Errorf("%s: output schema %q missing from output_schemas", c.Path, c.Output)
			}
		}
		if c.Path == "sound generate" {
			found := false
			for _, f := range c.Flags {
				if f.Name == "type" && f.Required && f.Type == "enum" && strings.Join(f.Enum, ",") == "music,sfx,ambience,speech" {
					found = true
				}
			}
			if !found {
				t.Errorf("sound generate --type not described correctly: %+v", c.Flags)
			}
		}
	}
	for _, want := range []string{"sound generate", "sound continue", "sound status", "sound get", "sound download", "sound history", "voices design", "voices list", "voices get", "voices preview", "voices save", "voices search", "sections", "transcript", "usage", "auth status", "capabilities", "version"} {
		if !paths[want] {
			t.Errorf("capabilities missing command %q", want)
		}
	}
	if len(doc.ExitCodes) == 0 || len(doc.ErrorCodes) == 0 {
		t.Error("exit_codes or error_codes empty")
	}
	if len(doc.Config.ResolutionOrder) != 4 {
		t.Errorf("config resolution order: %v", doc.Config.ResolutionOrder)
	}
}

func TestCapabilitiesFilter(t *testing.T) {
	code, out, _ := run(t, "capabilities", "--json", "--command", "sound generate")
	if code != 0 {
		t.Fatalf("code=%d", code)
	}
	e := decode(t, out)
	cmds, _ := e.Data["commands"].([]any)
	if len(cmds) != 1 {
		t.Fatalf("expected only sound generate, got %d commands", len(cmds))
	}
	code, out, _ = run(t, "capabilities", "--json", "--command", "nope")
	if code != 2 {
		t.Fatalf("unknown path should be usage error, got code=%d out=%s", code, out)
	}
}

func TestCapabilitiesText(t *testing.T) {
	code, out, _ := run(t, "capabilities")
	if code != 0 || !strings.Contains(out, "capabilities --json") {
		t.Fatalf("code=%d out=%q", code, out)
	}
}

func TestAuthStatusMissingFile(t *testing.T) {
	code, out, errOut := run(t, "auth", "status", "--auth-file", "/tmp/codex-audio-does-not-exist.json", "--json")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if errOut != "" {
		t.Errorf("JSON mode must not write to stderr, got %q", errOut)
	}
	e := decode(t, out)
	if !e.OK || e.Command != "auth.status" {
		t.Fatalf("unexpected envelope: %+v", e)
	}
	if e.Data["authenticated"] != false || e.Data["auth_file_exists"] != false {
		t.Fatalf("missing auth file should report unauthenticated: %+v", e.Data)
	}
	if e.Meta.ExitCode != 0 {
		t.Errorf("meta.exit_code = %d, want 0", e.Meta.ExitCode)
	}

	code, out, errOut = run(t, "auth", "status", "--auth-file", "/tmp/codex-audio-does-not-exist.json")
	if code != 0 || errOut != "" || !strings.Contains(out, "authenticated: false") {
		t.Fatalf("text mode: code=%d stderr=%q stdout=%q", code, errOut, out)
	}
}

func TestEveryLeafCommandHasHandler(t *testing.T) {
	root := spec.Tree()
	checked := 0
	spec.Walk(root, func(c *spec.Command) {
		if len(c.Subcommands) > 0 {
			return
		}
		if c.Handler == "" {
			t.Errorf("%s has no handler", c.Path)
			return
		}
		if c.Status() != "implemented" {
			t.Errorf("%s status = %q, want implemented", c.Path, c.Status())
		}
		if strings.HasPrefix(string(c.Handler), "builtin.") {
			checked++
			return
		}
		if _, ok := handlers[string(c.Handler)]; !ok {
			t.Errorf("%s handler %q is not registered", c.Path, c.Handler)
		}
		checked++
	})
	if checked < 16 {
		t.Fatalf("only checked %d commands", checked)
	}
}

func TestUsageErrors(t *testing.T) {
	cases := [][]string{
		{"bogus"},
		{"sound", "bogus"},
		{"sound", "generate", "--type", "music"}, // missing prompt
		{"sound", "generate", "--type", "rap", "--prompt", "x"}, // bad enum
		{"sound", "generate", "--type", "music", "--prompt"},    // missing value
		{"sound", "generate", "--type", "music", "--prompt", "x", "--nope"},
		{"sound", "status"},           // missing positional
		{"sound", "status", "a", "b"}, // extra positional
		{"sound", "generate", "--type", "music", "--set", "oops"},
		{"--timeout", "soon", "sound", "status", "x"},
	}
	for _, args := range cases {
		code, out, _ := run(t, append(args, "--json")...)
		if code != 2 {
			t.Errorf("%v: exit=%d want 2 (stdout=%s)", args, code, out)
			continue
		}
		e := decode(t, out)
		if e.OK || e.Error == nil || e.Error.Code != "usage_error" || e.Error.Retryable {
			t.Errorf("%v: envelope %+v", args, e)
		}
		if e.Error.Hint == "" {
			t.Errorf("%v: usage error should carry a hint", args)
		}
	}
}

func TestAliasesResolve(t *testing.T) {
	code, out, _ := run(t, "sound", "extend", "--help")
	if code != 0 || !strings.Contains(out, "codex-audio sound continue") {
		t.Fatalf("extend alias: code=%d out=%q", code, out)
	}
	code, out, _ = run(t, "sound", "search", "--help")
	if code != 0 || !strings.Contains(out, "codex-audio sound history") {
		t.Fatalf("search alias: code=%d out=%q", code, out)
	}
}

func TestGlobalFlagsAfterCommand(t *testing.T) {
	code, out, _ := run(t, "auth", "status", "--auth-file", "/tmp/none.json", "--timeout", "30s", "--json")
	if code != 0 {
		t.Fatalf("exit=%d out=%s", code, out)
	}
	code, out, errOut := run(t, "--json", "auth", "status", "--auth-file", "/tmp/none.json")
	if code != 0 || errOut != "" {
		t.Fatalf("global flag before command: exit=%d stderr=%q", code, errOut)
	}
	decode(t, out)
}

func TestQuietDoesNotSuppressErrors(t *testing.T) {
	code, _, errOut := run(t, "--quiet", "sound", "status")
	if code != 2 || !strings.Contains(errOut, "usage_error") {
		t.Fatalf("exit=%d stderr=%q", code, errOut)
	}
}

func TestSpeechVoiceHintUsesRealFlag(t *testing.T) {
	code, out, _ := run(t, "sound", "generate", "--type", "speech", "--prompt", "hello", "--json")
	if code != 2 {
		t.Fatalf("exit=%d want 2 (stdout=%s)", code, out)
	}
	e := decode(t, out)
	if e.Error == nil || e.Error.Hint == "" {
		t.Fatalf("expected a hint, got %+v", e.Error)
	}
	if strings.Contains(e.Error.Hint, "--service") {
		t.Errorf("hint suggests a non-existent flag: %q", e.Error.Hint)
	}
	if !strings.Contains(e.Error.Hint, "voices list --source service --json") {
		t.Errorf("hint = %q", e.Error.Hint)
	}
}
