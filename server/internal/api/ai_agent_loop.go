package api

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/serverme/serverme/server/internal/auth"
)

// ── Agent loop ───────────────────────────────────────────────────────────────
//
// One loop shared by the streaming chat and the JSON endpoint:
//
//	think → call tools → observe → … → answer
//
// Guards that keep it from spinning:
//   - an identical tool call (same name + args) is refused unless something
//     changed in between (a mutating tool ran), so the model can't poll;
//   - once a deploy starts, reading that project's logs/status is refused —
//     the build streams into the chat by itself after the reply;
//   - at most one project is created per turn;
//   - a cap on redeploy-type actions (maxRedeploys);
//   - when the step budget runs out, the model is asked for a final answer
//     with tools disabled, so a turn never ends silently.

type agentEmit func(event string, data any)

type agentLoopOpts struct {
	MaxSteps     int  // model round-trips
	AllowCreate  bool // build_project / deploy_github / deploy_template
	MaxRedeploys int  // redeploy_project / edit_project calls; <0 = unlimited
}

type agentLoopResult struct {
	Text    string           // final answer
	Msgs    []map[string]any // transcript including tool calls/results
	Touched string           // subdomain of a project whose deploy this loop started
	Steps   []agentStepRecord
	Created bool
}

type agentStepRecord struct {
	Tool   string `json:"tool"`
	Args   string `json:"args"`
	Result string `json:"result"`
}

var agentCreateTools = map[string]bool{"build_project": true, "deploy_github": true, "deploy_template": true}
var agentRedeployTools = map[string]bool{"redeploy_project": true, "edit_project": true}

// agentMutating tools change state; after one runs, re-reading is legitimate.
var agentMutating = map[string]bool{
	"build_project": true, "deploy_github": true, "deploy_template": true, "redeploy_project": true,
	"edit_project": true, "set_env": true, "attach_database": true, "stop_project": true, "update_build_settings": true,
}

// agentPollTools read a project's live state.
var agentPollTools = map[string]bool{"get_deploy_logs": true, "get_project": true}

func (s *Server) agentLoop(ctx context.Context, u *auth.AuthenticatedUser, msgs []map[string]any, emit agentEmit, o agentLoopOpts) agentLoopResult {
	if o.MaxSteps <= 0 {
		o.MaxSteps = agentMaxSteps
	}
	res := agentLoopResult{Msgs: msgs}
	lastCall := map[string]int{} // call key → mutation counter when last run
	mutations := 0
	redeploys := 0
	deploying := map[string]bool{} // project refs whose build started this loop

	for step := 0; step < o.MaxSteps; step++ {
		resp, err := s.deepseekAgentCall(ctx, res.Msgs, false)
		if err != nil {
			s.log.Warn().Err(err).Msg("agent: model call failed")
			res.Text = "Sorry — I hit a problem talking to the model. Please try again in a moment."
			return res
		}
		if len(resp.ToolCalls) == 0 {
			res.Text = resp.Content
			return res
		}
		res.Msgs = append(res.Msgs, map[string]any{"role": "assistant", "content": resp.Content, "tool_calls": resp.ToolCallsRaw})
		for _, tc := range resp.ToolCalls {
			var args map[string]any
			_ = json.Unmarshal([]byte(tc.Args), &args)
			if args == nil {
				args = map[string]any{}
			}
			emit("step", map[string]string{"tool": tc.Name, "args": tc.Args, "label": agentStepLabel(tc.Name, args)})

			result := ""
			key := tc.Name + "|" + canonicalArgs(args)
			ref := strings.ToLower(strings.TrimSpace(str(args["project"])))
			switch {
			case agentCreateTools[tc.Name] && (!o.AllowCreate || res.Created):
				result = jsonStr(map[string]any{"error": "already_built", "note": "A project was already created for this request (or creating one isn't allowed here). Don't create another — use the project you have and reply to the user."})
			case agentRedeployTools[tc.Name] && o.MaxRedeploys >= 0 && redeploys >= o.MaxRedeploys:
				result = jsonStr(map[string]any{"error": "redeploy_limit", "note": "You've already triggered a redeploy in this turn. Don't redeploy again; tell the user what you changed and that it's deploying."})
			case agentPollTools[tc.Name] && ref != "" && deploying[ref]:
				result = jsonStr(map[string]any{"status": "building", "note": "This project's build is running right now and its logs stream to the user automatically after your reply. Don't poll — reply to the user now."})
			default:
				if n, ok := lastCall[key]; ok && n == mutations {
					result = jsonStr(map[string]any{"error": "repeated_call", "note": "You already made this exact call and nothing has changed since. Use the earlier result, or reply to the user."})
					break
				}
				lastCall[key] = mutations
				result = s.runAgentTool(ctx, u, tc.Name, args)
				failed := strings.Contains(result, `"error"`)
				if agentMutating[tc.Name] && !failed {
					mutations++
				}
				if agentCreateTools[tc.Name] && !failed {
					res.Created = true
				}
				if agentRedeployTools[tc.Name] && !failed {
					redeploys++
				}
				// A tool that started a deploy: remember the project so the
				// caller can stream its build, and stop the model polling it.
				var rr map[string]any
				if !failed && json.Unmarshal([]byte(result), &rr) == nil {
					if sub, _ := rr["project"].(string); sub != "" {
						if st, _ := rr["status"].(string); strings.Contains(st, "deploy") {
							res.Touched = sub
							deploying[strings.ToLower(sub)] = true
							if ref != "" {
								deploying[ref] = true
							}
						}
					}
				}
			}
			emit("step_done", map[string]string{"tool": tc.Name, "ok": fmt.Sprint(!strings.Contains(result, `"error"`))})
			res.Steps = append(res.Steps, agentStepRecord{Tool: tc.Name, Args: tc.Args, Result: result})
			res.Msgs = append(res.Msgs, map[string]any{"role": "tool", "tool_call_id": tc.ID, "content": truncateToolResult(result)})
		}
	}

	// Out of steps: ask for a wrap-up with tools disabled.
	res.Msgs = append(res.Msgs, map[string]any{"role": "user", "content": "[system] You've used your tool budget for this turn. Reply to the user now: what you found, what you did (with URLs), and what's left. Do not call tools."})
	if resp, err := s.deepseekAgentCall(ctx, res.Msgs, true); err == nil && strings.TrimSpace(resp.Content) != "" {
		res.Text = resp.Content
	} else {
		res.Text = "I worked through several steps but couldn't finish everything in one go. Tell me which part to continue with."
	}
	return res
}

