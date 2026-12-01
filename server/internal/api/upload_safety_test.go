package api

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"strings"
	"testing"
)

type entry struct {
	name string
	typ  byte
	body string
	mode int64
	link string
	size int64 // overrides len(body) in the header when >0
}

func buildTar(t *testing.T, gz bool, entries ...entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	var w io.Writer = &buf
	var g *gzip.Writer
	if gz {
		g = gzip.NewWriter(&buf)
		w = g
	}
	tw := tar.NewWriter(w)
	for _, e := range entries {
		h := &tar.Header{Name: e.name, Typeflag: e.typ, Mode: e.mode, Linkname: e.link, Format: tar.FormatPAX}
		if h.Mode == 0 {
			h.Mode = 0o644
		}
		if e.typ == tar.TypeReg {
			h.Size = int64(len(e.body))
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if e.typ == tar.TypeReg {
			tw.Write([]byte(e.body))
		}
	}
	tw.Close()
	if g != nil {
		g.Close()
	}
	return buf.Bytes()
}

func readBack(t *testing.T, gzData []byte) map[string]*tar.Header {
	t.Helper()
	gr, err := gzip.NewReader(bytes.NewReader(gzData))
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gr)
	out := map[string]*tar.Header{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		out[h.Name] = h
	}
}

func TestSanitizeUpload_KeepsFilesDropsLinks(t *testing.T) {
	in := buildTar(t, true,
		entry{name: "./", typ: tar.TypeDir},
		entry{name: "./index.html", typ: tar.TypeReg, body: "<h1>hi</h1>"},
		entry{name: "bin/run.sh", typ: tar.TypeReg, body: "echo", mode: 0o4755}, // setuid
		entry{name: "etc", typ: tar.TypeSymlink, link: "/etc"},
		entry{name: "pw", typ: tar.TypeLink, link: "/etc/passwd"},
		entry{name: "dev0", typ: tar.TypeChar},
	)
	var out bytes.Buffer
	st, err := sanitizeUploadArchive(bytes.NewReader(in), &out, defaultUploadLimits)
	if err != nil {
		t.Fatal(err)
	}
	if st.Files != 2 || st.Skipped != 3 {
		t.Fatalf("stats = %+v", st)
	}
	got := readBack(t, out.Bytes())
	if got["index.html"] == nil || got["bin/run.sh"] == nil {
		t.Fatalf("missing files: %v", got)
	}
	if m := got["bin/run.sh"].Mode; m != 0o755 {
		t.Fatalf("setuid not stripped: %o", m)
	}
	for n, h := range got {
		if h.Typeflag != tar.TypeReg && h.Typeflag != tar.TypeDir {
			t.Fatalf("%s survived with type %c", n, h.Typeflag)
		}
		if h.Uid != 0 || h.Gid != 0 {
			t.Fatalf("%s kept owner", n)
		}
	}
}

func TestSanitizeUpload_RejectsEscapes(t *testing.T) {
	for _, name := range []string{"../evil", "a/../../evil", "/etc/cron.d/x", "a\\..\\b", "bad\x01name"} {
		in := buildTar(t, true, entry{name: name, typ: tar.TypeReg, body: "x"})
		_, err := sanitizeUploadArchive(bytes.NewReader(in), io.Discard, defaultUploadLimits)
		if _, ok := err.(errUnsafeUpload); !ok {
			t.Fatalf("%q: want errUnsafeUpload, got %v", name, err)
		}
	}
	// Inner ".." that stays inside the root is fine.
	in := buildTar(t, true, entry{name: "a/../b.txt", typ: tar.TypeReg, body: "x"})
	if _, err := sanitizeUploadArchive(bytes.NewReader(in), io.Discard, defaultUploadLimits); err != nil {
		t.Fatalf("a/../b.txt: %v", err)
	}
}

func TestSanitizeUpload_PlainTarBecomesGzip(t *testing.T) {
	in := buildTar(t, false, entry{name: "app.py", typ: tar.TypeReg, body: "print(1)"})
	var out bytes.Buffer
	if _, err := sanitizeUploadArchive(bytes.NewReader(in), &out, defaultUploadLimits); err != nil {
		t.Fatal(err)
	}
	if got := readBack(t, out.Bytes()); got["app.py"] == nil {
		t.Fatal("app.py missing")
	}
}

func TestSanitizeUpload_Limits(t *testing.T) {
	lim := defaultUploadLimits
	lim.MaxTotal, lim.MaxFile, lim.MaxFiles, lim.MaxDepth = 10, 8, 2, 3

	cases := map[string][]entry{
		"total": {{name: "a", typ: tar.TypeReg, body: "123456"}, {name: "b", typ: tar.TypeReg, body: "123456"}},
		"file":  {{name: "a", typ: tar.TypeReg, body: "123456789"}},
		"count": {{name: "a", typ: tar.TypeReg}, {name: "b", typ: tar.TypeReg}, {name: "c", typ: tar.TypeReg}},
		"depth": {{name: "a/b/c/d", typ: tar.TypeReg, body: "x"}},
		"dupe":  {{name: "a", typ: tar.TypeReg}, {name: "./a", typ: tar.TypeReg}},
		"empty": {{name: "dir/", typ: tar.TypeDir}},
	}
	for name, es := range cases {
		in := buildTar(t, true, es...)
		_, err := sanitizeUploadArchive(bytes.NewReader(in), io.Discard, lim)
		if _, ok := err.(errUnsafeUpload); !ok {
			t.Fatalf("%s: want errUnsafeUpload, got %v", name, err)
		}
	}
}

func TestSanitizeUpload_GzipBomb(t *testing.T) {
	// 64 MB of zeros compresses to ~64 KB; the extracted cap must stop it.
	lim := defaultUploadLimits
	lim.MaxTotal = 16 << 20
	lim.MaxFile = 1 << 30
	var buf bytes.Buffer
	g := gzip.NewWriter(&buf)
	tw := tar.NewWriter(g)
	tw.WriteHeader(&tar.Header{Name: "zeros", Typeflag: tar.TypeReg, Size: 64 << 20, Mode: 0o644})
	tw.Write(make([]byte, 64<<20))
	tw.Close()
	g.Close()
	_, err := sanitizeUploadArchive(bytes.NewReader(buf.Bytes()), io.Discard, lim)
	if err == nil || !strings.Contains(err.Error(), "unpacked") {
		t.Fatalf("bomb not stopped: %v", err)
	}
}

func TestSanitizeUpload_Garbage(t *testing.T) {
	for _, in := range [][]byte{[]byte("not an archive at all, just text"), {0x1f, 0x8b, 0, 0}} {
		if _, err := sanitizeUploadArchive(bytes.NewReader(in), io.Discard, defaultUploadLimits); err == nil {
			t.Fatalf("garbage accepted: %q", in)
		}
	}
}
