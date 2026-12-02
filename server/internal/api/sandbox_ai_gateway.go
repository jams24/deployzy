package api

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/serverme/serverme/server/internal/db"
)

// Sandbox AI gateway: coding agents inside an "agents" sandbox call
//   https://api.<domain>/api/v1/ai/sandbox/<provider>/...
// with a sandbox-scoped token. We swap it for the owner's saved provider key
// (user_ai_keys, encrypted) and stream the request to the provider. The real
// key never enters the sandbox; the token dies with the sandbox; usage is
// recorded per sandbox. Lives under /api/v1/ai/ so the 30s timeout skips it.

type sbxUpstream struct {
	base   string
	header string // "x-api-key" or "Authorization" (Bearer)
}

var sbxUpstreams = map[string]sbxUpstream{
	"anthropic": {"https://api.anthropic.com", "x-api-key"},
	"openai":    {"https://api.openai.com", "Authorization"},
	"deepseek":  {"https://api.deepseek.com", "Authorization"},
	"xai":       {"https://api.x.ai", "Authorization"},
	"groq":      {"https://api.groq.com/openai", "Authorization"},
	"mistral":   {"https://api.mistral.ai", "Authorization"},
	"moonshot":  {"https://api.moonshot.ai", "Authorization"},
}

var sbxProviderLabel = map[string]string{
	"anthropic": "Anthropic", "openai": "OpenAI", "deepseek": "DeepSeek", "xai": "xAI",
	"groq": "Groq", "mistral": "Mistral", "moonshot": "Moonshot",
}

// sandboxAIToken: dzs_<sandbox id without dashes>_<mac>. Stateless; validity
// also requires the sandbox to exist and be running.
func (s *Server) sandboxAIToken(sandboxID string) string {
	return "dzs_" + strings.ReplaceAll(sandboxID, "-", "") + "_" + s.jwt.MAC("sbx-ai:"+sandboxID)
}

func (s *Server) parseSandboxAIToken(tok string) (string, bool) {
	parts := strings.Split(tok, "_")
	if len(parts) != 3 || parts[0] != "dzs" || len(parts[1]) != 32 {
		return "", false
	}
	h := parts[1]
	id := h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
	if !hmacEqual(s.jwt.MAC("sbx-ai:"+id), parts[2]) {
		return "", false
	}
	return id, true
}

func hmacEqual(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	var v byte
	for i := 0; i < len(a); i++ {
		v |= a[i] ^ b[i]
	}
	return v == 0
}

// sandboxAIEnv: what an agents sandbox gets at create. Generic gateway vars
// always; Claude Code / Codex wiring only for providers with a saved key (so a
// user who logs in with a Claude plan isn't hijacked by an empty route).
func (s *Server) sandboxAIEnv(ctx context.Context, sb *db.Sandbox) map[string]string {
	base := "https://api." + s.baseDomain() + "/api/v1/ai/sandbox"
	tok := s.sandboxAIToken(sb.ID)
	env := map[string]string{"DEPLOYZY_AI_GATEWAY": base, "DEPLOYZY_AI_TOKEN": tok}
	keys, _ := s.db.ListUserAIKeys(ctx, sb.UserID)
	var routed []string
	for _, k := range keys {
		if _, ok := sbxUpstreams[k.Provider]; ok {
			routed = append(routed, k.Provider)
		}
		switch k.Provider {
		case "anthropic": // Claude Code
			env["ANTHROPIC_BASE_URL"] = base + "/anthropic"
			env["ANTHROPIC_API_KEY"] = tok
		case "openai": // Codex
			env["OPENAI_BASE_URL"] = base + "/openai/v1"
			env["OPENAI_API_KEY"] = tok
		}
	}
	// opencode: the image's shim writes /etc/opencode/opencode.json for these.
	if len(routed) > 0 {
		sort.Strings(routed)
		env["DEPLOYZY_AI_PROVIDERS"] = strings.Join(routed, ",")
	}
	return env
}

// ---- request handling ------------------------------------------------------

type sbxCacheEntry struct {
	sb *db.Sandbox
	at time.Time
}

