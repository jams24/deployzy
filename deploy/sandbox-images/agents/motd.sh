# Shown once per interactive shell in a Deployzy AI-agents sandbox.
export DZ_MOTD_SHOWN=1
mkdir -p "$HOME" 2>/dev/null
b=$'\e[1m'; d=$'\e[2m'; c=$'\e[38;5;69m'; g=$'\e[38;5;42m'; r=$'\e[0m'
echo
echo "  ${c}▍${r}${b}Deployzy sandbox · AI coding agents${r}"
echo
echo "  ${g}claude${r}     Claude Code   ${d}(ANTHROPIC_API_KEY, or log in with your Claude plan)${r}"
echo "  ${g}codex${r}      OpenAI Codex  ${d}(OPENAI_API_KEY, or 'codex login')${r}"
echo "  ${g}opencode${r}   opencode      ${d}(any provider key)${r}"
echo
echo "  ${d}Your files live in${r} /workspace${d}. Serve on 0.0.0.0 and open the port from${r}"
echo "  ${d}the sandbox card for a live preview — or hit Deploy to ship /workspace.${r}"
echo
