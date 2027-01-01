// Package e2e holds the opt-in live end-to-end tests. They drive the real
// codex-audio binary against the hosted Sound service and only run when
// CODEX_AUDIO_LIVE=1 is set; `go test ./...` skips every test in this package
// otherwise, so the default suite stays hermetic (no network, no credentials).
//
// Live tests use the machine's existing Codex login (~/.codex/auth.json) and
// consume real generation quota; keep the number of generation calls small.
package e2e

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	liveEnv     = "CODEX_AUDIO_LIVE"
	maxQuota    = 12
	cmdDeadline = 8 * time.Minute
)

var (
	binaryPath string
	liveHome   string
	repoRoot   string
)

func TestMain(m *testing.M) {
	if os.Getenv(liveEnv) != "1" {
		os.Exit(m.Run())
	}
	wd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(os.Stderr, "e2e: cannot get working directory: %v\n", err)
		os.Exit(1)
	}
	repoRoot = filepath.Dir(wd)
	tmp, err := os.MkdirTemp("", "codex-audio-e2e-")
	if err != nil {
		fmt.Fprintf(os.Stderr, "e2e: cannot create temp dir: %v\n", err)
		os.Exit(1)
	}
	name := "codex-audio"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	binaryPath = filepath.Join(tmp, name)
	liveHome = filepath.Join(tmp, "home")
	if err := os.MkdirAll(liveHome, 0o700); err != nil {
		fmt.Fprintf(os.Stderr, "e2e: cannot create home dir: %v\n", err)
		os.Exit(1)
	}
	build := exec.Command("go", "build", "-o", binaryPath, "./cmd/codex-audio")
	build.Dir = repoRoot
	if out, err := build.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "e2e: cannot build binary: %v\n%s\n", err, out)
		os.RemoveAll(tmp)
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(tmp)
	os.Exit(code)
}

func requireLive(t *testing.T) {
	t.Helper()
	if os.Getenv(liveEnv) != "1" {
		t.Skip("live service test; set " + liveEnv + "=1 to run")
	}
	if binaryPath == "" {
		t.Fatal("live binary was not built")
	}
}

// --- invocation and envelope helpers ---------------------------------------

type apiError struct {
	Code      string         `json:"code"`
	Message   string         `json:"message"`
	Hint      string         `json:"hint"`
	Retryable bool           `json:"retryable"`
	Details   map[string]any `json:"details"`
}

type envelope struct {
	OK      bool            `json:"ok"`
	Command string          `json:"command"`
	Data    json.RawMessage `json:"data"`
	Error   *apiError       `json:"error"`
	Meta    struct {
		CLIVersion string `json:"cli_version"`
		ElapsedMS  int64  `json:"elapsed_ms"`
		ExitCode   int    `json:"exit_code"`
	} `json:"meta"`
}

// runCLI runs the binary with --json. The hosted service occasionally drops a
// connection to the signed result URL; the CLI reports that as a retryable
// network_error (exit 8), so the runner retries once after a short pause.
func runCLI(t *testing.T, args ...string) (string, string, int) {
	t.Helper()
	stdout, stderr, exit := runOnce(t, args...)
	if exit == 8 {
		t.Logf("retryable network error (exit 8) for %v; retrying once", args)
		time.Sleep(2 * time.Second)
		return runOnce(t, args...)
	}
	return stdout, stderr, exit
}

func runOnce(t *testing.T, args ...string) (string, string, int) {
	t.Helper()
	full := append([]string{}, args...)
	full = append(full, "--json", "--timeout", "6m")
	cmd := exec.Command(binaryPath, full...)
	cmd.Dir = repoRoot
	cmd.Env = append(os.Environ(),
		"CODEX_AUDIO_HOME="+liveHome,
		"NO_COLOR=1",
	)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	start := time.Now()
	err := cmd.Run()
	if time.Since(start) > cmdDeadline {
		t.Fatalf("command %v took longer than %s", args, cmdDeadline)
	}
	if err != nil {
		var ee *exec.ExitError
		if !errors.As(err, &ee) {
			t.Fatalf("cannot run %s %v: %v", binaryPath, args, err)
		}
		return stdout.String(), stderr.String(), ee.ExitCode()
	}
	return stdout.String(), stderr.String(), 0
}