var (
	sbxCacheMu sync.Mutex
	sbxCache   = map[string]sbxCacheEntry{}
	sbxRate    = newIPRateLimiter(400, time.Minute) // keyed by sandbox id
	sbxTouched sync.Map
)

func (s *Server) gatewaySandbox(ctx context.Context, id string) *db.Sandbox {
	sbxCacheMu.Lock()
	if c, ok := sbxCache[id]; ok && time.Since(c.at) < 20*time.Second {
		sbxCacheMu.Unlock()
		return c.sb
	}
	sbxCacheMu.Unlock()
	sb, _ := s.db.GetSandbox(ctx, id)
	sbxCacheMu.Lock()
	sbxCache[id] = sbxCacheEntry{sb: sb, at: time.Now()}
	sbxCacheMu.Unlock()
	return sb
}

// gatewayError answers in a shape both Anthropic and OpenAI clients print.
func gatewayError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"type":  "error",
		"error": map[string]string{"type": "deployzy_gateway_error", "message": msg},
	})
}

var sbxDropReq = map[string]bool{
	"authorization": true, "x-api-key": true, "cookie": true, "host": true, "connection": true,
	"accept-encoding": true, "content-length": true, "x-real-ip": true, "true-client-ip": true,
	"x-forwarded-for": true, "x-forwarded-proto": true, "x-forwarded-host": true, "forwarded": true,
	"proxy-authorization": true, "te": true, "upgrade": true, "keep-alive": true, "transfer-encoding": true,
}

var sbxClient = &http.Client{Transport: &http.Transport{
	Proxy: nil, MaxIdleConnsPerHost: 32, IdleConnTimeout: 90 * time.Second,
	ResponseHeaderTimeout: 5 * time.Minute, ForceAttemptHTTP2: true,
}}

// handleSandboxAIProviders tells a running sandbox which providers its owner
// has keys for right now, so keys saved (or removed) after the sandbox was
// created take effect on the next shell or agent launch.
func (s *Server) handleSandboxAIProviders(w http.ResponseWriter, r *http.Request) {
	tok := r.Header.Get("x-api-key")
	if tok == "" {
		tok = strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	}
	sbID, ok := s.parseSandboxAIToken(tok)
	if !ok {
		gatewayError(w, http.StatusUnauthorized, "invalid Deployzy sandbox token")
		return
	}
	sb := s.gatewaySandbox(r.Context(), sbID)
	if sb == nil || sb.Status != "running" {
		gatewayError(w, http.StatusUnauthorized, "this sandbox's AI token is no longer valid (sandbox stopped or deleted)")
		return
	}
	keys, err := s.db.ListUserAIKeys(r.Context(), sb.UserID)
	if err != nil {
		gatewayError(w, http.StatusServiceUnavailable, "couldn't read your saved keys")
		return
	}
	routed := []string{}
	for _, k := range keys {
		if _, ok := sbxUpstreams[k.Provider]; ok {
			routed = append(routed, k.Provider)
		}
	}
	sort.Strings(routed)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"providers": routed})
}

