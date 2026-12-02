package deploy

import "testing"

func TestPlanPreflight(t *testing.T) {
	p := planPreflight("python", map[string]string{
		"Dockerfile":       "FROM python:3.12-slim\nWORKDIR /srv\nCOPY . .\nRUN pip install -r requirements.txt\nEXPOSE 8000\nCMD [\"uvicorn\", \"main:app\", \"--host\", \"0.0.0.0\", \"--port\", \"8000\"]\n",
		"requirements.txt": "fastapi\n",
	})
	if p.image != "python:3.12-slim" || p.port != 8000 || p.workdir != "/srv" || p.start != "uvicorn main:app --host 0.0.0.0 --port 8000" || p.install == "" {
		t.Fatalf("%+v", p)
	}
	n := planPreflight("typescript", map[string]string{
		"Dockerfile":   "FROM node:20-alpine AS build\nWORKDIR /app\nRUN npm install\nFROM node:20-alpine\nCOPY --from=build /app/dist ./dist\nCMD node dist/index.js\n",
		"package.json": `{"scripts":{"build":"tsc","start":"node dist/index.js"}}`,
	})
	if n.image != "node:20-alpine" || n.port != 8080 || n.build != "npm run build" || n.start != "npm start" {
		t.Fatalf("%+v", n)
	}
	if got := cmdToShell(`["sh","-c","node server.js --port $PORT"]`); got != "node server.js --port $PORT" {
		t.Fatal(got)
	}
	if got := planPreflight("typescript", map[string]string{"Dockerfile": "FROM ghcr.io/x/y\n"}).image; got != "node:20-slim" {
		t.Fatal(got)
	}
}
