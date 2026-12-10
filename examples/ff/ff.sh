#!/usr/bin/env bash
# ff — find a file or folder by part of its name, then go to it, print its path or open it
#
#   ff bbb.zip                list matches, best first
#   ff cd bbb.zip             cd to it (a file's folder); asks when there are several
#   ff path bbb.zip           print its full path (-c also copies it)
#   ff open bbb.zip           open it (-r shows it in Finder / the file manager instead)
#   ff edit notes.md          open it in $VISUAL / $EDITOR
#
# Give several words to narrow it down: the last one matches the name, the
# others anywhere in the path, so `ff cd ddd bbb` finds .../ddddddd/bbb.zip.
# Case is ignored. Use * and ? for globs: ff '*.zip' (quote them).
#
# Options:
#   -d, --dirs        folders only           -f, --files       files only
#   -i, --in DIR      search DIR (default: your home folder)
#   -a, --all         also search ignored folders (node_modules, .git, Library, caches …)
#   -n, --limit N     show at most N matches (default 30)
#   -1, --first       take the best match without asking
#   -c, --copy        (path) also copy the path to the clipboard
#   -r, --reveal      (open) show it in Finder instead of opening it
#
# Uses Spotlight (mdfind) on macOS when it has the answer, otherwise `find`.
# Picks with fzf when it is installed, otherwise with a numbered menu.
# `ff cd` changes your shell's directory through alm's shell integration;
# without it, it prints the folder instead.
#
# alm:complete: cd[Go to a file's folder, or into a folder] path[Print the full path] open[Open it] edit[Open it in $EDITOR] ls[List matches] -d[Folders only] --dirs -f[Files only] --files -i[Search this folder] --in -a[Also search node_modules, .git, Library, caches] --all -n[Max matches] --limit -1[Take the best match] --first -c[Copy the path] --copy -r[Reveal in Finder] --reveal --help
# alm:complete -i: @dirs
# alm:complete --in: @dirs
# alm:complete -n: 10 30 100
# alm:complete --limit: 10 30 100
set -euo pipefail

usage() { awk 'NR > 1 { if (/^# alm:/) exit; sub(/^# ?/, ""); print }' "$0"; }
die() { echo "ff: $*" >&2; exit 1; }

action=ls kind= root=$HOME all=0 limit=30 first=0 copy=0 reveal=0
case "${1:-}" in
  ls|list|cd|path|open|edit) action=$1; shift ;;
esac
terms=()
while [ $# -gt 0 ]; do
  case "$1" in
    -h|--help) usage; exit 0 ;;
    -d|--dirs) kind=d ;;
    -f|--files) kind=f ;;
    -a|--all) all=1 ;;
    -1|--first) first=1 ;;
    -c|--copy) copy=1 ;;
    -r|--reveal) reveal=1 ;;
    -i|--in) [ $# -ge 2 ] || die "$1 needs a folder"; root=$2; shift ;;
    --in=*) root=${1#*=} ;;
    -n|--limit) [ $# -ge 2 ] || die "$1 needs a number"; limit=$2; shift ;;
    --limit=*) limit=${1#*=} ;;
    --) shift; terms+=("$@"); break ;;
    -?*) die "unknown option '$1' (see --help)" ;;
    *) terms+=("$1") ;;
  esac
  shift