func parseEnvelope(t *testing.T, stdout string) envelope {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(stdout))
	var e envelope
	if err := dec.Decode(&e); err != nil {
		t.Fatalf("stdout is not a JSON envelope: %v\nstdout: %s", err, stdout)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		t.Fatalf("stdout must hold exactly one JSON document, found trailing data\nstdout: %s", stdout)
	}
	return e
}

// success asserts a successful envelope (exit 0, empty stderr, matching
// command and meta.exit_code) and returns the parsed envelope.
func success(t *testing.T, stdout, stderr string, exit int, wantCommand string) envelope {
	t.Helper()
	if exit != 0 {
		t.Fatalf("want exit 0, got %d\nstdout: %s\nstderr: %s", exit, stdout, stderr)
	}
	if stderr != "" {
		t.Fatalf("--json must keep stderr empty, got: %s", stderr)
	}
	e := parseEnvelope(t, stdout)
	if !e.OK {
		t.Fatalf("want ok=true, got error envelope: %s", stdout)
	}
	if e.Error != nil {
		t.Fatalf("success envelope must not carry error: %s", stdout)
	}
	if e.Meta.ExitCode != 0 {
		t.Fatalf("meta.exit_code = %d, want 0", e.Meta.ExitCode)
	}
	if e.Command != wantCommand {
		t.Fatalf("command = %q, want %q", e.Command, wantCommand)
	}
	if len(e.Data) == 0 || string(e.Data) == "null" {
		t.Fatalf("success envelope must carry data: %s", stdout)
	}
	if e.Meta.CLIVersion == "" {
		t.Fatal("meta.cli_version is empty")
	}
	return e
}

// failure asserts a failure envelope with the expected exit code and error code.
func failure(t *testing.T, stdout, stderr string, exit int, wantExit int, wantCode string) envelope {
	t.Helper()
	if exit != wantExit {
		t.Fatalf("want exit %d (%s), got %d\nstdout: %s\nstderr: %s", wantExit, wantCode, exit, stdout, stderr)
	}
	if stderr != "" {
		t.Fatalf("--json must keep stderr empty on failure, got: %s", stderr)
	}
	e := parseEnvelope(t, stdout)
	if e.OK {
		t.Fatalf("failure envelope must have ok=false: %s", stdout)
	}
	if e.Error == nil {
		t.Fatalf("failure envelope must carry error: %s", stdout)
	}
	if e.Error.Code != wantCode {
		t.Fatalf("error.code = %q, want %q (%s)", e.Error.Code, wantCode, stdout)
	}
	if e.Error.Message == "" {
		t.Fatal("error.message is empty")
	}
	if e.Meta.ExitCode != wantExit {
		t.Fatalf("meta.exit_code = %d, want %d", e.Meta.ExitCode, wantExit)
	}
	if len(e.Data) != 0 {
		t.Fatalf("failure envelope must not carry data: %s", stdout)
	}
	return e
}

func decodeData(t *testing.T, raw json.RawMessage, v any) {
	t.Helper()
	if err := json.Unmarshal(raw, v); err != nil {
		t.Fatalf("cannot decode data: %v\nraw: %s", err, raw)
	}
}

// --- domain shapes ----------------------------------------------------------

type generationFile struct {
	Path            string   `json:"path"`
	Format          string   `json:"format"`
	Bytes           int64    `json:"bytes"`
	DurationSeconds *float64 `json:"duration_seconds"`
}

type generation struct {
	ID              string           `json:"id"`
	Type            string           `json:"type"`
	Status          string           `json:"status"`
	Prompt          string           `json:"prompt"`
	ParentID        string           `json:"parent_id"`
	CreatedAt       string           `json:"created_at"`
	CompletedAt     string           `json:"completed_at"`
	DurationSeconds *float64         `json:"duration_seconds"`
	Format          string           `json:"format"`
	Voice           string           `json:"voice"`
	Instrumental    *bool            `json:"instrumental"`
	Language        string           `json:"language"`
	Seed            *int64           `json:"seed"`
	Params          map[string]any   `json:"params"`
	Files           []generationFile `json:"files"`
}

type voice struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Source      string `json:"source"`
	Description string `json:"description"`
}

type voiceList struct {
	Items      []voice `json:"items"`
	NextCursor *string `json:"next_cursor"`
}

type downloadResult struct {
	ID     string `json:"id"`
	Path   string `json:"path"`
	Bytes  int64  `json:"bytes"`
	Format string `json:"format"`
}

var (
	idPattern    = regexp.MustCompile(`^(?:audiogen|ag)_[0-9a-f]{32}$`)
	voicePattern = regexp.MustCompile(`^voice_[A-Za-z0-9_-]+$`)
)

