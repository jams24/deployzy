# Shown once per interactive shell in a Deployzy AI-agents sandbox.
export DZ_MOTD_SHOWN=1
mkdir -p "$HOME" 2>/dev/null
b=$'\e[1m'; d=$'\e[2m'; c=$'\e[38;5;69m'; g=$'\e[38;5;42m'; r=$'\e[0m'
echo
echo "  ${c}▍${r}${b}Deployzy sandbox · AI coding agents${r}"
echo
case "$ANTHROPIC_BASE_URL" in *deployzy*) ca="${g}✓ your saved Anthropic key, via the Deployzy gateway${r}";; *) ca="${d}log in with your Claude plan, or save a key in Deployzy${r}";; esac
case "$OPENAI_BASE_URL" in *deployzy*) co="${g}✓ your saved OpenAI key, via the Deployzy gateway${r}";; *) co="${d}'codex login', or save a key in Deployzy${r}";; esac
echo "  ${g}claude${r}     Claude Code   $ca"
echo "  ${g}codex${r}      OpenAI Codex  $co"
if [ -n "$DEPLOYZY_AI_PROVIDERS" ]; then oo="${g}✓ $(echo "$DEPLOYZY_AI_PROVIDERS" | sed 's/,/, /g') via the Deployzy gateway${r}"; else oo="${d}save a key in Deployzy, or run /connect inside opencode${r}"; fi
echo "  ${g}opencode${r}   opencode      $oo"
echo
echo "  ${d}Your files live in${r} /workspace${d}. Serve on 0.0.0.0 and open the port from${r}"
echo "  ${d}the sandbox card for a live preview — or hit Deploy to ship /workspace.${r}"
echo
