package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Lucas-vdr-a11y/codex-audio-cli/internal/auth"
	"github.com/Lucas-vdr-a11y/codex-audio-cli/internal/config"
	"github.com/Lucas-vdr-a11y/codex-audio-cli/internal/errs"
	"github.com/Lucas-vdr-a11y/codex-audio-cli/internal/files"
	"github.com/Lucas-vdr-a11y/codex-audio-cli/internal/mcp"
	"github.com/Lucas-vdr-a11y/codex-audio-cli/internal/sound"
)

// session bundles everything a handler needs.
type session struct {
	inv *Invocation
	cfg *config.Config
	ctx context.Context
}

func (s *session) str(name string) string {
	v, _ := s.inv.Flags[name].(string)
	return v
}

func (s *session) has(name string) bool { return s.inv.Provided[name] }

func (s *session) boolf(name string) bool {
	v, _ := s.inv.Flags[name].(bool)
	return v
}

func (s *session) intf(name string) int {
	switch v := s.inv.Flags[name].(type) {
	case int64:
		return int(v)
	case int:
		return v
	}
	return 0
}

func (s *session) int64f(name string) int64 {
	switch v := s.inv.Flags[name].(type) {
	case int64:
		return v
	case int:
		return int64(v)
	}
	return 0
}

func (s *session) floatf(name string) float64 {
	if v, ok := s.inv.Flags[name].(float64); ok {
		return v
	}
	return 0
}

func (s *session) arg(i int) string {
	if i < len(s.inv.Positionals) {
		return s.inv.Positionals[i]
	}
	return ""
}

func (s *session) soundClient() *sound.Client {
	httpClient := &http.Client{}
	ac := auth.New(s.cfg.AuthFile, auth.CachePath(s.cfg.Home), &http.Client{Timeout: 45 * time.Second})
	mc := mcp.New(s.cfg.APIBase+"/ps/mcp", ac, httpClient)
	up := files.NewUploader(s.cfg.APIBase, ac, httpClient)
	c := sound.New(mc, up)
	c.Store = sound.NewStore(s.cfg.Home)
	return c
}

// handlerFunc runs one command and returns the data payload, a human-readable
// summary, or an error.
type handlerFunc func(ctx context.Context, s *session) (any, func() string, error)

var handlers = map[specHandler]handlerFunc{
	"auth.status":    handleAuthStatus,
	"sound.generate": handleSoundGenerate,
	"sound.continue": handleSoundContinue,
	"sound.status":   handleSoundStatus,
	"sound.get":      handleSoundGet,
	"sound.download": handleSoundDownload,
	"sound.history":  handleSoundHistory,
	"voices.design":  handleVoicesDesign,
	"voices.list":    handleVoicesList,
	"voices.get":     handleVoicesGet,
	"voices.preview": handleVoicesPreview,
	"voices.save":    handleVoicesSave,
	"voices.search":  handleVoicesSearch,
	"sections":       handleSections,
	"transcript":     handleTranscript,
	"usage":          handleUsage,
}

// specHandler is the handler name string from the spec tree.
type specHandler = string

func handleAuthStatus(ctx context.Context, s *session) (any, func() string, error) {
	st := auth.Inspect(s.cfg.AuthFile, time.Now())
	text := func() string {
		var b strings.Builder
		fmt.Fprintf(&b, "auth file: %s (exists: %t)\n", st.AuthFile, st.AuthFileExists)
		fmt.Fprintf(&b, "authenticated: %t\n", st.Authenticated)
		fmt.Fprintf(&b, "token present: %t\n", st.TokenPresent)
		if st.ExpiresAt != "" {
			fmt.Fprintf(&b, "expires at: %s\n", st.ExpiresAt)
		}
		if st.Expired != nil {
			fmt.Fprintf(&b, "expired: %t\n", *st.Expired)
		}
		fmt.Fprintf(&b, "refreshable: %t\n", st.Refreshable)
		fmt.Fprintf(&b, "can generate: %t\n", st.CanGenerate)
		if st.Account.Plan != "" {
			fmt.Fprintf(&b, "plan: %s\n", st.Account.Plan)
		}
		if st.Account.Email != "" {
			fmt.Fprintf(&b, "account: %s\n", st.Account.Email)
		}
		if st.Message != "" {
			fmt.Fprintf(&b, "note: %s\n", st.Message)
		}
		return b.String()
	}
	return st, text, nil
}