// --- quota accounting --------------------------------------------------------

var quota = struct {
	sync.Mutex
	calls int
}{}

func countQuota(t *testing.T) {
	t.Helper()
	quota.Lock()
	defer quota.Unlock()
	quota.calls++
	if quota.calls > maxQuota {
		t.Fatalf("live suite exceeded its %d-call generation budget (call %d)", maxQuota, quota.calls)
	}
}

// --- WAV validation ----------------------------------------------------------

const (
	wavSampleRate   = 48000
	wavChannels     = 2
	wavBits         = 16
	wavBytesPerSec  = wavSampleRate * wavChannels * wavBits / 8
	wavHeaderLength = 44
)

type wavInfo struct {
	format   uint16
	channels uint16
	rate     uint32
	bits     uint16
	seconds  float64
}

// parseWAV parses the RIFF/WAVE container and returns its format and duration.
func parseWAV(t *testing.T, path string) wavInfo {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("cannot read WAV %s: %v", path, err)
	}
	if len(raw) < wavHeaderLength {
		t.Fatalf("%s is %d bytes, too small for a WAV", path, len(raw))
	}
	if string(raw[0:4]) != "RIFF" || string(raw[8:12]) != "WAVE" {
		t.Fatalf("%s is not a RIFF/WAVE file (head %q)", path, raw[:12])
	}
	var (
		haveFmt  bool
		haveData bool
		format   uint16
		channels uint16
		rate     uint32
		bits     uint16
		dataSize uint32
	)
	off := 12
	for off+8 <= len(raw) {
		id := string(raw[off : off+4])
		size := int(binary.LittleEndian.Uint32(raw[off+4 : off+8]))
		body := off + 8
		if body+size > len(raw) {
			t.Fatalf("%s: chunk %q claims %d bytes past end of file", path, id, size)
		}
		switch id {
		case "fmt ":
			if size < 16 {
				t.Fatalf("%s: fmt chunk is %d bytes", path, size)
			}
			format = binary.LittleEndian.Uint16(raw[body : body+2])
			channels = binary.LittleEndian.Uint16(raw[body+2 : body+4])
			rate = binary.LittleEndian.Uint32(raw[body+4 : body+8])
			bits = binary.LittleEndian.Uint16(raw[body+14 : body+16])
			haveFmt = true
		case "data":
			dataSize = uint32(size)
			haveData = true
		}
		off = body + size
		if size%2 == 1 {
			off++
		}
	}
	if !haveFmt || !haveData {
		t.Fatalf("%s: missing fmt (%t) or data (%t) chunk", path, haveFmt, haveData)
	}
	if channels == 0 || rate == 0 || bits == 0 {
		t.Fatalf("%s: incomplete fmt chunk (channels %d, rate %d, bits %d)", path, channels, rate, bits)
	}
	if dataSize == 0 {
		t.Fatalf("%s: empty audio data", path)
	}
	bytesPerSecond := float64(rate) * float64(channels) * float64(bits) / 8
	return wavInfo{format: format, channels: channels, rate: rate, bits: bits, seconds: float64(dataSize) / bytesPerSecond}
}

// checkWAV asserts a generated clip is the Sound service's 48 kHz stereo PCM16.
func checkWAV(t *testing.T, path string) wavInfo {
	t.Helper()
	info := parseWAV(t, path)
	if info.format != 1 {
		t.Fatalf("%s: audio format %d, want 1 (PCM)", path, info.format)
	}
	if info.channels != wavChannels {
		t.Fatalf("%s: channels = %d, want %d", path, info.channels, wavChannels)
	}
	if info.rate != wavSampleRate {
		t.Fatalf("%s: sample rate = %d, want %d", path, info.rate, wavSampleRate)
	}
	if info.bits != wavBits {
		t.Fatalf("%s: bits per sample = %d, want %d", path, info.bits, wavBits)
	}
	return info
}

