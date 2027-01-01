package sound

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"

	"github.com/Lucas-vdr-a11y/codex-audio-cli/internal/errs"
)

// PreviewAudio is the inline audition WAV a VoiceCaster lookup can return.
type PreviewAudio struct {
	Data     []byte
	URL      string
	Size     int64
	MimeType string
	Name     string
}

type voiceEntry struct {
	VoiceID     string `json:"voice_id"`
	ID          string `json:"id"`
	Name        string `json:"name"`
	Source      string `json:"source"`
	Description string `json:"description"`
	CreatedAt   string `json:"created_at"`
	Preview     any    `json:"preview"`
}

// voiceSource normalises the service's source wording to the schema's enum.
func voiceSource(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "personal", "custom":
		return "custom"
	case "voicecaster", "service":
		return "service"
	}
	return ""
}

func voiceSourceFromID(id string) string {
	if strings.HasPrefix(id, "voice_vc_") {
		return "service"
	}
	if strings.HasPrefix(id, "voice_") {
		return "custom"
	}
	return ""
}

type voicePayload struct {
	Source     string       `json:"source"`
	Total      int          `json:"total"`
	Voices     []voiceEntry `json:"voices"`
	NextAfter  *string      `json:"next_after"`
	NextCursor *string      `json:"next_cursor"`
}

func voiceIDOf(v voiceEntry) string {
	if v.VoiceID != "" {
		return v.VoiceID
	}
	return v.ID
}

func voiceName(v voiceEntry, id string) string {
	if v.Name != "" {
		return v.Name
	}
	if v.Description != "" {
		d := strings.TrimSpace(v.Description)
		if len(d) > 60 {
			d = strings.TrimSpace(d[:57]) + "…"
		}
		return d
	}
	return id
}

// ListVoices calls sound.list_voices for one source ("personal" or
// "voicecaster").
func (c *Client) ListVoices(ctx context.Context, source, after string, limit int) (*VoiceList, error) {
	args := map[string]any{"source": source}
	if source == "personal" {
		if after != "" {
			args["after"] = after
		}
		if limit > 0 {
			if limit > 10 {
				limit = 10
			}
			args["limit"] = limit
		}
	}
	res, err := c.callTool(ctx, ToolListVoices, args)
	if err != nil {
		return nil, err
	}
	payload := extractPayload(res)
	out := &VoiceList{Items: []Voice{}}
	if payload == nil {
		return out, nil
	}
	var vp voicePayload
	if err := json.Unmarshal(payload, &vp); err != nil {
		return nil, errs.Wrap(errs.Protocol, "the Sound service returned an unexpected voice list", err)
	}
	itemSource := "service"
	if source == "personal" {
		itemSource = "custom"
	}
	for _, v := range vp.Voices {
		id := voiceIDOf(v)
		if id == "" {
			continue
		}
		out.Items = append(out.Items, Voice{
			ID:          id,
			Name:        voiceName(v, id),
			Source:      itemSource,
			Description: v.Description,
			CreatedAt:   v.CreatedAt,
		})
	}
	switch {
	case vp.NextCursor != nil:
		out.NextCursor = vp.NextCursor
	case vp.NextAfter != nil && *vp.NextAfter != "":
		out.NextCursor = vp.NextAfter
	}
	if limit > 0 && len(out.Items) > limit {
		out.Items = out.Items[:limit]
	}
	return out, nil
}

// GetVoice fetches one voice and, when includePreview is set, the inline
// audition WAV the service returns for VoiceCaster voices.
func (c *Client) GetVoice(ctx context.Context, id string, includePreview bool) (*Voice, *PreviewAudio, error) {
	res, err := c.callTool(ctx, ToolGetVoice, map[string]any{
		"voice_id":        id,
		"include_preview": includePreview,
	})
	if err != nil {
		return nil, nil, err
	}
	v := &Voice{ID: id}
	if payload := extractPayload(res); payload != nil {
		var ve voiceEntry
		if err := json.Unmarshal(payload, &ve); err == nil {
			if vid := voiceIDOf(ve); vid != "" {
				v.ID = vid
			}
			v.Name = voiceName(ve, v.ID)
			v.Source = voiceSource(ve.Source)
			v.Description = ve.Description
			v.CreatedAt = ve.CreatedAt
		}
	}
	if v.Source == "" {
		v.Source = voiceSourceFromID(v.ID)
	}
	if v.Description == "" {
		v.Description = res.Text()
		v.Description = strings.TrimSpace(v.Description)
		if strings.HasPrefix(v.Description, "{") {
			v.Description = ""
		}
	}
	if v.Name == "" {
		v.Name = v.ID
	}
	for _, b := range res.Content {
		if b.Type != "audio" || b.Data == "" {
			continue
		}
		raw, derr := base64.StdEncoding.DecodeString(b.Data)
		if derr != nil {
			return nil, nil, errs.Wrap(errs.Protocol, "the Sound service returned an unreadable preview audio block", derr)
		}
		mime := b.MimeType
		if mime == "" {
			mime = "audio/wav"
		}
		name := id + ".wav"
		if !strings.HasSuffix(strings.ToLower(name), ".wav") {
			name += ".wav"
		}
		return v, &PreviewAudio{Data: raw, MimeType: mime, Name: name}, nil
	}
	r := parseReceipt(res)
	if pa := r.primaryAudio(); pa != nil && pa.DownloadURL != "" {
		return v, &PreviewAudio{URL: pa.DownloadURL, Size: pa.Bytes, MimeType: pa.MimeType, Name: pa.Name}, nil
	}
	return v, nil, nil
}

