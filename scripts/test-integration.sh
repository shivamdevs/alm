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
  rm -rf "$tmp/scripts"
  : > "$ALM_FILE"
  if out=$("$1" -c "$2" 2>&1) && [ "$(printf '%s' "$out" | tail -n 1)" = "PASS" ]; then
    echo "ok   $1"
  else
    echo "FAIL $1"; printf '%s\n' "$out" | sed 's/^/     /'
    fail=1
  fi
}

# A script alias with declared completions, shared by every shell.
svc='#!/bin/sh
# alm:complete: start[Start it] stop
# alm:complete start: fast slow
echo "svc:$*"'
printf '%s\n' "$svc" > "$tmp/svc.sh"
# A script that moves the calling shell (through $ALM_CD_FILE).
printf '#!/bin/sh\nprintf "%%s" "$1" > "$ALM_CD_FILE"\n' > "$tmp/hop.sh"
mkdir -p "$tmp/dest dir"

# Shared by zsh and bash. SPECIFIC is replaced with shell-specific checks.
posix='
  fail() { echo "$1"; exit 1; }
  eval "$(alm init SHELL)"
  alm set greet "echo hello" >/dev/null
  [ "$(alias greet)" ] || fail "alias not defined after set"
  alm disable greet >/dev/null
  alias greet >/dev/null 2>&1 && fail "alias still defined after disable"
  alm enable greet >/dev/null
  alias greet >/dev/null 2>&1 || fail "alias missing after enable"
  alm del greet >/dev/null
  alias greet >/dev/null 2>&1 && fail "alias still defined after rm"

  alm script svc < "TMP/svc.sh" >/dev/null || fail "script not saved"
  [ "$(eval svc start fast)" = "svc:start fast" ] || fail "script alias did not run"
  [ "$(alm run svc stop)" = "svc:stop" ] || fail "alm run did not run the script"
  [ "$(alm __complete script plain svc "" start | tr "\n" " ")" = "fast slow " ] || fail "engine: wrong candidates"
  alm script hop < "TMP/hop.sh" >/dev/null || fail "hop not saved"
  cd / && eval hop "\"TMP/dest dir\"" || fail "hop failed"
  [ "$(pwd -P)" = "$(cd "TMP/dest dir" && pwd -P)" ] || fail "script alias did not cd the shell (in $PWD)"
  cd / && eval svc stop >/dev/null && [ "$PWD" = / ] || fail "a script that writes nothing moved the shell"
  alm rm hop >/dev/null
  SPECIFIC
  alm rm svc >/dev/null
  alias svc >/dev/null 2>&1 && fail "script alias still defined after rm"
  echo PASS'

zsh_checks='[ "${_comps[alm]}" = _alm ] || fail "alm completion not registered"
  [ "${_comps[svc]}" = _alm_script_alias ] || fail "script completion not registered"'
bash_checks='complete -p alm >/dev/null || fail "alm completion not registered"
  complete -p svc | grep -q _alm_script_alias || fail "script completion not registered"
  COMP_WORDS=(svc st); COMP_CWORD=1; _alm_script_alias
  [ "${COMPREPLY[*]}" = "start stop" ] || fail "bash: got [${COMPREPLY[*]}]"
  COMP_WORDS=(alm run svc start ""); COMP_CWORD=4; _alm_complete
  [ "${COMPREPLY[*]}" = "fast slow" ] || fail "bash run: got [${COMPREPLY[*]}]"'

render() { # shell, checks
  printf '%s' "$posix" | sed -e "s|SHELL|$1|" -e "s|TMP|$tmp|" | REPL="$2" awk '{ if ($0 ~ /SPECIFIC/) print ENVIRON["REPL"]; else print }'
}

if command -v zsh >/dev/null; then
  check zsh "autoload -Uz compinit && compinit -u -d $tmp/zcd
$(render zsh "$zsh_checks")"
fi
if command -v bash >/dev/null; then
  check bash "shopt -s expand_aliases
$(render bash "$bash_checks")"
fi
if command -v fish >/dev/null; then
  check fish "
    function fail; echo \$argv; exit 1; end
    alm init fish | source
    alm set greet 'echo hello' >/dev/null
    test (greet) = hello; or fail 'greet did not run'
    alm disable greet >/dev/null
    functions -q greet; and fail 'still defined after disable'
    alm enable greet >/dev/null
    functions -q greet; or fail 'missing after enable'
    complete -C 'alm en' | string match -q 'enable*'; or fail 'no completion'
    alm script svc < $tmp/svc.sh >/dev/null; or fail 'script not saved'
    test (svc start fast) = 'svc:start fast'; or fail 'script function did not run'
    complete -C 'svc st' | string match -q 'start*'; or fail 'no script completion'
    complete -C 'svc start ' | string match -q 'fast*'; or fail 'no nested script completion'
    complete -C 'alm run svc st' | string match -q 'start*'; or fail 'no alm run completion'
    alm script hop < $tmp/hop.sh >/dev/null; or fail 'hop not saved'
    cd /; hop '$tmp/dest dir'; or fail 'hop failed'
    test (pwd -P) = (realpath '$tmp/dest dir'); or fail 'script function did not cd the shell'
    cd /; svc stop >/dev/null; test \$PWD = /; or fail 'a script that writes nothing moved the shell'
    alm rm svc >/dev/null
    functions -q svc; and fail 'svc still defined after rm'
    echo PASS"
fi

[ "$ran" -gt 0 ] || { echo "no shells found"; exit 1; }
exit $fail
