package api

import (
	"archive/tar"
	"bytes"
	"io"
	"testing"
)

func TestFilterSandboxTar(t *testing.T) {
	var src bytes.Buffer
	tw := tar.NewWriter(&src)
	for _, f := range []string{"./app.py", "./node_modules/x/m.js", "./src/.git/HEAD", "./web/.next/cache/a", "./web/.next/server.js", "./requirements.txt"} {
		_ = tw.WriteHeader(&tar.Header{Name: f, Mode: 0o644, Size: 1, Typeflag: tar.TypeReg})
		_, _ = tw.Write([]byte("x"))
	}
	_ = tw.Close()
	var dst bytes.Buffer
	kept, err := filterSandboxTar(&src, &dst)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	tr := tar.NewReader(&dst)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		names = append(names, h.Name)
	}
	want := map[string]bool{"./app.py": true, "./web/.next/server.js": true, "./requirements.txt": true}
	if kept != 3 || len(names) != 3 {
		t.Fatalf("kept %d: %v", kept, names)
	}
	for _, n := range names {
		if !want[n] {
			t.Errorf("unexpected %s", n)
		}
	}
}
