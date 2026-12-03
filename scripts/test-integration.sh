#!/bin/sh
# End-to-end checks of `alm init` in real shells. Requires `alm` on PATH.
# Runs every shell that is installed (zsh, bash, fish).
set -eu

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
export ALM_FILE="$tmp/aliases.json"
fail=0
ran=0

check() { # shell name, script
  ran=$((ran + 1))
  : > "$ALM_FILE"
  if out=$("$1" -c "$2" 2>&1) && [ "$(printf '%s' "$out" | tail -n 1)" = "PASS" ]; then
    echo "ok   $1"
  else
    echo "FAIL $1"; printf '%s\n' "$out" | sed 's/^/     /'
    fail=1
  fi
}

posix='
  eval "$(alm init SHELL)"
  alm set greet "echo hello" >/dev/null
  [ "$(alias greet)" ] || { echo "alias not defined after set"; exit 1; }
  alm disable greet >/dev/null
  alias greet >/dev/null 2>&1 && { echo "alias still defined after disable"; exit 1; }
  alm enable greet >/dev/null
  alias greet >/dev/null 2>&1 || { echo "alias missing after enable"; exit 1; }
  alm del greet >/dev/null
  alias greet >/dev/null 2>&1 && { echo "alias still defined after rm"; exit 1; }
  EXTRA
  echo PASS'

if command -v zsh >/dev/null; then
  check zsh "autoload -Uz compinit && compinit -u -d $tmp/zcd; $(echo "$posix" | sed -e s/SHELL/zsh/ \
    -e 's/EXTRA/[ "${_comps[alm]}" = _alm ] || { echo "completion not registered"; exit 1; }/')"
fi
if command -v bash >/dev/null; then
  check bash "shopt -s expand_aliases; $(echo "$posix" | sed -e s/SHELL/bash/ \
    -e 's/EXTRA/complete -p alm >\/dev\/null || { echo "completion not registered"; exit 1; }/')"
fi
if command -v fish >/dev/null; then
  check fish '
    alm init fish | source
    alm set greet "echo hello" >/dev/null
    test (greet) = hello; or begin; echo "greet did not run"; exit 1; end
    alm disable greet >/dev/null
    functions -q greet; and begin; echo "still defined after disable"; exit 1; end
    alm enable greet >/dev/null
    functions -q greet; or begin; echo "missing after enable"; exit 1; end
    complete -C "alm en" | string match -q "enable*"; or begin; echo "no completion"; exit 1; end
    echo PASS'
fi

[ "$ran" -gt 0 ] || { echo "no shells found"; exit 1; }
exit $fail