// canonicalArgs renders args with sorted keys so equal calls compare equal.
func canonicalArgs(args map[string]any) string {
	keys := make([]string, 0, len(args))
	for k := range args {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		v, _ := json.Marshal(args[k])
		b.WriteString(k + "=" + strings.ToLower(string(v)) + ";")
	}
	return b.String()
}

// truncateToolResult keeps tool output from blowing the context window.
func truncateToolResult(s string) string {
	const max = 12000
	if len(s) <= max {
		return s
	}
	return s[:max] + `…(truncated)`
}

// agentStepLabel is the human line shown in the chat for a running tool.
func agentStepLabel(name string, args map[string]any) string {
	p := str(args["project"])
	with := func(base string) string {
		if p != "" {
			return base + " · " + p
		}
		return base
	}
	switch name {
	case "list_projects":
		return "Looking at your projects"
	case "get_project":
		return with("Checking project")
	case "get_deploy_logs":
		return with("Reading deploy logs")
	case "account_status":
		return "Checking your plan and usage"
	case "redeploy_project":
		return with("Redeploying")
	case "edit_project":
		return with("Changing the code")
	case "build_project":
		return "Writing and deploying a new " + strings.ReplaceAll(str(args["kind"]), "-", " ") + " app"
	case "deploy_github":
		return "Deploying " + strings.TrimPrefix(str(args["repo_url"]), "https://github.com/")
	case "list_github_repos":
		if q := str(args["search"]); q != "" {
			return "Searching your GitHub repos for “" + q + "”"
		}
		return "Listing your GitHub repos"
	case "list_templates":
		return "Browsing templates"
	case "deploy_template":
		return "Deploying the " + str(args["slug"]) + " template"
	case "get_env":
		return with("Reading environment variables")
	case "set_env":
		return with("Setting " + str(args["key"]))
	case "update_build_settings":
		return with("Updating build settings")
	case "attach_database":
		return with("Adding a " + str(args["type"]) + " database")
	case "stop_project":
		return with("Stopping")
	case "list_databases":
		return "Looking at your databases"
	case "search_docs":
		return "Searching the docs for “" + str(args["query"]) + "”"
	}
	return name
}
