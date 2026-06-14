package translate

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Ollama is a local-LLM backend talking to an Ollama server (default
// http://localhost:11434). It is the recommended backend: an instruction-tuned
// model handles honorifics, tone, and glossary consistency far better than a
// phrase-based MT engine. Everything runs on the user's machine.
type Ollama struct {
	BaseURL string
	Model   string
	client  *http.Client
}

// NewOllama builds an Ollama backend. baseURL/model fall back to sane defaults.
func NewOllama(baseURL, model string) *Ollama {
	if baseURL == "" {
		baseURL = "http://localhost:11434"
	}
	if model == "" {
		model = "qwen2.5:7b"
	}
	return &Ollama{
		BaseURL: strings.TrimRight(baseURL, "/"),
		Model:   model,
		// No client-level timeout: CPU inference of a big batch can take a
		// while. The caller's context governs cancellation/deadline.
		client: &http.Client{},
	}
}

func (o *Ollama) Name() string { return "ollama:" + o.Model }

// Health checks the server is up and the chosen model is installed.
func (o *Ollama) Health(ctx context.Context) error {
	models, err := o.ListModels(ctx)
	if err != nil {
		return fmt.Errorf("ollama not reachable at %s (%w)", o.BaseURL, err)
	}
	for _, m := range models {
		if m == o.Model || strings.HasPrefix(m, o.Model+":") || strings.HasPrefix(o.Model, m+":") {
			return nil
		}
	}
	if len(models) == 0 {
		return fmt.Errorf("ollama is running but has no models — run: ollama pull %s", o.Model)
	}
	return fmt.Errorf("model %q not installed (have: %s) — run: ollama pull %s",
		o.Model, strings.Join(models, ", "), o.Model)
}

// ListModels returns installed model tags from GET /api/tags.
func (o *Ollama) ListModels(ctx context.Context) ([]string, error) {
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(cctx, http.MethodGet, o.BaseURL+"/api/tags", nil)
	resp, err := o.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var body struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(body.Models))
	for _, m := range body.Models {
		out = append(out, m.Name)
	}
	return out, nil
}

type ollamaMsg struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type ollamaChatReq struct {
	Model    string         `json:"model"`
	Messages []ollamaMsg    `json:"messages"`
	Stream   bool           `json:"stream"`
	Format   string         `json:"format,omitempty"`
	Options  map[string]any `json:"options,omitempty"`
}

type ollamaChatResp struct {
	Message ollamaMsg `json:"message"`
	Error   string    `json:"error,omitempty"`
}

// Translate sends one batch as a numbered JSON payload and parses a numbered
// JSON reply, so line alignment is explicit and verifiable. On any parse or
// count problem it falls back to per-line translation.
func (o *Ollama) Translate(ctx context.Context, lines []string, opt Options) ([]string, error) {
	sys := o.systemPrompt(opt)

	type inLine struct {
		I int    `json:"i"`
		T string `json:"t"`
	}
	payload := struct {
		Lines []inLine `json:"lines"`
	}{}
	for i, l := range lines {
		payload.Lines = append(payload.Lines, inLine{I: i, T: l})
	}
	pj, _ := json.Marshal(payload)

	user := "Translate every line in this JSON. Return ONLY JSON of the same shape " +
		"`{\"lines\":[{\"i\":<index>,\"t\":\"<translation>\"}]}` with identical `i` values " +
		"and the same number of lines.\n\n" + string(pj)

	content, err := o.chat(ctx, sys, user, true)
	if err != nil {
		return o.perLine(ctx, lines, opt)
	}

	var out struct {
		Lines []struct {
			I int    `json:"i"`
			T string `json:"t"`
		} `json:"lines"`
	}
	if err := json.Unmarshal([]byte(extractJSON(content)), &out); err != nil {
		return o.perLine(ctx, lines, opt)
	}
	res := make([]string, len(lines))
	filled := make([]bool, len(lines))
	for _, l := range out.Lines {
		if l.I >= 0 && l.I < len(lines) {
			res[l.I] = l.T
			filled[l.I] = true
		}
	}
	// Repair any line the model skipped, one at a time.
	for i := range res {
		if !filled[i] {
			one, err := o.perLine(ctx, lines[i:i+1], opt)
			if err != nil || len(one) != 1 {
				return nil, fmt.Errorf("ollama: missing line %d and repair failed", i)
			}
			res[i] = one[0]
		}
	}
	return res, nil
}

