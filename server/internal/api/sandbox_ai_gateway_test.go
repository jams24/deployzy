package api

import (
	"strings"
	"testing"
	"time"

	"github.com/serverme/serverme/server/internal/auth"
)

func TestSandboxAIToken(t *testing.T) {
	s := &Server{jwt: auth.NewJWTManager("test-secret", time.Hour)}
	id := "5b14fcf8-f19b-4cfc-a65f-082027a6918d"
	tok := s.sandboxAIToken(id)
	got, ok := s.parseSandboxAIToken(tok)
	if !ok || got != id {
		t.Fatalf("round trip: %v %q", ok, got)
	}
	bad := tok[:len(tok)-1] + "0"
	if strings.HasSuffix(tok, "0") {
		bad = tok[:len(tok)-1] + "1"
	}
	for _, b := range []string{bad, "dzs_x_y", "", "sk-ant-123", strings.Replace(tok, "5b14", "6b14", 1)} {
		if _, ok := s.parseSandboxAIToken(b); ok {
			t.Fatalf("accepted %q", b)
		}
	}
}

func TestUsageMeter(t *testing.T) {
	stream := `event: message_start
data: {"type":"message_start","message":{"usage":{"input_tokens":1200,"cache_read_input_tokens":300,"output_tokens":1}}}

event: message_delta
data: {"type":"message_delta","usage":{"output_tokens":87}}
`
	m := &usageMeter{}
	// Feed in awkward slices so numbers straddle chunk boundaries.
	for i := 0; i < len(stream); i += 7 {
		end := i + 7
		if end > len(stream) {
			end = len(stream)
		}
		m.feed([]byte(stream[i:end]))
	}
	in, out := m.totals()
	if in != 1500 || out != 87 {
		t.Fatalf("anthropic: in=%d out=%d", in, out)
	}
	o := &usageMeter{}
	o.feed([]byte(`{"usage":{"prompt_tokens":42,"completion_tokens":9,"total_tokens":51}}`))
	if in, out := o.totals(); in != 42 || out != 9 {
		t.Fatalf("openai: in=%d out=%d", in, out)
	}
}