func (s *Server) handleSandboxAIGateway(w http.ResponseWriter, r *http.Request) {
	provider := chi.URLParam(r, "provider")
	up, ok := sbxUpstreams[provider]
	if !ok {
		gatewayError(w, http.StatusNotFound, "unknown provider "+provider)
		return
	}
	tok := r.Header.Get("x-api-key")
	if tok == "" {
		tok = strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	}
	sbID, ok := s.parseSandboxAIToken(tok)
	if !ok {
		gatewayError(w, http.StatusUnauthorized, "invalid Deployzy sandbox token")
		return
	}
	sb := s.gatewaySandbox(r.Context(), sbID)
	if sb == nil || sb.Status != "running" {
		gatewayError(w, http.StatusUnauthorized, "this sandbox's AI token is no longer valid (sandbox stopped or deleted)")
		return
	}
	if !sbxRate.allow(sbID) {
		gatewayError(w, http.StatusTooManyRequests, "too many requests from this sandbox, slow down")
		return
	}
	key, ok := s.db.GetUserAIKeyExact(r.Context(), sb.UserID, provider)
	if !ok {
		gatewayError(w, http.StatusUnauthorized, "No "+sbxProviderLabel[provider]+" key saved in Deployzy. Add one at https://app."+s.baseDomain()+"/api-keys (AI keys) — it stays on Deployzy's side and is never copied into the sandbox.")
		return
	}

	rest := chi.URLParam(r, "*")
	if strings.Contains(rest, "..") {
		gatewayError(w, http.StatusBadRequest, "bad path")
		return
	}
	target := up.base + "/" + strings.TrimPrefix(rest, "/")
	if r.URL.RawQuery != "" {
		target += "?" + r.URL.RawQuery
	}
	body := http.MaxBytesReader(w, r.Body, 32<<20)
	out, err := http.NewRequestWithContext(r.Context(), r.Method, target, body)
	if err != nil {
		gatewayError(w, http.StatusBadRequest, "bad request")
		return
	}
	for k, vs := range r.Header {
		lk := strings.ToLower(k)
		if sbxDropReq[lk] || strings.HasPrefix(lk, "cf-") || strings.HasPrefix(lk, "cdn-") {
			continue
		}
		for _, v := range vs {
			out.Header.Add(k, v)
		}
	}
	if up.header == "x-api-key" {
		out.Header.Set("x-api-key", key)
	} else {
		out.Header.Set("Authorization", "Bearer "+key)
	}
	out.ContentLength = r.ContentLength

	resp, err := sbxClient.Do(out)
	if err != nil {
		if r.Context().Err() == nil {
			gatewayError(w, http.StatusBadGateway, "couldn't reach "+sbxProviderLabel[provider]+": "+err.Error())
		}
		return
	}
	defer resp.Body.Close()

	for k, vs := range resp.Header {
		lk := strings.ToLower(k)
		if lk == "content-length" || lk == "content-encoding" || lk == "connection" || lk == "transfer-encoding" || lk == "set-cookie" {
			continue
		}
		for _, v := range vs {
			w.Header().Add(k, v)
		}
	}
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(resp.StatusCode)

	meter := &usageMeter{}
	flusher, _ := w.(http.Flusher)
	buf := make([]byte, 16<<10)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			meter.feed(buf[:n])
			if _, werr := w.Write(buf[:n]); werr != nil {
				break
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
		if rerr != nil {
			break
		}
	}

	// Book-keeping off the request path.
	in, outTok := meter.totals()
	go func(sb *db.Sandbox) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := s.db.AddSandboxAIUsage(ctx, sb.ID, sb.UserID, provider, in, outTok); err != nil {
			s.log.Warn().Err(err).Str("sandbox", sb.ID).Msg("sandbox ai usage write failed")
		}
		// An agent working counts as activity for the idle reaper.
		if last, ok := sbxTouched.Load(sb.ID); !ok || time.Since(last.(time.Time)) > time.Minute {
			sbxTouched.Store(sb.ID, time.Now())
			_ = s.db.TouchSandbox(ctx, sb.ID)
		}
	}(sb)
}

// usageMeter picks token counts out of JSON or SSE bodies from either API
// family. Counts are cumulative in streams, so we keep the max per field.
type usageMeter struct {
	tail []byte
	max  map[string]int64
}

var usageRe = regexp.MustCompile(`"(input_tokens|output_tokens|prompt_tokens|completion_tokens|cache_read_input_tokens|cache_creation_input_tokens)"\s*:\s*(\d+)`)

func (m *usageMeter) feed(b []byte) {
	if m.max == nil {
		m.max = map[string]int64{}
	}
	chunk := append(append([]byte{}, m.tail...), b...)
	for _, sm := range usageRe.FindAllSubmatch(chunk, -1) {
		n, _ := strconv.ParseInt(string(sm[2]), 10, 64)
		if n > m.max[string(sm[1])] {
			m.max[string(sm[1])] = n
		}
	}
	if len(chunk) > 96 {
		m.tail = append(m.tail[:0], chunk[len(chunk)-96:]...)
	} else {
		m.tail = append(m.tail[:0], chunk...)
	}
}

func (m *usageMeter) totals() (in, out int64) {
	in = max64(m.max["input_tokens"], m.max["prompt_tokens"]) + m.max["cache_read_input_tokens"] + m.max["cache_creation_input_tokens"]
	out = max64(m.max["output_tokens"], m.max["completion_tokens"])
	return
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