// checkVoicePreviewWAV asserts a voice preview is a valid 48 kHz WAV. The
// service's VoiceCaster previews are 32-bit float (format 3) mono while
// generated speech is 16-bit PCM stereo, so both encodings are accepted.
func checkVoicePreviewWAV(t *testing.T, path string) wavInfo {
	t.Helper()
	info := parseWAV(t, path)
	switch info.format {
	case 1, 3:
	default:
		t.Fatalf("%s: audio format %d, want 1 (PCM) or 3 (IEEE float)", path, info.format)
	}
	if info.channels < 1 || info.channels > 2 {
		t.Fatalf("%s: channels = %d, want 1 or 2", path, info.channels)
	}
	if info.rate != wavSampleRate {
		t.Fatalf("%s: sample rate = %d, want %d", path, info.rate, wavSampleRate)
	}
	if info.bits != 16 && info.bits != 32 {
		t.Fatalf("%s: bits per sample = %d, want 16 or 32", path, info.bits)
	}
	return info
}

func checkDuration(t *testing.T, path string, wantSeconds float64) {
	t.Helper()
	got := checkWAV(t, path).seconds
	if math.Abs(got-wantSeconds) > 0.15 {
		t.Fatalf("%s: duration %.3fs, want %.1fs", path, got, wantSeconds)
	}
}

func checkFileSize(t *testing.T, path string, wantBytes int64) {
	t.Helper()
	st, err := os.Stat(path)
	if err != nil {
		t.Fatalf("cannot stat %s: %v", path, err)
	}
	if st.Size() != wantBytes {
		t.Fatalf("%s: size %d bytes, want %d", path, st.Size(), wantBytes)
	}
}

// checkGenerationFiles asserts the recorded WAV and .dat paths exist, match
// their reported sizes, and that the WAV is valid with the expected duration.
func checkGenerationFiles(t *testing.T, g generation, wantSeconds float64, outDir string) {
	t.Helper()
	var wavPath, datPath string
	var wavBytes, datBytes int64
	for _, f := range g.Files {
		lower := strings.ToLower(f.Path)
		switch {
		case strings.HasSuffix(lower, ".wav"):
			wavPath, wavBytes = f.Path, f.Bytes
		case strings.HasSuffix(lower, ".dat"):
			datPath, datBytes = f.Path, f.Bytes
		}
	}
	if wavPath == "" {
		t.Fatalf("generation %s has no downloaded WAV path in files: %+v", g.ID, g.Files)
	}
	if outDir != "" && !strings.HasPrefix(wavPath, outDir) {
		t.Fatalf("WAV %q was not written under --out %s", wavPath, outDir)
	}
	checkFileSize(t, wavPath, wavBytes)
	if wantSeconds > 0 {
		checkDuration(t, wavPath, wantSeconds)
	} else {
		checkWAV(t, wavPath)
	}
	if datPath == "" {
		t.Fatalf("generation %s has no downloaded .dat continuation file in files: %+v", g.ID, g.Files)
	}
	if !strings.HasSuffix(datPath, ".dat") {
		t.Fatalf("continuation path %q does not end in .dat", datPath)
	}
	checkFileSize(t, datPath, datBytes)
	if datBytes == 0 {
		t.Fatalf("continuation file %s is empty", datPath)
	}
}

// --- tests -------------------------------------------------------------------

func TestAuthStatus(t *testing.T) {
	requireLive(t)
	stdout, stderr, exit := runCLI(t, "auth", "status")
	e := success(t, stdout, stderr, exit, "auth.status")
	var d struct {
		Authenticated  bool   `json:"authenticated"`
		AuthFile       string `json:"auth_file"`
		AuthFileExists bool   `json:"auth_file_exists"`
		TokenPresent   bool   `json:"token_present"`
		ExpiresAt      string `json:"expires_at"`
		Expired        *bool  `json:"expired"`
		Refreshable    bool   `json:"refreshable"`
		CanGenerate    bool   `json:"can_generate"`
		Account        struct {
			Email     string `json:"email"`
			Plan      string `json:"plan"`
			AccountID string `json:"account_id"`
		} `json:"account"`
	}
	decodeData(t, e.Data, &d)
	if !d.Authenticated || !d.TokenPresent || !d.CanGenerate {
		t.Fatalf("expected usable credentials, got %s", e.Data)
	}
	if d.AuthFile == "" || !d.AuthFileExists {
		t.Fatalf("auth file not reported: %s", e.Data)
	}
	if d.ExpiresAt != "" {
		if _, err := time.Parse(time.RFC3339, d.ExpiresAt); err != nil {
			t.Fatalf("expires_at %q is not RFC3339: %v", d.ExpiresAt, err)
		}
	}
	// Never leak the credentials the CLI just read.
	rawAuth, err := os.ReadFile(d.AuthFile)
	if err == nil {
		var authFile struct {
			Tokens struct {
				AccessToken  string `json:"access_token"`
				RefreshToken string `json:"refresh_token"`
				IDToken      string `json:"id_token"`
			} `json:"tokens"`
		}
		if json.Unmarshal(rawAuth, &authFile) == nil {
			for label, secret := range map[string]string{
				"access_token":  authFile.Tokens.AccessToken,
				"refresh_token": authFile.Tokens.RefreshToken,
				"id_token":      authFile.Tokens.IDToken,
			} {
				if len(secret) >= 16 && strings.Contains(stdout, secret) {
					t.Fatalf("auth status output leaked %s", label)
				}
			}
		}
	}
}

