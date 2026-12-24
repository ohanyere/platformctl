#!/bin/sh
# Exercise the built CLI without loading a developer's config or kubeconfig.
set -eu
HOME=$(mktemp -d)
export HOME KUBECONFIG="$HOME/unused"
unset PLATFORMCTL_TEAM PLATFORMCTL_NAMESPACE PLATFORMCTL_CONTEXT PLATFORMCTL_IDP_ENDPOINT
"$1" db create orders --team pay --namespace dev --owner-type agent --owner-id bot --dry-run > "$HOME/preview.yaml"
diff -u cmd/testdata/create.yaml "$HOME/preview.yaml"
code=0
"$1" db create orders --team pay --owner-type agent --dry-run > "$HOME/out" 2> "$HOME/err" || code=$?
test "$code" -eq 1
test ! -s "$HOME/out"
grep -q -- '--owner-id' "$HOME/err"
"$1" completion bash > "$HOME/platformctl.bash"
bash -n "$HOME/platformctl.bash"
"$1" completion zsh > "$HOME/_platformctl"
grep -q platformctl "$HOME/_platformctl"
if command -v zsh >/dev/null; then
    zsh -n "$HOME/_platformctl"
fi