// --- sound generate --------------------------------------------------------

func promptFrom(s *session) (string, error) {
	if s.has("prompt") {
		p := s.str("prompt")
		if strings.TrimSpace(p) == "" {
			return "", errs.New(errs.Usage, "--prompt must not be empty")
		}
		return p, nil
	}
	path := s.str("prompt-file")
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", errs.New(errs.Usage, fmt.Sprintf("cannot read --prompt-file %s", path))
	}
	p := strings.TrimSpace(string(raw))
	if p == "" {
		return "", errs.New(errs.Usage, fmt.Sprintf("--prompt-file %s is empty", path))
	}
	return p, nil
}

func validateDuration(v float64, flag string) error {
	if math.IsNaN(v) || v < 0.1 || v > 180 {
		return errs.New(errs.Usage, fmt.Sprintf("--%s must be between 0.1 and 180 seconds, got %v", flag, v)).
			WithHint("the Sound service accepts 0.1 s steps up to 180 s")
	}
	if math.Abs(v*10-math.Round(v*10)) > 1e-6 {
		return errs.New(errs.Usage, fmt.Sprintf("--%s must be a multiple of 0.1 seconds, got %v", flag, v))
	}
	return nil
}

func validateFormat(format string) error {
	if format == "" || format == "wav" {
		return nil
	}
	return errs.New(errs.Usage, fmt.Sprintf("the Sound service returns only 48 kHz WAV; --format %s is not available", format)).
		WithHint("omit --format or pass --format wav")
}

func typeKeyword(typ string) string {
	switch typ {
	case "music":
		return "music"
	case "sfx":
		return "sound effect"
	case "ambience":
		return "ambience"
	case "speech":
		return "speech"
	}
	return ""
}

var allowedSetRoots = map[string]bool{
	"caption": true, "seconds": true, "seed": true, "transcript": true, "transcript_mode": true,
	"sections": true, "sampling": true, "retry_task_id": true, "voice_id": true, "source_state": true,
}

func applySet(args map[string]any, sets []string) error {
	grouped := map[string][]any{}
	var order []string
	for _, raw := range sets {
		eq := strings.IndexByte(raw, '=')
		if eq <= 0 {
			return errs.New(errs.Usage, fmt.Sprintf("--set expects key=value, got %q", raw))
		}
		key := strings.TrimSpace(raw[:eq])
		valStr := raw[eq+1:]
		parts := strings.Split(key, ".")
		if !allowedSetRoots[parts[0]] {
			return errs.New(errs.Usage, fmt.Sprintf("--set key %q is not a Sound service parameter", key)).
				WithHint("accepted keys: caption.description, caption.genres, caption.keywords, caption.instruments, caption.language, seconds, seed, transcript, transcript_mode, sections, sampling, retry_task_id")
		}
		var val any
		if err := json.Unmarshal([]byte(valStr), &val); err != nil {
			val = valStr
		}
		if _, seen := grouped[key]; !seen {
			order = append(order, key)
		}
		grouped[key] = append(grouped[key], val)
	}
	for _, key := range order {
		vals := grouped[key]
		var v any
		if len(vals) == 1 {
			v = vals[0]
		} else {
			arr := make([]any, 0, len(vals))
			arr = append(arr, vals...)
			v = arr
		}
		parts := strings.Split(key, ".")
		cur := args
		for i := 0; i < len(parts)-1; i++ {
			next, ok := cur[parts[i]].(map[string]any)
			if !ok {
				next = map[string]any{}
				cur[parts[i]] = next
			}
			cur = next
		}
		cur[parts[len(parts)-1]] = v
	}
	return nil
}

func buildBaseArgs(prompt, typ string, s *session) (map[string]any, error) {
	caption := map[string]any{"description": prompt}
	if kw := typeKeyword(typ); kw != "" {
		caption["keywords"] = []string{kw}
	}
	if s.has("language") {
		caption["language"] = s.str("language")
	}
	args := map[string]any{"caption": caption}
	dur := 10.0
	if typ == "speech" {
		dur = 8
	}
	if s.has("duration") {
		dur = s.floatf("duration")
	}
	if err := validateDuration(dur, "duration"); err != nil {
		return nil, err
	}
	args["seconds"] = dur
	if s.has("seed") {
		seed := s.int64f("seed")
		if seed < 0 {
			return nil, errs.New(errs.Usage, "--seed must be a non-negative integer")
		}
		args["seed"] = seed
	}
	if err := applySet(args, s.inv.Flags["set"].([]string)); err != nil {
		return nil, err
	}
	return args, nil
}