func TestGenerateSFX(t *testing.T) {
	requireLive(t)
	out := t.TempDir()
	prompt := "codex-audio e2e: a single crisp seagull call over calm harbor water"
	countQuota(t)
	stdout, stderr, exit := runCLI(t, "sound", "generate",
		"--type", "sfx", "--prompt", prompt, "--duration", "2", "--out", out)
	e := success(t, stdout, stderr, exit, "sound.generate")
	var g generation
	decodeData(t, e.Data, &g)
	if !idPattern.MatchString(g.ID) {
		t.Fatalf("unexpected generation id %q", g.ID)
	}
	if g.Status != "succeeded" {
		t.Fatalf("status = %q, want succeeded", g.Status)
	}
	if g.Prompt != prompt {
		t.Fatalf("prompt = %q, want %q", g.Prompt, prompt)
	}
	if g.Type != "" && g.Type != "sfx" {
		t.Fatalf("type = %q, want sfx (or empty when the service omits it)", g.Type)
	}
	checkGenerationFiles(t, g, 2, out)
	sfxID = g.ID
}

func TestGenerateMusic(t *testing.T) {
	requireLive(t)
	out := t.TempDir()
	countQuota(t)
	stdout, stderr, exit := runCLI(t, "sound", "generate",
		"--type", "music", "--prompt", "codex-audio e2e: gentle lo-fi piano loop, warm and unhurried",
		"--duration", "3", "--instrumental", "--seed", "42", "--out", out)
	e := success(t, stdout, stderr, exit, "sound.generate")
	var g generation
	decodeData(t, e.Data, &g)
	if !idPattern.MatchString(g.ID) {
		t.Fatalf("unexpected generation id %q", g.ID)
	}
	if g.Status != "succeeded" {
		t.Fatalf("status = %q, want succeeded", g.Status)
	}
	if g.Instrumental != nil && !*g.Instrumental {
		t.Fatalf("instrumental = false, want true")
	}
	if g.Seed == nil {
		t.Logf("service did not echo the seed back for %s", g.ID)
	} else if *g.Seed != 42 {
		t.Fatalf("seed = %d, want 42", *g.Seed)
	}
	checkGenerationFiles(t, g, 3, out)
	musicID = g.ID
}

func TestGenerateAmbience(t *testing.T) {
	requireLive(t)
	out := t.TempDir()
	countQuota(t)
	stdout, stderr, exit := runCLI(t, "sound", "generate",
		"--type", "ambience", "--prompt", "codex-audio e2e: rain on a tin roof at night, steady and soft",
		"--duration", "2", "--out", out)
	e := success(t, stdout, stderr, exit, "sound.generate")
	var g generation
	decodeData(t, e.Data, &g)
	if !idPattern.MatchString(g.ID) {
		t.Fatalf("unexpected generation id %q", g.ID)
	}
	if g.Status != "succeeded" {
		t.Fatalf("status = %q, want succeeded", g.Status)
	}
	checkGenerationFiles(t, g, 2, out)
	ambienceID = g.ID
}

func TestVoiceDesign(t *testing.T) {
	requireLive(t)
	countQuota(t)
	stdout, stderr, exit := runCLI(t, "voices", "design",
		"--prompt", "A warm, calm female narrator in her thirties with a neutral American accent and unhurried delivery",
		"--name", "live-e2e-voice", "--save")
	e := success(t, stdout, stderr, exit, "voices.design")
	var d struct {
		Status  string `json:"status"`
		VoiceID string `json:"voice_id"`
		Name    string `json:"name"`
		Saved   bool   `json:"saved"`
	}
	decodeData(t, e.Data, &d)
	if !voicePattern.MatchString(d.VoiceID) {
		t.Fatalf("unexpected voice id %q (%s)", d.VoiceID, e.Data)
	}
	if d.Name != "live-e2e-voice" || !d.Saved {
		t.Fatalf("voice was not saved locally: %s", e.Data)
	}
	designedVoiceID = d.VoiceID
}