// CreateVoice designs a synthetic voice from a text description and a spoken
// script hint.
func (c *Client) CreateVoice(ctx context.Context, description, scriptHint string) (*VoiceDesign, error) {
	res, err := c.callTool(ctx, ToolCreateVoice, map[string]any{
		"description": description,
		"script_hint": scriptHint,
	})
	if err != nil {
		return nil, err
	}
	id := ""
	if payload := extractPayload(res); payload != nil {
		var ve voiceEntry
		if err := json.Unmarshal(payload, &ve); err == nil {
			id = voiceIDOf(ve)
		}
	}
	if id == "" {
		if m := voiceIDPattern.FindString(res.Text()); m != "" {
			id = m
		}
	}
	if id == "" {
		return nil, errs.New(errs.Protocol, "the Sound service saved a voice but returned no voice id").
			WithHint("check your voices with `codex-audio voices list --source custom --json`")
	}
	return &VoiceDesign{
		ID:          id,
		VoiceID:     id,
		Description: description,
		Status:      "created",
	}, nil
}

// Sections returns the section breakdown reported for a generation. The Sound
// service currently returns no section data, so callers get (nil, nil) and the
// cli reports that honestly.
func (c *Client) Sections(ctx context.Context, id string) (*Sections, error) {
	res, err := c.callTool(ctx, ToolGetResult, map[string]any{"task_id": id})
	if err != nil {
		return nil, err
	}
	payload := extractPayload(res)
	if payload == nil {
		return nil, nil
	}
	var raw struct {
		Sections []struct {
			Label       string  `json:"label"`
			Summary     string  `json:"summary"`
			Description string  `json:"description"`
			Start       float64 `json:"start"`
			End         float64 `json:"end"`
			StartSec    float64 `json:"start_seconds"`
			EndSec      float64 `json:"end_seconds"`
		} `json:"sections"`
	}
	if err := json.Unmarshal(payload, &raw); err != nil || len(raw.Sections) == 0 {
		return nil, nil
	}
	out := &Sections{ID: id, Sections: make([]SectionSummary, 0, len(raw.Sections))}
	for i, s := range raw.Sections {
		start, end := s.Start, s.End
		if s.StartSec != 0 || s.EndSec != 0 {
			start, end = s.StartSec, s.EndSec
		}
		summary := s.Summary
		if summary == "" {
			summary = s.Description
		}
		out.Sections = append(out.Sections, SectionSummary{
			Index:        i,
			Label:        s.Label,
			StartSeconds: start,
			EndSeconds:   end,
			Summary:      summary,
		})
	}
	return out, nil
}

// Transcript returns the timed transcript reported for a generation. The Sound
// service currently returns no transcript data, so callers get (nil, nil).
func (c *Client) Transcript(ctx context.Context, id string, includeWords bool) (*Transcript, error) {
	res, err := c.callTool(ctx, ToolGetResult, map[string]any{"task_id": id})
	if err != nil {
		return nil, err
	}
	payload := extractPayload(res)
	if payload == nil {
		return nil, nil
	}
	var raw struct {
		Language   string `json:"language"`
		Text       string `json:"text"`
		Transcript []struct {
			Start float64 `json:"start"`
			End   float64 `json:"end"`
			Text  string  `json:"text"`
		} `json:"transcript"`
		Segments []struct {
			Start float64 `json:"start"`
			End   float64 `json:"end"`
			Text  string  `json:"text"`
		} `json:"segments"`
	}
	if err := json.Unmarshal(payload, &raw); err != nil {
		return nil, nil
	}
	segs := raw.Transcript
	if len(segs) == 0 {
		segs = raw.Segments
	}
	if len(segs) == 0 && raw.Text == "" {
		return nil, nil
	}
	out := &Transcript{ID: id, Language: raw.Language, Segments: make([]TranscriptSegment, 0, len(segs)), Text: raw.Text}
	var texts []string
	for _, s := range segs {
		out.Segments = append(out.Segments, TranscriptSegment{StartSeconds: s.Start, EndSeconds: s.End, Text: s.Text})
		texts = append(texts, s.Text)
	}
	if out.Text == "" {
		out.Text = strings.Join(texts, " ")
	}
	return out, nil
}