func resolveVoiceID(s *session, raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	if strings.HasPrefix(raw, "voice_") {
		return raw, nil
	}
	voices, err := config.LoadVoices(s.cfg.Home)
	if err != nil {
		return "", err
	}
	if v, ok := voices[raw]; ok && v.VoiceID != "" {
		return v.VoiceID, nil
	}
	return "", errs.New(errs.Usage, fmt.Sprintf("no saved voice named %q", raw)).
		WithHint("pass a service voice id (voice_…) or save one first with `codex-audio voices save <id> --name " + raw + "`")
}

func handleSoundGenerate(ctx context.Context, s *session) (any, func() string, error) {
	typ := s.str("type")
	prompt, err := promptFrom(s)
	if err != nil {
		return nil, nil, err
	}
	if s.has("format") {
		if err := validateFormat(s.str("format")); err != nil {
			return nil, nil, err
		}
	}
	args, err := buildBaseArgs(prompt, typ, s)
	if err != nil {
		return nil, nil, err
	}
	caption := args["caption"].(map[string]any)
	if s.boolf("instrumental") {
		if typ != "music" {
			return nil, nil, errs.New(errs.Usage, "--instrumental only applies to --type music")
		}
		appendKeyword(caption, "instrumental")
	}
	tool := sound.ToolGenerate
	voice := ""
	if typ == "speech" {
		if !s.has("voice") {
			return nil, nil, errs.New(errs.Usage, "speech needs a voice: pass --voice <voice_id>").
				WithHint("list castable voices with `codex-audio voices list --source service --json` or design one with `codex-audio voices design`")
		}
		vid, err := resolveVoiceID(s, s.str("voice"))
		if err != nil {
			return nil, nil, err
		}
		voice = vid
		if _, ok := args["voice_id"]; !ok {
			args["voice_id"] = vid
		}
		tool = sound.ToolExtend
	} else if s.has("voice") {
		return nil, nil, errs.New(errs.Usage, "--voice only applies to --type speech").
			WithHint("use `sound continue <voice_id> --prompt ...` to speak with a voice")
	}
	client := s.soundClient()
	seed := int64(0)
	var seedPtr *int64
	if v, ok := args["seed"]; ok {
		switch n := v.(type) {
		case int64:
			seed = n
			seedPtr = &seed
		case float64:
			seed = int64(n)
			seedPtr = &seed
		}
	}
	in := sound.CreateInput{
		Tool:     tool,
		Args:     args,
		Type:     typ,
		Prompt:   prompt,
		Voice:    voice,
		NoWait:   s.boolf("no-wait"),
		Language: s.str("language"),
		Seed:     seedPtr,
	}
	if s.boolf("instrumental") {
		v := true
		in.Instrumental = &v
	}
	g, err := client.Generate(ctx, in)
	if err != nil {
		return nil, nil, err
	}
	if err := maybeDownload(ctx, client, g, s, "generate"); err != nil {
		return nil, nil, err
	}
	return g, func() string { return generationText(g) }, nil
}

func appendKeyword(caption map[string]any, kw string) {
	var kws []string
	switch v := caption["keywords"].(type) {
	case []string:
		kws = append(kws, v...)
	case []any:
		for _, x := range v {
			if str, ok := x.(string); ok {
				kws = append(kws, str)
			}
		}
	}
	for _, existing := range kws {
		if strings.EqualFold(existing, kw) {
			caption["keywords"] = kws
			return
		}
	}
	kws = append(kws, kw)
	caption["keywords"] = kws
}

func maybeDownload(ctx context.Context, client *sound.Client, g *sound.Generation, s *session, _ string) error {
	if s.boolf("no-download") || g.Status != "succeeded" {
		return nil
	}
	_, err := client.SaveGeneration(ctx, g.ID, g, s.cfg.Out, s.boolf("force"), false)
	return err
}

