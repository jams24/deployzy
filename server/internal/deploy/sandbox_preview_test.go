package deploy

import (
	"reflect"
	"testing"
)

func TestParseListeningPorts(t *testing.T) {
	in := `  sl  local_address rem_address   st tx_queue rx_queue
   0: 00000000:0BB8 00000000:0000 0A 00000000:00000000 00:00000000 00000000
   1: 0100007F:1F90 00000000:0000 0A 00000000:00000000 00:00000000 00000000
   2: 1200110A:0BB8 0300110A:D2F0 01 00000000:00000000 00:00000000 00000000
   0: 00000000000000000000000000000000:1388 00000000000000000000000000000000:0000 0A 0
`
	got := parseListeningPorts(in)
	if want := []int{3000, 5000}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestPreviewLabel(t *testing.T) {
	if m := previewLabelRe.FindStringSubmatch("sbx-k3f9a2xq7m-3000"); m == nil || m[1] != "k3f9a2xq7m" || m[2] != "3000" {
		t.Fatalf("bad match %v", m)
	}
	for _, bad := range []string{"sbx-short-3000", "sbx-k3f9a2xq7m", "app-k3f9a2xq7m-3000", "sbx-K3F9A2XQ7M-3000"} {
		if previewLabelRe.MatchString(bad) {
			t.Errorf("%s should not match", bad)
		}
	}
}
