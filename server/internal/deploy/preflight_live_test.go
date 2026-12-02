package deploy

import (
	"context"
	"os"
	"testing"
	"time"
)

// Runs real containers: PREFLIGHT_LIVE=1 on a host with docker (+runsc).
func TestPreflightLive(t *testing.T) {
	if os.Getenv("PREFLIGHT_LIVE") != "1" {
		t.Skip("set PREFLIGHT_LIVE=1")
	}
	e := &Engine{}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	cases := []struct {
		name, lang string
		files      map[string]string
		env        map[string]string
		pass       bool
		stage      string
	}{
		{"py-good", "python", map[string]string{
			"Dockerfile": "FROM python:3.12-slim\nWORKDIR /app\nCOPY . .\nEXPOSE 8080\nCMD [\"python\",\"main.py\"]\n",
			"main.py":    "import os,http.server\nhttp.server.HTTPServer(('0.0.0.0',int(os.environ['PORT'])),http.server.SimpleHTTPRequestHandler).serve_forever()\n",
		}, nil, true, ""},
		{"py-loopback", "python", map[string]string{
			"Dockerfile": "FROM python:3.12-slim\nWORKDIR /app\nCOPY . .\nEXPOSE 8080\nCMD python main.py\n",
			"main.py":    "import http.server\nhttp.server.HTTPServer(('127.0.0.1',8080),http.server.SimpleHTTPRequestHandler).serve_forever()\n",
		}, nil, false, "start"},
		{"node-crash", "typescript", map[string]string{
			"Dockerfile":   "FROM node:20-slim\nWORKDIR /app\nCOPY . .\nRUN npm install\nCMD [\"node\",\"index.js\"]\n",
			"package.json": `{"name":"x","version":"1.0.0","scripts":{"start":"node index.js"},"dependencies":{"express":"^4.19.2"}}`,
			"index.js":     "const express = require('express');\nconst app = express();\napp.get('/', (req, res) => res.send(undefinedThing.name));\napp.listen(process.env.PORT, '0.0.0.0');\n",
		}, nil, false, "request"},
		// Regression: NODE_ENV=production made npm skip devDependencies, so
		// every TypeScript build failed with "tsc: not found" (2026-12-02).
		{"ts-build", "typescript", map[string]string{
			"Dockerfile":    "FROM node:20-slim\nWORKDIR /app\nCOPY package*.json ./\nRUN npm install\nCOPY . .\nRUN npm run build\nENV NODE_ENV=production\nEXPOSE 3000\nCMD [\"node\", \"dist/index.js\"]\n",
			"package.json":  `{"name":"x","version":"1.0.0","scripts":{"build":"tsc","start":"node dist/index.js"},"dependencies":{"express":"4.19.2"},"devDependencies":{"typescript":"5.4.5","@types/express":"4.17.21","@types/node":"20.14.2"}}`,
			"tsconfig.json": `{"compilerOptions":{"target":"ES2020","module":"commonjs","outDir":"dist","rootDir":"src","esModuleInterop":true,"skipLibCheck":true},"include":["src/**/*.ts"]}`,
			"src/index.ts":  "import express from 'express';\nconst app = express();\napp.get('/', (_req, res) => { res.json({ ok: true, env: process.env.NODE_ENV }); });\napp.listen(Number(process.env.PORT) || 3000, '0.0.0.0');\n",
		}, map[string]string{"NODE_ENV": "production"}, true, ""},
		// Bots/workers (no EXPOSE) are built but never started: a second copy
		// running with the user's real token would double-poll / double-send.
		{"bot-not-started", "python", map[string]string{
			"Dockerfile": "FROM python:3.12-slim\nWORKDIR /app\nCOPY . .\nCMD [\"python\",\"bot.py\"]\n",
			"bot.py":     "raise SystemExit('would have started the bot')\n",
		}, nil, true, ""},
	}
	for _, c := range cases {
		r := e.PreflightCodegen(ctx, c.lang, c.files, c.env, func(s string) { t.Logf("[%s] %s", c.name, s) })
		t.Logf("[%s] passed=%v inconclusive=%v stage=%s summary=%q took=%s\n%s", c.name, r.Passed, r.Inconclusive, r.Stage, r.Summary, r.Duration.Round(time.Second), r.Log)
		if r.Passed != c.pass || r.Inconclusive || (!c.pass && r.Stage != c.stage) {
			t.Errorf("[%s] unexpected result", c.name)
		}
	}
}