func TestGenerateSpeechWithDesignedVoice(t *testing.T) {
	requireLive(t)
	if designedVoiceID == "" {
		t.Skip("depends on TestVoiceDesign")
	}
	out := t.TempDir()
	script := "Welcome aboard. The harbor is calm and the evening tide is coming in."
	countQuota(t)
	stdout, stderr, exit := runCLI(t, "sound", "generate",
		"--type", "speech", "--voice", designedVoiceID,
		"--prompt", "Speak this welcome line in a warm, calm narrator voice",
		"--duration", "4",
		"--set", `transcript=[{"text":"`+script+`","start":0,"end":4}]`,
		"--out", out)
	e := success(t, stdout, stderr, exit, "sound.generate")
	var g generation
	decodeData(t, e.Data, &g)
	if !idPattern.MatchString(g.ID) {
		t.Fatalf("unexpected generation id %q", g.ID)
	}
	if g.Status != "succeeded" {
		t.Fatalf("status = %q, want succeeded", g.Status)
	}
	if g.Voice != designedVoiceID {
		t.Fatalf("voice = %q, want %q", g.Voice, designedVoiceID)
	}
	if g.Type != "" && g.Type != "speech" {
		t.Fatalf("type = %q, want speech", g.Type)
	}
	checkGenerationFiles(t, g, 4, out)
	speechID = g.ID
}

func TestContinueFromDat(t *testing.T) {
	requireLive(t)
	if sfxID == "" {
		t.Skip("depends on TestGenerateSFX")
	}
	out := t.TempDir()
	countQuota(t)
	stdout, stderr, exit := runCLI(t, "sound", "continue", sfxID,
		"--duration", "2",
		"--prompt", "codex-audio e2e: the seagull answers once more, softer",
		"--out", out)
	e := success(t, stdout, stderr, exit, "sound.continue")
	var g generation
	decodeData(t, e.Data, &g)
	if !idPattern.MatchString(g.ID) {
		t.Fatalf("unexpected generation id %q", g.ID)
	}
	if g.ID == sfxID {
		t.Fatal("continuation returned the parent id")
	}
	if g.Status != "succeeded" {
		t.Fatalf("status = %q, want succeeded", g.Status)
	}
	if g.ParentID != sfxID {
		t.Fatalf("parent_id = %q, want %q", g.ParentID, sfxID)
	}
	checkGenerationFiles(t, g, 2, out)
	continueID = g.ID
}

func TestStatusGetDownload(t *testing.T) {
	requireLive(t)
	if sfxID == "" {
		t.Skip("depends on TestGenerateSFX")
	}

	t.Run("status", func(t *testing.T) {
		stdout, stderr, exit := runCLI(t, "sound", "status", sfxID)
		e := success(t, stdout, stderr, exit, "sound.status")
		var st struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		}
		decodeData(t, e.Data, &st)
		if st.ID != sfxID {
			t.Fatalf("id = %q, want %q", st.ID, sfxID)
		}
		if st.Status != "succeeded" {
			t.Fatalf("status = %q, want succeeded", st.Status)
		}
	})

	t.Run("get", func(t *testing.T) {
		stdout, stderr, exit := runCLI(t, "sound", "get", sfxID)
		e := success(t, stdout, stderr, exit, "sound.get")
		var g generation
		decodeData(t, e.Data, &g)
		if g.ID != sfxID || g.Status != "succeeded" {
			t.Fatalf("unexpected record: %s", e.Data)
		}
		if len(g.Files) == 0 {
			t.Fatalf("record carries no files: %s", e.Data)
		}
		if g.Params == nil {
			t.Logf("service record for %s carried no params", sfxID)
		}
	})

	t.Run("download", func(t *testing.T) {
		out := t.TempDir()
		stdout, stderr, exit := runCLI(t, "sound", "download", sfxID, "--out", out, "--force")
		e := success(t, stdout, stderr, exit, "sound.download")
		var d downloadResult
		decodeData(t, e.Data, &d)
		if d.ID != "" && d.ID != sfxID {
			t.Fatalf("id = %q, want %q", d.ID, sfxID)
		}
		if d.Path == "" {
			t.Fatal("download result has no path")
		}
		if !strings.HasPrefix(d.Path, out) {
			t.Fatalf("downloaded file %q is not under --out %s", d.Path, out)
		}
		checkFileSize(t, d.Path, d.Bytes)
		checkDuration(t, d.Path, 2)
		datPath := strings.TrimSuffix(d.Path, filepath.Ext(d.Path)) + ".dat"
		if st, err := os.Stat(datPath); err != nil || st.Size() == 0 {
			t.Fatalf("continuation file %s missing or empty: %v", datPath, err)
		}
	})

	t.Run("unknown id", func(t *testing.T) {
		stdout, stderr, exit := runCLI(t, "sound", "get", "audiogen_00000000000000000000000000000000")
		failure(t, stdout, stderr, exit, 6, "not_found")
	})
}