// --- sound continue --------------------------------------------------------

func handleSoundContinue(ctx context.Context, s *session) (any, func() string, error) {
	id := s.arg(0)
	if id == "" {
		return nil, nil, errs.New(errs.Usage, "sound continue requires a generation id or voice id")
	}
	client := s.soundClient()
	prompt := ""
	if s.has("prompt") {
		prompt = s.str("prompt")
	}
	dur := 10.0
	if s.has("duration") {
		dur = s.floatf("duration")
	}
	if err := validateDuration(dur, "duration"); err != nil {
		return nil, nil, err
	}
	if s.has("format") {
		if err := validateFormat(s.str("format")); err != nil {
			return nil, nil, err
		}
	}
	typ := ""
	voice := ""
	args := map[string]any{}
	if local, ok := sound.LookupGeneration(s.cfg.Home, id); ok {
		typ = local.Type
	}
	if strings.HasPrefix(id, "voice_") {
		if prompt == "" {
			return nil, nil, errs.New(errs.Usage, "continuing with a voice id requires --prompt <text>").
				WithHint("example: codex-audio sound continue voice_... --prompt \"[warmly] Welcome aboard.\" --json")
		}
		typ = "speech"
		voice = id
		caption := map[string]any{"description": prompt, "keywords": []string{"speech"}}
		if s.has("language") {
			caption["language"] = s.str("language")
		}
		args = map[string]any{"caption": caption, "seconds": dur, "voice_id": id}
		if err := applySet(args, s.inv.Flags["set"].([]string)); err != nil {
			return nil, nil, err
		}
		if _, ok := args["voice_id"]; !ok {
			args["voice_id"] = id
		}
	} else {
		if prompt == "" {
			prompt = "Continue the previous audio seamlessly from where it ended, keeping the same style, instruments and ambience."
		}
		if s.has("from-seconds") {
			prompt = fmt.Sprintf("%s Continue from %.1f seconds into the reference.", strings.TrimSpace(prompt), s.floatf("from-seconds"))
		}
		caption := map[string]any{"description": prompt}
		if s.has("language") {
			caption["language"] = s.str("language")
		}
		args = map[string]any{"caption": caption, "seconds": dur}
		if err := applySet(args, s.inv.Flags["set"].([]string)); err != nil {
			return nil, nil, err
		}
		state, err := fetchAndUploadState(ctx, client, id)
		if err != nil {
			return nil, nil, err
		}
		if _, ok := args["source_state"]; !ok {
			args["source_state"] = map[string]any{
				"file_id":      state.FileID,
				"download_url": state.DownloadURL,
				"file_name":    state.FileName,
				"mime_type":    state.MimeType,
			}
		}
	}
	in := sound.CreateInput{
		Tool:     sound.ToolExtend,
		Args:     args,
		Type:     typ,
		Prompt:   prompt,
		ParentID: id,
		Voice:    voice,
		NoWait:   s.boolf("no-wait"),
	}
	g, err := client.Generate(ctx, in)
	if err != nil {
		return nil, nil, err
	}
	if err := maybeDownload(ctx, client, g, s, "continue"); err != nil {
		return nil, nil, err
	}
	return g, func() string { return generationText(g) }, nil
}

func fetchAndUploadState(ctx context.Context, client *sound.Client, id string) (*files.UploadedFile, error) {
	r, err := client.GetResult(ctx, id)
	if err != nil {
		return nil, err
	}
	var dat *sound.File
	for i := range r.Files {
		if r.Files[i].Kind == "dat" {
			dat = &r.Files[i]
			break
		}
	}
	if dat == nil {
		return nil, errs.New(errs.Protocol, fmt.Sprintf("generation %s has no continuation state (.dat) to continue from", id)).
			WithHint("continuation needs a completed generation; check it with `codex-audio sound get " + id + " --json`")
	}
	tmpDir, err := os.MkdirTemp("", "codex-audio-state-")
	if err != nil {
		return nil, errs.Wrap(errs.Internal, "cannot create a temporary directory for the continuation file", err)
	}
	defer os.RemoveAll(tmpDir)
	name := dat.Name
	if name == "" {
		name = id + ".dat"
	}
	path := filepath.Join(tmpDir, filepath.Base(name))
	if _, err := files.Download(ctx, files.Request{
		URL:          dat.DownloadURL,
		Dest:         path,
		Name:         filepath.Base(name),
		ExpectedSize: dat.Bytes,
		Force:        true,
		Format:       "dat",
	}); err != nil {
		return nil, err
	}
	return client.UploadState(ctx, path)
}

