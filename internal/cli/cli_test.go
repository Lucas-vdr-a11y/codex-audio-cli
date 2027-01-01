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

func TestAuthStatusNotImplemented(t *testing.T) {
	code, out, errOut := run(t, "auth", "status", "--json")
	if code != 3 {
		t.Fatalf("exit code = %d, want 3", code)
	}
	if errOut != "" {
		t.Errorf("JSON mode must not write to stderr, got %q", errOut)
	}
	e := decode(t, out)
	if e.OK || e.Command != "auth.status" || e.Error == nil {
		t.Fatalf("unexpected envelope: %+v", e)
	}
	if e.Error.Code != "not_implemented" || e.Error.Retryable || e.Error.Hint == "" {
		t.Fatalf("unexpected error body: %+v", e.Error)
	}
	if e.Meta.ExitCode != 3 {
		t.Errorf("meta.exit_code = %d, want 3", e.Meta.ExitCode)
	}

	code, out, errOut = run(t, "auth", "status")
	if code != 3 || out != "" {
		t.Fatalf("text mode: code=%d stdout=%q", code, out)
	}
	if !strings.Contains(errOut, "not_implemented") {
		t.Fatalf("stderr = %q", errOut)
	}
}

func TestAllPlannedCommandsReportNotImplemented(t *testing.T) {
	root := spec.Tree()
	checked := 0
	spec.Walk(root, func(c *spec.Command) {
		if c.Status() != "planned" {
			return
		}
		args := append(strings.Fields(c.Path), "--json")
		if c.Path == "sound generate" {
			args = append(args, "--prompt", "x")
		}
		for _, a := range c.Args {
			if a.Required {
				args = append(args, "test-id")
			}
		}
		for _, f := range c.Flags {
			if !f.Required {
				continue
			}
			switch f.Kind {
			case spec.KindEnum:
				args = append(args, "--"+f.Name, f.Enum[0])
			case spec.KindInt, spec.KindFloat:
				args = append(args, "--"+f.Name, "1")
			case spec.KindBool:
				args = append(args, "--"+f.Name)
			default:
				args = append(args, "--"+f.Name, "x")
			}
		}
		code, out, errOut := run(t, args...)
		if code != 3 {
			t.Errorf("%v: exit=%d stderr=%q stdout=%s", args, code, errOut, out)
			return
		}
		e := decode(t, out)
		if e.OK || e.Error == nil || e.Error.Code != "not_implemented" {
			t.Errorf("%v: unexpected envelope %+v", args, e)
		}
		checked++
	})
	if checked < 15 {
		t.Fatalf("only checked %d planned commands", checked)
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
	code, out, _ = run(t, "sound", "search", "--json")
	if code != 3 {
		t.Fatalf("search alias: code=%d", code)
	}
	e := decode(t, out)
	if e.Command != "sound.history" {
		t.Fatalf("search alias mapped to %q", e.Command)
	}
}

func TestGlobalFlagsAfterCommand(t *testing.T) {
	code, out, _ := run(t, "auth", "status", "--auth-file", "/tmp/none.json", "--timeout", "30s", "--json")
	if code != 3 {
		t.Fatalf("exit=%d out=%s", code, out)
	}
	code, out, errOut := run(t, "--json", "auth", "status")
	if code != 3 || errOut != "" {
		t.Fatalf("global flag before command: exit=%d stderr=%q", code, errOut)
	}
	decode(t, out)
}

func TestQuietDoesNotSuppressErrors(t *testing.T) {
	code, _, errOut := run(t, "--quiet", "auth", "status")
	if code != 3 || !strings.Contains(errOut, "not_implemented") {
		t.Fatalf("exit=%d stderr=%q", code, errOut)
	}
}