func TestVoicesListSearchPreviewSave(t *testing.T) {
	requireLive(t)

	var serviceVoiceID string

	t.Run("list service", func(t *testing.T) {
		stdout, stderr, exit := runCLI(t, "voices", "list", "--source", "service", "--limit", "5")
		e := success(t, stdout, stderr, exit, "voices.list")
		var page voiceList
		decodeData(t, e.Data, &page)
		if len(page.Items) == 0 {
			t.Fatalf("service voice list is empty: %s", e.Data)
		}
		if len(page.Items) > 5 {
			t.Fatalf("--limit 5 returned %d items", len(page.Items))
		}
		for _, v := range page.Items {
			if !voicePattern.MatchString(v.ID) {
				t.Fatalf("unexpected voice id %q", v.ID)
			}
		}
		serviceVoiceID = page.Items[0].ID
		serviceVoiceIsVC = strings.HasPrefix(serviceVoiceID, "voice_vc_")
	})

	t.Run("get", func(t *testing.T) {
		if serviceVoiceID == "" {
			t.Skip("depends on list service")
		}
		stdout, stderr, exit := runCLI(t, "voices", "get", serviceVoiceID)
		e := success(t, stdout, stderr, exit, "voices.get")
		var v voice
		decodeData(t, e.Data, &v)
		if v.ID != serviceVoiceID {
			t.Fatalf("id = %q, want %q", v.ID, serviceVoiceID)
		}
	})

	t.Run("search", func(t *testing.T) {
		stdout, stderr, exit := runCLI(t, "voices", "search", "--query", "narrator", "--limit", "5")
		e := success(t, stdout, stderr, exit, "voices.search")
		var page voiceList
		decodeData(t, e.Data, &page)
		if page.Items == nil {
			t.Fatalf("items must be an array, got: %s", e.Data)
		}
		if len(page.Items) > 5 {
			t.Fatalf("--limit 5 returned %d items", len(page.Items))
		}
		for _, v := range page.Items {
			blob := strings.ToLower(v.Name + " " + v.Description)
			if !strings.Contains(blob, "narrator") {
				t.Fatalf("result %q does not match the query: %+v", v.ID, v)
			}
		}
	})

	t.Run("preview service voice", func(t *testing.T) {
		if serviceVoiceID == "" {
			t.Skip("depends on list service")
		}
		out := t.TempDir()
		stdout, stderr, exit := runCLI(t, "voices", "preview", serviceVoiceID, "--out", out)
		e := success(t, stdout, stderr, exit, "voices.preview")
		var d downloadResult
		decodeData(t, e.Data, &d)
		if d.Path == "" || !strings.HasPrefix(d.Path, out) {
			t.Fatalf("preview path %q not under --out %s", d.Path, out)
		}
		checkFileSize(t, d.Path, d.Bytes)
		checkVoicePreviewWAV(t, d.Path)
		if !serviceVoiceIsVC {
			// A non-VoiceCaster id falls back to a generated speech sample,
			// which consumes generation quota.
			countQuota(t)
		}
	})

	t.Run("preview designed voice", func(t *testing.T) {
		if designedVoiceID == "" {
			t.Skip("depends on TestVoiceDesign")
		}
		out := t.TempDir()
		countQuota(t)
		stdout, stderr, exit := runCLI(t, "voices", "preview", designedVoiceID,
			"--text", "This is a short spoken preview of the designed voice.",
			"--out", out)
		e := success(t, stdout, stderr, exit, "voices.preview")
		var d downloadResult
		decodeData(t, e.Data, &d)
		if d.Path == "" || !strings.HasPrefix(d.Path, out) {
			t.Fatalf("preview path %q not under --out %s", d.Path, out)
		}
		checkFileSize(t, d.Path, d.Bytes)
		checkVoicePreviewWAV(t, d.Path)
	})

	t.Run("save", func(t *testing.T) {
		if designedVoiceID == "" {
			t.Skip("depends on TestVoiceDesign")
		}
		stdout, stderr, exit := runCLI(t, "voices", "save", designedVoiceID, "--name", "live-e2e-alias")
		e := success(t, stdout, stderr, exit, "voices.save")
		var d struct {
			Name    string `json:"name"`
			VoiceID string `json:"voice_id"`
			SavedAt string `json:"saved_at"`
		}
		decodeData(t, e.Data, &d)
		if d.Name != "live-e2e-alias" || d.VoiceID != designedVoiceID {
			t.Fatalf("unexpected save result: %s", e.Data)
		}
		if d.SavedAt == "" {
			t.Fatalf("saved_at is empty: %s", e.Data)
		}

		// Saving the same name again without --force is a conflict.
		stdout, stderr, exit = runCLI(t, "voices", "save", designedVoiceID, "--name", "live-e2e-alias")
		failure(t, stdout, stderr, exit, 11, "conflict")

		// The alias resolves through --voice on a real speech call.
		out := t.TempDir()
		countQuota(t)
		stdout, stderr, exit = runCLI(t, "sound", "generate", "--type", "speech",
			"--voice", "live-e2e-alias", "--prompt", "Say hello briefly",
			"--duration", "2",
			"--set", `transcript=[{"text":"Hello there.","start":0,"end":2}]`,
			"--out", out)
		e = success(t, stdout, stderr, exit, "sound.generate")
		var g generation
		decodeData(t, e.Data, &g)
		if g.Voice != designedVoiceID {
			t.Fatalf("alias resolved to %q, want %q", g.Voice, designedVoiceID)
		}
		checkGenerationFiles(t, g, 2, out)
	})

	t.Run("list custom includes saved voice", func(t *testing.T) {
		if designedVoiceID == "" {
			t.Skip("depends on TestVoiceDesign")
		}
		stdout, stderr, exit := runCLI(t, "voices", "list", "--source", "custom", "--limit", "20")
		e := success(t, stdout, stderr, exit, "voices.list")
		var page voiceList
		decodeData(t, e.Data, &page)
		found := false
		for _, v := range page.Items {
			if v.ID == designedVoiceID {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("custom voice %s missing from --source custom: %s", designedVoiceID, e.Data)
		}
	})
}

func TestHistory(t *testing.T) {
	requireLive(t)
	if sfxID == "" {
		t.Skip("depends on TestGenerateSFX")
	}
	stdout, stderr, exit := runCLI(t, "sound", "history", "--limit", "20")
	e := success(t, stdout, stderr, exit, "sound.history")
	var page struct {
		Items      []generation `json:"items"`
		NextCursor *string      `json:"next_cursor"`
	}
	decodeData(t, e.Data, &page)
	if page.Items == nil {
		t.Fatalf("history items must be an array: %s", e.Data)
	}
	found := false
	for _, it := range page.Items {
		if it.ID == sfxID {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("history does not include %s: %s", sfxID, e.Data)
	}

	stdout, stderr, exit = runCLI(t, "sound", "history", "--query", "codex-audio e2e", "--limit", "20")
	e = success(t, stdout, stderr, exit, "sound.history")
	page.Items = nil
	decodeData(t, e.Data, &page)
	if len(page.Items) == 0 {
		t.Fatalf("filtered history is empty: %s", e.Data)
	}
	for _, it := range page.Items {
		if !strings.Contains(strings.ToLower(it.Prompt), "codex-audio e2e") {
			t.Fatalf("history filter returned non-matching item %s: %q", it.ID, it.Prompt)
		}
	}
}

// Package-level ids shared between ordered tests in this file.
var (
	sfxID            string
	musicID          string
	ambienceID       string
	speechID         string
	continueID       string
	designedVoiceID  string
	serviceVoiceIsVC bool
)

// TestQuotaBudget runs last (tests execute in source order) and proves the live
// suite stayed inside its generation budget.
func TestQuotaBudget(t *testing.T) {
	requireLive(t)
	quota.Lock()
	defer quota.Unlock()
	if quota.calls == 0 {
		t.Fatal("no generation calls were recorded; earlier tests did not run")
	}
	if quota.calls > maxQuota {
		t.Fatalf("used %d generation calls, budget is %d", quota.calls, maxQuota)
	}
	t.Logf("live suite used %d/%d generation calls", quota.calls, maxQuota)
}