// --- sound status / get / download / history -------------------------------

func handleSoundStatus(ctx context.Context, s *session) (any, func() string, error) {
	id := s.arg(0)
	client := s.soundClient()
	st, err := client.Status(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	text := func() string {
		var b strings.Builder
		fmt.Fprintf(&b, "id: %s\nstatus: %s\n", st.ID, st.Status)
		if st.Error != nil {
			fmt.Fprintf(&b, "error: %v\n", st.Error["message"])
		}
		return b.String()
	}
	return st, text, nil
}

func handleSoundGet(ctx context.Context, s *session) (any, func() string, error) {
	id := s.arg(0)
	client := s.soundClient()
	g, err := client.Get(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	return g, func() string { return generationText(g) }, nil
}

func handleSoundDownload(ctx context.Context, s *session) (any, func() string, error) {
	id := s.arg(0)
	client := s.soundClient()
	g, err := client.Get(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	res, err := client.SaveGeneration(ctx, id, g, s.cfg.Out, s.boolf("force"), false)
	if err != nil {
		return nil, nil, err
	}
	text := func() string {
		var b strings.Builder
		fmt.Fprintf(&b, "downloaded: %s (%d bytes)\n", res.Path, res.Bytes)
		for _, f := range g.Files {
			if f.Kind == "dat" && f.Path != "" {
				fmt.Fprintf(&b, "continuation: %s (%d bytes)\n", f.Path, f.Bytes)
			}
		}
		return b.String()
	}
	return res, text, nil
}

func handleSoundHistory(ctx context.Context, s *session) (any, func() string, error) {
	client := s.soundClient()
	limit := s.intf("limit")
	if limit <= 0 {
		limit = 20
	}
	page, err := client.History(ctx, s.str("cursor"), limit)
	if err != nil {
		return nil, nil, err
	}
	query := strings.ToLower(strings.TrimSpace(s.str("query")))
	wantType := s.str("type")
	wantStatus := strings.ToLower(strings.TrimSpace(s.str("status")))
	if query != "" || wantType != "" || wantStatus != "" {
		filtered := make([]sound.Generation, 0, len(page.Items))
		for _, it := range page.Items {
			if query != "" && !strings.Contains(strings.ToLower(it.Prompt), query) {
				continue
			}
			if wantStatus != "" && it.Status != wantStatus {
				continue
			}
			// The service's history entries carry no type; when a type filter
			// is requested we keep entries that match when derivable.
			if wantType != "" && it.Type != "" && it.Type != wantType {
				continue
			}
			filtered = append(filtered, it)
		}
		page.Items = filtered
	}
	text := func() string {
		var b strings.Builder
		for _, it := range page.Items {
			fmt.Fprintf(&b, "%s  %s  %s\n", it.ID, it.CreatedAt, truncate(it.Prompt, 80))
		}
		if len(page.Items) == 0 {
			b.WriteString("no generations\n")
		}
		if page.NextCursor != nil && *page.NextCursor != "" {
			fmt.Fprintf(&b, "next cursor: %s\n", *page.NextCursor)
		}
		return b.String()
	}
	return page, text, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n-1] + "…"
}

// --- voices ----------------------------------------------------------------

const defaultScriptHint = "Hello, and welcome to this short voice sample. I am reading this sentence clearly so you can hear the tone, pace and character of my voice."

func handleVoicesDesign(ctx context.Context, s *session) (any, func() string, error) {
	prompt := strings.TrimSpace(s.str("prompt"))
	if prompt == "" {
		return nil, nil, errs.New(errs.Usage, "voices design requires a non-empty --prompt")
	}
	script := strings.TrimSpace(s.str("sample-text"))
	if script == "" {
		script = defaultScriptHint
	}
	client := s.soundClient()
	design, err := client.CreateVoice(ctx, prompt, script)
	if err != nil {
		return nil, nil, err
	}
	design.Name = s.str("name")
	if s.boolf("save") {
		if design.Name == "" {
			return nil, nil, errs.New(errs.Usage, "voices design --save requires --name <local name>").
				WithHint("pass --name <short name> to store the voice locally, or drop --save")
		}
		if _, err := config.SaveVoice(s.cfg.Home, design.Name, config.SavedVoice{
			VoiceID: design.VoiceID,
			SavedAt: time.Now().UTC().Format(time.RFC3339),
			Prompt:  prompt,
		}, s.boolf("force")); err != nil {
			return nil, nil, err
		}
		design.Saved = true
	}
	text := func() string {
		var b strings.Builder
		fmt.Fprintf(&b, "voice id: %s\n", design.VoiceID)
		if design.Name != "" && design.Saved {
			fmt.Fprintf(&b, "saved as: %s\n", design.Name)
		}
		return b.String()
	}
	return design, text, nil
}

func handleVoicesList(ctx context.Context, s *session) (any, func() string, error) {
	client := s.soundClient()
	source := s.str("source")
	if source == "" {
		source = "all"
	}
	limit := s.intf("limit")
	if limit <= 0 {
		limit = 50
	}
	page := &sound.VoiceList{Items: []sound.Voice{}}
	switch source {
	case "service":
		svc, err := client.ListVoices(ctx, "voicecaster", "", 0)
		if err != nil {
			return nil, nil, err
		}
		page.Items = append(page.Items, svc.Items...)
		page.NextCursor = svc.NextCursor
	case "custom":
		per, err := client.ListVoices(ctx, "personal", s.str("cursor"), limit)
		if err != nil {
			return nil, nil, err
		}
		page.Items = append(page.Items, per.Items...)
		page.NextCursor = per.NextCursor
	default:
		if s.has("cursor") {
			return nil, nil, errs.New(errs.Usage, "--cursor only applies to --source custom")
		}
		per, err := client.ListVoices(ctx, "personal", "", 10)
		if err != nil {
			return nil, nil, err
		}
		svc, err := client.ListVoices(ctx, "voicecaster", "", 0)
		if err != nil {
			return nil, nil, err
		}
		page.Items = append(page.Items, per.Items...)
		page.Items = append(page.Items, svc.Items...)
		page.NextCursor = per.NextCursor
	}
	if source != "custom" && limit > 0 && len(page.Items) > limit {
		page.Items = page.Items[:limit]
	}
	text := func() string {
		var b strings.Builder
		for _, v := range page.Items {
			fmt.Fprintf(&b, "%s  %s  %s\n", v.ID, shortSource(v.Source), truncate(v.Description, 80))
		}
		if len(page.Items) == 0 {
			b.WriteString("no voices\n")
		}
		if page.NextCursor != nil && *page.NextCursor != "" {
			fmt.Fprintf(&b, "next cursor: %s\n", *page.NextCursor)
		}
		return b.String()
	}
	return page, text, nil
}

func shortSource(s string) string {
	if s == "custom" {
		return "custom "
	}
	return "service"
}

func handleVoicesGet(ctx context.Context, s *session) (any, func() string, error) {
	id, err := resolveVoiceID(s, s.arg(0))
	if err != nil {
		return nil, nil, err
	}
	client := s.soundClient()
	v, _, err := client.GetVoice(ctx, id, false)
	if err != nil {
		return nil, nil, err
	}
	text := func() string {
		var b strings.Builder
		fmt.Fprintf(&b, "id: %s\nname: %s\n", v.ID, v.Name)
		if v.Source != "" {
			fmt.Fprintf(&b, "source: %s\n", v.Source)
		}
		fmt.Fprintf(&b, "description: %s\n", v.Description)
		return b.String()
	}
	return v, text, nil
}

func handleVoicesPreview(ctx context.Context, s *session) (any, func() string, error) {
	id, err := resolveVoiceID(s, s.arg(0))
	if err != nil {
		return nil, nil, err
	}
	if s.has("format") {
		if err := validateFormat(s.str("format")); err != nil {
			return nil, nil, err
		}
	}
	client := s.soundClient()
	var voice *sound.Voice
	var preview *sound.PreviewAudio
	if strings.HasPrefix(id, "voice_vc_") {
		var gerr error
		voice, preview, gerr = client.GetVoice(ctx, id, true)
		if gerr != nil {
			return nil, nil, gerr
		}
	}
	if preview != nil && len(preview.Data) > 0 {
		res, err := files.SaveBytes(s.cfg.Out, preview.Name, preview.Data, s.boolf("force"))
		if err != nil {
			return nil, nil, err
		}
		out := &sound.DownloadResult{ID: voice.ID, Path: res.Path, Bytes: res.Bytes, Format: "wav", Overwritten: res.Overwritten}
		return out, func() string { return fmt.Sprintf("preview: %s (%d bytes)\n", res.Path, res.Bytes) }, nil
	}
	if voice == nil {
		voice = &sound.Voice{ID: id}
	}
	if preview != nil && preview.URL != "" {
		res, err := files.Download(ctx, files.Request{
			URL:          preview.URL,
			Dest:         s.cfg.Out,
			Name:         preview.Name,
			ExpectedSize: preview.Size,
			Force:        s.boolf("force"),
			Format:       "wav",
		})
		if err != nil {
			return nil, nil, err
		}
		out := &sound.DownloadResult{ID: voice.ID, Path: res.Path, Bytes: res.Bytes, Format: "wav", Overwritten: res.Overwritten}
		return out, func() string { return fmt.Sprintf("preview: %s (%d bytes)\n", res.Path, res.Bytes) }, nil
	}
	// No audition clip exists for this voice (personal voices have none): render
	// a short speech sample with it instead.
	text := strings.TrimSpace(s.str("text"))
	if text == "" {
		text = "Hello, this is a short preview of this voice."
	}
	words := len(strings.Fields(text))
	seconds := float64(int((float64(words)/2.5)*10+0.5)) / 10
	if seconds < 2 {
		seconds = 2
	}
	if seconds > 30 {
		seconds = 30
	}
	args := map[string]any{
		"caption":  map[string]any{"description": "Say the following in a natural speaking voice: " + text, "keywords": []string{"speech"}},
		"seconds":  seconds,
		"voice_id": id,
		"transcript": []map[string]any{
			{"text": text, "start": 0, "end": seconds},
		},
	}
	g, err := client.Generate(ctx, sound.CreateInput{
		Tool:   sound.ToolExtend,
		Args:   args,
		Type:   "speech",
		Prompt: text,
		Voice:  id,
	})
	if err != nil {
		return nil, nil, err
	}
	res, err := client.SaveGeneration(ctx, g.ID, g, s.cfg.Out, s.boolf("force"), true)
	if err != nil {
		return nil, nil, err
	}
	return res, func() string { return fmt.Sprintf("preview: %s (%d bytes)\n", res.Path, res.Bytes) }, nil
}

func handleVoicesSave(ctx context.Context, s *session) (any, func() string, error) {
	id := s.arg(0)
	name := strings.TrimSpace(s.str("name"))
	if name == "" {
		return nil, nil, errs.New(errs.Usage, "voices save requires --name <local name>")
	}
	if !strings.HasPrefix(id, "voice_") {
		return nil, nil, errs.New(errs.Usage, fmt.Sprintf("%q does not look like a Sound voice id", id)).
			WithHint("pass the voice_id returned by `voices design` or `voices list`")
	}
	replaced, err := config.SaveVoice(s.cfg.Home, name, config.SavedVoice{
		VoiceID: id,
		SavedAt: time.Now().UTC().Format(time.RFC3339),
	}, s.boolf("force"))
	if err != nil {
		return nil, nil, err
	}
	out := map[string]any{
		"name":     name,
		"voice_id": id,
		"saved_at": time.Now().UTC().Format(time.RFC3339),
		"replaced": replaced,
	}
	text := func() string {
		return fmt.Sprintf("saved voice %q -> %s\n", name, id)
	}
	return out, text, nil
}

func handleVoicesSearch(ctx context.Context, s *session) (any, func() string, error) {
	query := strings.ToLower(strings.TrimSpace(s.str("query")))
	if query == "" {
		return nil, nil, errs.New(errs.Usage, "voices search requires a non-empty --query")
	}
	limit := s.intf("limit")
	if limit <= 0 {
		limit = 20
	}
	client := s.soundClient()
	svc, err := client.ListVoices(ctx, "voicecaster", "", 0)
	if err != nil {
		return nil, nil, err
	}
	page := &sound.VoiceList{Items: []sound.Voice{}}
	for _, v := range svc.Items {
		if strings.Contains(strings.ToLower(v.Description+" "+v.Name), query) {
			page.Items = append(page.Items, v)
			if len(page.Items) >= limit {
				break
			}
		}
	}
	if len(page.Items) < limit {
		if per, err := client.ListVoices(ctx, "personal", "", 10); err == nil {
			for _, v := range per.Items {
				if strings.Contains(strings.ToLower(v.Description+" "+v.Name), query) {
					page.Items = append(page.Items, v)
					if len(page.Items) >= limit {
						break
					}
				}
			}
		}
	}
	text := func() string {
		var b strings.Builder
		for _, v := range page.Items {
			fmt.Fprintf(&b, "%s  %s\n", v.ID, truncate(v.Description, 90))
		}
		if len(page.Items) == 0 {
			b.WriteString("no voices matched\n")
		}
		return b.String()
	}
	return page, text, nil
}

// --- sections / transcript / usage ----------------------------------------

func handleSections(ctx context.Context, s *session) (any, func() string, error) {
	id := s.arg(0)
	client := s.soundClient()
	secs, err := client.Sections(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	if secs == nil {
		return nil, nil, errs.New(errs.NotImplemented, "the Sound service does not report a section breakdown for generations").
			WithHint("sections are only available as generation input (--set sections=...); the service returns just the audio files for a task")
	}
	text := func() string {
		var b strings.Builder
		for _, sec := range secs.Sections {
			fmt.Fprintf(&b, "%d  %.2f–%.2fs  %s  %s\n", sec.Index, sec.StartSeconds, sec.EndSeconds, sec.Label, sec.Summary)
		}
		return b.String()
	}
	return secs, text, nil
}

func handleTranscript(ctx context.Context, s *session) (any, func() string, error) {
	id := s.arg(0)
	client := s.soundClient()
	tr, err := client.Transcript(ctx, id, s.boolf("words"))
	if err != nil {
		return nil, nil, err
	}
	if tr == nil {
		return nil, nil, errs.New(errs.NotImplemented, "the Sound service does not return a transcript for generations").
			WithHint("pass the script at generation time with --set transcript=...; the service returns only the audio files for a task")
	}
	text := func() string {
		var b strings.Builder
		for _, seg := range tr.Segments {
			fmt.Fprintf(&b, "[%.2f–%.2fs] %s\n", seg.StartSeconds, seg.EndSeconds, seg.Text)
		}
		if tr.Text != "" {
			b.WriteString(tr.Text + "\n")
		}
		return b.String()
	}
	return tr, text, nil
}

func handleUsage(ctx context.Context, s *session) (any, func() string, error) {
	return nil, nil, errs.New(errs.NotImplemented, "the Sound service exposes no usage or allowance endpoint to this CLI").
		WithHint("check your ChatGPT plan usage in ChatGPT; codex-audio will not invent numbers")
}

func generationText(g *sound.Generation) string {
	var b strings.Builder
	fmt.Fprintf(&b, "id: %s\nstatus: %s\n", g.ID, g.Status)
	if g.Type != "" {
		fmt.Fprintf(&b, "type: %s\n", g.Type)
	}
	if g.Prompt != "" {
		fmt.Fprintf(&b, "prompt: %s\n", truncate(g.Prompt, 120))
	}
	if g.ParentID != "" {
		fmt.Fprintf(&b, "parent: %s\n", g.ParentID)
	}
	if g.DurationSeconds != nil {
		fmt.Fprintf(&b, "duration: %.1fs\n", *g.DurationSeconds)
	}
	if g.Voice != "" {
		fmt.Fprintf(&b, "voice: %s\n", g.Voice)
	}
	for _, f := range g.Files {
		label := "file"
		if f.Kind == "dat" {
			label = "continuation"
		}
		if f.Path != "" {
			fmt.Fprintf(&b, "%s: %s (%d bytes)\n", label, f.Path, f.Bytes)
		} else if f.Name != "" {
			fmt.Fprintf(&b, "%s: %s (%d bytes)\n", label, f.Name, f.Bytes)
		}
	}
	return b.String()
}
