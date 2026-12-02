package deploy

import (
	"strings"
	"testing"
)

func TestPlanPreflight(t *testing.T) {
	p := planPreflight("python", map[string]string{
		"Dockerfile":       "FROM python:3.12-slim\nWORKDIR /srv\nCOPY . .\nRUN pip install -r requirements.txt\nEXPOSE 8000\nCMD [\"uvicorn\", \"main:app\", \"--host\", \"0.0.0.0\", \"--port\", \"8000\"]\n",
		"requirements.txt": "fastapi\n",
	})
	if !p.serves || p.image != "python:3.12-slim" || p.port != 8000 || p.workdir != "/srv" || p.start != "uvicorn main:app --host 0.0.0.0 --port 8000" || p.install == "" {
		t.Fatalf("%+v", p)
	}
	n := planPreflight("typescript", map[string]string{
		"Dockerfile":   "FROM node:20-alpine AS build\nWORKDIR /app\nRUN npm install\nFROM node:20-alpine\nCOPY --from=build /app/dist ./dist\nCMD node dist/index.js\n",
		"package.json": `{"scripts":{"build":"tsc","start":"node dist/index.js"}}`,
	})
	if n.serves || n.image != "node:20-alpine" || n.port != 8080 || n.build != "npm run build" || n.start != "npm start" {
		t.Fatalf("%+v", n)
	}
	if got := cmdToShell(`["sh","-c","node server.js --port $PORT"]`); got != "node server.js --port $PORT" {
		t.Fatal(got)
	}
	if got := planPreflight("typescript", map[string]string{"Dockerfile": "FROM ghcr.io/x/y\n"}).image; got != "node:20-slim" {
		t.Fatal(got)
	}
}

func TestErrorHint(t *testing.T) {
	cases := map[string]string{
		"> tsc\n\nsrc/index.ts(4,21): error TS2307: Cannot find module 'cors'.\nFound 1 error.":                        "src/index.ts(4,21): error TS2307: Cannot find module 'cors'.",
		"Traceback (most recent call last):\n  File \"main.py\", line 1\nModuleNotFoundError: No module named 'flask'": "ModuleNotFoundError: No module named 'flask'",
		"npm warn deprecated x\nsomething went wrong: Error: boom":                                                     "something went wrong: Error: boom",
		"all good\n": "",
	}
	for in, want := range cases {
		if got := ErrorHint(in); got != want {
			t.Errorf("ErrorHint(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPreflightServes(t *testing.T) {
	cases := []struct {
		name  string
		files map[string]string
		want  bool
	}{
		{"expose", map[string]string{"Dockerfile": "FROM node:20\nEXPOSE 3000\n"}, true},
		{"reads PORT, no EXPOSE", map[string]string{"Dockerfile": "FROM node:20\n", "index.js": "app.listen(process.env.PORT)"}, true},
		{"python environ", map[string]string{"Dockerfile": "FROM python:3.12\n", "main.py": "port = int(os.environ.get('PORT', 8000))"}, true},
		{"worker", map[string]string{"Dockerfile": "FROM python:3.12\n", "main.py": "while True: pass"}, false},
		{"telegram bot with health port", map[string]string{"Dockerfile": "FROM node:20\nEXPOSE 3000\n",
			"package.json": `{"dependencies":{"telegraf":"^4"}}`, "index.js": "http.createServer().listen(process.env.PORT)"}, false},
		{"python discord bot", map[string]string{"Dockerfile": "FROM python:3.12\n", "requirements.txt": "discord.py==2.3\n", "bot.py": "import discord\n"}, false},
		{"aiogram import", map[string]string{"Dockerfile": "FROM python:3.12\nEXPOSE 8080\n", "bot.py": "from aiogram import Bot\n"}, false},
	}
	for _, c := range cases {
		lang := "typescript"
		if strings.Contains(c.files["Dockerfile"], "python") {
			lang = "python"
		}
		if got := planPreflight(lang, c.files).serves; got != c.want {
			t.Errorf("%s: serves=%v, want %v", c.name, got, c.want)
		}
	}
}