// perLine is the robust fallback: translate strings individually.
func (o *Ollama) perLine(ctx context.Context, lines []string, opt Options) ([]string, error) {
	sys := o.systemPrompt(opt)
	res := make([]string, len(lines))
	for i, l := range lines {
		user := "Translate the following subtitle line. Output ONLY the translation text, " +
			"nothing else, no quotes.\n\n" + l
		content, err := o.chat(ctx, sys, user, false)
		if err != nil {
			return nil, err
		}
		res[i] = strings.TrimSpace(stripQuotes(content))
	}
	return res, nil
}

func (o *Ollama) chat(ctx context.Context, system, user string, jsonMode bool) (string, error) {
	reqBody := ollamaChatReq{
		Model: o.Model,
		Messages: []ollamaMsg{
			{Role: "system", Content: system},
			{Role: "user", Content: user},
		},
		Stream:  false,
		Options: map[string]any{"temperature": 0.2},
	}
	if jsonMode {
		reqBody.Format = "json"
	}
	bj, _ := json.Marshal(reqBody)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, o.BaseURL+"/api/chat", bytes.NewReader(bj))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := o.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var out ollamaChatResp
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", err
	}
	if out.Error != "" {
		return "", fmt.Errorf("ollama: %s", out.Error)
	}
	return out.Message.Content, nil
}

// BuildGlossary asks the model to freeze a consistent rendering of recurring
// proper nouns and special terms across the file.
func (o *Ollama) BuildGlossary(ctx context.Context, samples []string, opt Options) (map[string]string, error) {
	if len(samples) == 0 {
		return map[string]string{}, nil
	}
	sys := fmt.Sprintf("You are a terminology lead for subtitle localization into %s. "+
		"Identify recurring proper nouns (character names, place names, organizations) and "+
		"special/recurring terms, and choose one consistent %s rendering for each. "+
		"Keep honorifics where idiomatic. Return ONLY JSON.", langName(opt.TargetLang), langName(opt.TargetLang))
	user := "From these subtitle lines, extract a glossary. Return JSON " +
		"`{\"glossary\":[{\"src\":\"<original>\",\"dst\":\"<target rendering>\"}]}`. " +
		"Include only terms that recur or matter for consistency; skip ordinary words.\n\n" +
		strings.Join(samples, "\n")

	content, err := o.chat(ctx, sys, user, true)
	if err != nil {
		return nil, err
	}
	var out struct {
		Glossary []struct {
			Src string `json:"src"`
			Dst string `json:"dst"`
		} `json:"glossary"`
	}
	if err := json.Unmarshal([]byte(extractJSON(content)), &out); err != nil {
		return nil, err
	}
	g := map[string]string{}
	for _, e := range out.Glossary {
		if strings.TrimSpace(e.Src) != "" && strings.TrimSpace(e.Dst) != "" {
			g[e.Src] = e.Dst
		}
	}
	return g, nil
}

func (o *Ollama) systemPrompt(opt Options) string {
	var b strings.Builder
	src := "the source language"
	if opt.SourceLang != "" && opt.SourceLang != "auto" {
		src = langName(opt.SourceLang)
	}
	fmt.Fprintf(&b, "You are a professional subtitle translator localizing anime and film "+
		"subtitles from %s into %s.\n", src, langName(opt.TargetLang))
	b.WriteString("Rules:\n")
	b.WriteString("- Translate naturally and idiomatically, not word-for-word.\n")
	b.WriteString("- Keep lines short enough to read quickly; condense if needed without losing meaning.\n")
	b.WriteString("- Preserve EVERY placeholder token of the form ⟦0⟧, ⟦1⟧, ... exactly, " +
		"keeping it in the natural position. Never invent, drop, renumber, or translate placeholders.\n")
	b.WriteString("- Do not add translator notes, romaji, or explanations.\n")
	b.WriteString("- Output only the translation; never echo the source.\n")
	if g := SortedGlossary(opt.Glossary); g != "" {
		b.WriteString("\nUse this glossary for consistent terminology (source => target):\n")
		b.WriteString(g)
	}
	return b.String()
}

// extractJSON pulls the first {...} object out of a model reply that may have
// stray prose around it (defensive — format:json usually prevents this).
func extractJSON(s string) string {
	s = strings.TrimSpace(s)
	start := strings.IndexByte(s, '{')
	end := strings.LastIndexByte(s, '}')
	if start >= 0 && end > start {
		return s[start : end+1]
	}
	return s
}

func stripQuotes(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0] {
		return s[1 : len(s)-1]
	}
	return s
}