done
[ ${#terms[@]} -gt 0 ] || { usage >&2; exit 2; }
[[ $limit =~ ^[1-9][0-9]*$ ]] || die "--limit takes a number"
root=${root/#\~/$HOME}
[ -d "$root" ] || die "no such folder: $root"
root=$(cd "$root" && pwd -P)

name=${terms[${#terms[@]}-1]}
# The longest run of plain characters in the name, for mdfind / find to search on.
literal=$(printf '%s' "$name" | tr '*?[]' '\n\n\n\n' | awk 'length > length(best) { best = $0 } END { print best }')
[ -n "$literal" ] || die "give at least part of a name, not just wildcards"

# Folders not worth searching (huge, or never what you mean), unless --all.
skip=(node_modules .git .hg .svn Library .Trash .cache .npm .pnpm-store .yarn .gradle .m2 .cargo .rustup .venv venv __pycache__ Pods DerivedData .next .nuxt .turbo dist-newstyle)

spotlight() {
  [ "$all" = 0 ] && command -v mdfind >/dev/null 2>&1 || return 0
  mdfind -onlyin "$root" -name "$literal" 2>/dev/null || true
}

walk() {
  if [ "$all" = 1 ]; then
    find "$root" -iname "*$literal*" 2>/dev/null || true
  else
    local prune=() s
    for s in "${skip[@]}"; do prune+=(-name "$s" -o); done
    find "$root" \( "${prune[@]}" -false \) -prune -o -iname "*$literal*" -print 2>/dev/null || true
  fi
}

# Keep paths that match every term (last one against the name, the rest
# anywhere below the root), skip ignored folders, then rank: exact name,
# name prefix, name substring, then shorter paths first.
rank() {
  local IFS=$'\037'
  awk -v root="$root" -v terms="${terms[*]}" -v skip="${skip[*]}" -v all="$all" '
    function glob(t,   r, i, c) {
      r = ""
      for (i = 1; i <= length(t); i++) {
        c = substr(t, i, 1)
        if (c == "*") r = r ".*"
        else if (c == "?") r = r "."
        else if (index("\\^$.|+(){}[]", c)) r = r "\\" c
        else r = r c
      }
      return r
    }
    BEGIN {
      n = split(tolower(terms), t, "\037")
      ns = split(skip, s, "\037"); for (i = 1; i <= ns; i++) skipped["/" s[i] "/"] = 1
    }
    {
      path = $0; rel = substr(path, length(root) + 2); if (rel == "") next
      lrel = tolower(rel); base = lrel; sub(/.*\//, "", base)
      if (!all) for (k in skipped) if (index("/" lrel "/", k)) next
      for (i = 1; i < n; i++) {
        if (t[i] ~ /[*?]/) { if (lrel !~ glob(t[i])) next }
        else if (!index(lrel, t[i])) next
      }
      last = t[n]
      if (last ~ /[*?]/) { if (base !~ ("^" glob(last) "$")) next; score = 1 }
      else if (base == last) score = 0
      else if (index(base, last) == 1) score = 1
      else if (index(base, last)) score = 2
      else next
      printf "%d\t%06d\t%s\n", score, length(rel), path
    }' | sort -t $'\t' -k1,1n -k2,2n -k3,3 | cut -f3-
}

matches=()
collect() {
  local p
  while IFS= read -r p; do
    case "$kind" in
      d) [ -d "$p" ] || continue ;;
      f) [ -d "$p" ] && continue ;;
    esac
    matches+=("$p")
    [ ${#matches[@]} -lt "$limit" ] || break
  done
}
# Spotlight first (instant); `find` when it has nothing (hidden folders,
# unindexed disks, Linux).
collect < <(spotlight | rank)
[ ${#matches[@]} -gt 0 ] || collect < <(walk | rank)

pretty() { case "$1" in "$HOME"/*) printf '~%s' "${1#"$HOME"}" ;; *) printf '%s' "$1" ;; esac; }
label() { if [ -d "$1" ]; then printf '%s/' "$(pretty "$1")"; else pretty "$1"; fi; }

if [ ${#matches[@]} -eq 0 ]; then
  hint=; [ "$all" = 1 ] || hint=" (--all also searches node_modules, .git, Library and caches)"
  die "nothing matches '${terms[*]}' in $(pretty "$root")$hint"
fi

if [ "$action" = ls ]; then
  for p in "${matches[@]}"; do label "$p"; echo; done
  exit 0
fi

pick() {
  if [ ${#matches[@]} -eq 1 ] || [ "$first" = 1 ]; then
    chosen=${matches[0]}
    return
  fi
  [ -r /dev/tty ] && [ -t 2 ] || die "${#matches[@]} matches; add a word to narrow it down, or use --first"
  if command -v fzf >/dev/null 2>&1; then
    local line
    line=$(for p in "${matches[@]}"; do label "$p"; echo; done | fzf --height=40% --reverse --prompt="ff> " </dev/tty) || exit 130
    line=${line%/}
    case "$line" in "~"/*) chosen=$HOME${line#\~} ;; *) chosen=$line ;; esac
    return
  fi
  local i=1 reply
  for p in "${matches[@]}"; do printf '%3d  %s\n' "$i" "$(label "$p")" >&2; i=$((i + 1)); done
  printf 'pick 1-%d (Enter = 1): ' "${#matches[@]}" >&2
  read -r reply </dev/tty || exit 130
  reply=${reply:-1}
  [[ $reply =~ ^[0-9]+$ ]] && [ "$reply" -ge 1 ] && [ "$reply" -le ${#matches[@]} ] || die "no match number $reply"
  chosen=${matches[$((reply - 1))]}
}

chosen=
pick

copy_text() {
  local c
  for c in pbcopy wl-copy "xclip -selection clipboard" "xsel --clipboard --input" clip.exe; do
    if command -v "${c%% *}" >/dev/null 2>&1; then printf '%s' "$1" | $c && echo "copied to the clipboard" >&2 && return; fi
  done
  echo "ff: no clipboard tool found (pbcopy, wl-copy, xclip, xsel)" >&2
}

opener() {
  if command -v open >/dev/null 2>&1; then echo open
  elif command -v xdg-open >/dev/null 2>&1; then echo xdg-open
  else die "no 'open' or 'xdg-open' to open it with"; fi
}

case "$action" in
  path)
    printf '%s\n' "$chosen"
    [ "$copy" = 0 ] || copy_text "$chosen" ;;
  cd)
    dir=$chosen
    [ -d "$dir" ] || dir=$(dirname "$chosen")
    if [ -n "${ALM_CD_FILE:-}" ]; then
      printf '%s' "$dir" >"$ALM_CD_FILE"
      echo "→ $(pretty "$dir")" >&2
    else
      printf '%s\n' "$dir"
      echo "ff: run it through alm's shell integration to cd (eval \"\$(alm init zsh)\"), or: cd \"\$(ff path …)\"" >&2
    fi ;;
  open)
    if [ "$reveal" = 1 ] && [ "$(opener)" = open ]; then open -R "$chosen"
    elif [ "$reveal" = 1 ]; then xdg-open "$(dirname "$chosen")"
    else "$(opener)" "$chosen"; fi ;;
  edit)
    ed=${VISUAL:-${EDITOR:-}}
    if [ -n "$ed" ]; then $ed "$chosen"
    elif command -v open >/dev/null 2>&1; then open -t "$chosen"
    else vi "$chosen"; fi ;;
esac
