package api

import "testing"

func TestFrameworkFromRootFiles(t *testing.T) {
	cases := map[string][]string{
		"Next.js":     {"package.json", "next.config.mjs", "app"},
		"Vite":        {"package.json", "vite.config.ts", "index.html"},
		"Django":      {"manage.py", "requirements.txt"},
		"Python":      {"requirements.txt", "main.py"},
		"Go":          {"go.mod", "main.go", "Dockerfile"},
		"Node.js":     {"package.json", "server.js"},
		"Docker":      {"Dockerfile", "README.md"},
		"Static site": {"index.html", "style.css"},
		"":            {"README.md"},
	}
	for want, files := range cases {
		if got := frameworkFromRootFiles(files); got != want {
			t.Errorf("%v → %q, want %q", files, got, want)
		}
	}
}
