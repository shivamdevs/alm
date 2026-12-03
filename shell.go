package main

import (
	"bufio"
	"io"
	"strings"
)

// posixQuote single-quotes s for sh/bash/zsh.
func posixQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// fishQuote single-quotes s for fish.
func fishQuote(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, "'", `\'`)
	return "'" + s + "'"
}

// psQuote single-quotes s for PowerShell (which also treats curly quotes as quotes).
func psQuote(s string) string {
	r := strings.NewReplacer("'", "''", "\u2018", "\u2018\u2018", "\u2019", "\u2019\u2019", "\u201a", "\u201a\u201a", "\u201b", "\u201b\u201b")
	return "'" + r.Replace(s) + "'"
}

// renderAliases emits shell code defining the given aliases and recording
// their names in _alm_names so they can be unset on the next reload.
func renderAliases(shell string, aliases []Alias) string {
	var b strings.Builder
	if shell == "powershell" {
		b.WriteString(psDefineHelper)
		b.WriteString("$global:__almNames = @()\n")
		for _, a := range aliases {
			// Like a POSIX alias, extra arguments are appended to the command text.
			b.WriteString("__alm_define " + psQuote(a.Name) + " " + psQuote(a.Command+" @args") + "\n")
		}
		return b.String()
	}
	names := make([]string, 0, len(aliases))
	for _, a := range aliases {
		switch shell {
		case "fish":
			b.WriteString("alias " + fishQuote(a.Name) + " " + fishQuote(a.Command) + "\n")
		default:
			b.WriteString("alias -- " + a.Name + "=" + posixQuote(a.Command) + "\n")
		}
		names = append(names, a.Name)
	}
	if shell == "fish" {
		b.WriteString("set -g _alm_names")
		for _, n := range names {
			b.WriteString(" " + fishQuote(n))
		}
		b.WriteString("\n")
	} else {
		b.WriteString("_alm_names=(")
		for i, n := range names {
			if i > 0 {
				b.WriteString(" ")
			}
			b.WriteString(posixQuote(n))
		}
		b.WriteString(")\n")
	}
	return b.String()
}

// pattern returns "name|alias1|alias2" for a command (sep "|" or " ").
func pattern(name, sep string) string {
	c := lookup(name)
	return strings.Join(append([]string{c.name}, c.aliases...), sep)
}

func mutatingWords(sep string) string {
	var out []string
	for _, c := range commands {
		if c.mutating {
			out = append(out, c.name)
			out = append(out, c.aliases...)
		}
	}
	return strings.Join(out, sep)
}

func expand(tpl, sep string) string {
	r := []string{"@mutating@", mutatingWords(sep)}
	for _, c := range commands {
		r = append(r, "@"+c.name+"@", pattern(c.name, sep))
	}
	return strings.NewReplacer(r...).Replace(tpl)
}

func initScript(shell string) string {
	switch shell {
	case "zsh":
		return expand(zshInit, "|") + expand(zshCompletion, "|") + zshCompdef
	case "bash":
		return expand(bashInit, "|") + completionScript("bash")
	case "fish":
		return expand(fishInit, " ") + completionScript("fish")
	case "powershell":
		file, _ := storePath()
		return strings.Replace(psInit, "@file@", psQuote(file), 1) + completionScript("powershell")
	}
	return ""
}

func completionScript(shell string) string {
	switch shell {
	case "zsh":
		return "#compdef alm\n" + expand(zshCompletion, "|") + zshCompletionTail
	case "bash":
		return expand(bashCompletion, "|")
	case "fish":
		return expand(fishCompletion, " ")
	case "powershell":
		return expand(psCompletion, "|")
	}
	return ""
}

const zshInit = `# alm shell integration for zsh — https://github.com/shivamdevs/alm
typeset -ga _alm_names
_alm_reload() {
  local _n
  for _n in "${_alm_names[@]}"; do unalias -- "$_n" 2>/dev/null; done
  _alm_names=()
  eval "$(command alm export zsh)"
}
alm() {
  ALM_WRAPPED=1 command alm "$@"
  local _rc=$?
  case "$1" in
    (@mutating@) _alm_reload ;;
  esac
  return $_rc
}
_alm_reload
`

const zshCompletion = `_alm() {
  local -a items
  if (( CURRENT == 2 )); then
    items=(${(f)"$(command alm __complete commands zsh 2>/dev/null)"})
    _describe -t commands 'alm command' items
    return
  fi
  local sub=${words[2]}
  shift words; (( CURRENT-- ))
  case $sub in
    (@ls@)
      _arguments -s \
        '(-a --all -d --disabled)'{-a,--all}'[show all aliases, including disabled]' \
        '(-a --all -d --disabled)'{-d,--disabled}'[show only disabled aliases]' \
        '--names[print names only]' \
        '--json[print JSON]' ;;
    (@set@)
      if (( CURRENT == 2 )); then
        if [[ $PREFIX == -* ]]; then
          _arguments '-m[attach a note to the alias]:note:'
        else
          items=(${(f)"$(command alm __complete all zsh 2>/dev/null)"})
          (( ${#items} )) && _describe -t aliases 'existing alias (will be updated)' items
          _message 'new alias name'
        fi
      elif (( CURRENT > 2 )); then
        shift 2 words; (( CURRENT -= 2 ))
        [[ -n $compstate[quote] ]] && compset -q
        _normal
      fi ;;
    (@disable@)
      items=(${(f)"$(command alm __complete active zsh 2>/dev/null)"})
      _describe -t aliases 'active alias' items ;;
    (@enable@)
      items=(${(f)"$(command alm __complete disabled zsh 2>/dev/null)"})
      _describe -t aliases 'disabled alias' items ;;
    (@rm@)
      items=(${(f)"$(command alm __complete all zsh 2>/dev/null)"})
      _describe -t aliases 'alias' items ;;
    (@show@|@rename@)
      if (( CURRENT == 2 )); then
        items=(${(f)"$(command alm __complete all zsh 2>/dev/null)"})
        _describe -t aliases 'alias' items
      fi ;;
    (init|completion)
      (( CURRENT == 2 )) && _values 'shell' zsh bash fish ;;
    (export)
      (( CURRENT == 2 )) && _values 'format' zsh bash fish json ;;
    (import)
      _arguments \
        '--disabled[import as disabled]' \
        '(-f --force)'{-f,--force}'[overwrite existing aliases]' \
        '1:alias file:_files' ;;
  esac
}
`

// zshCompletionTail makes `alm completion zsh` work both as an autoloaded
// _alm file in $fpath and when sourced directly.
const zshCompletionTail = `if [ "$funcstack[1]" = "_alm" ]; then
  _alm "$@"
elif (( $+functions[compdef] )); then
  compdef _alm alm
fi
`

const zshCompdef = `if (( $+functions[compdef] )); then
  compdef _alm alm
else
  _alm_compdef_later() {
    (( $+functions[compdef] )) && compdef _alm alm
    add-zsh-hook -d precmd _alm_compdef_later
    unfunction _alm_compdef_later
  }
  autoload -Uz add-zsh-hook && add-zsh-hook precmd _alm_compdef_later
fi
`

const bashInit = `# alm shell integration for bash — https://github.com/shivamdevs/alm
[ -n "${_alm_names+x}" ] || _alm_names=()
_alm_reload() {
  local _n
  for _n in "${_alm_names[@]}"; do unalias -- "$_n" 2>/dev/null; done
  _alm_names=()
  eval "$(command alm export bash)"
}
alm() {
  ALM_WRAPPED=1 command alm "$@"
  local _rc=$?
  case "$1" in
    @mutating@) _alm_reload ;;
  esac
  return $_rc
}
_alm_reload
`

const bashCompletion = `_alm_complete() {
  local cur="${COMP_WORDS[COMP_CWORD]}" sub="${COMP_WORDS[1]}" words=""
  COMPREPLY=()
  if [ "$COMP_CWORD" -eq 1 ]; then
    words="$(command alm __complete commands 2>/dev/null)"
  else
    case "$sub" in
      @ls@) words="-a --all -d --disabled --names --json" ;;
      @set@)
        if [ "$COMP_CWORD" -eq 2 ]; then
          words="$(command alm __complete all 2>/dev/null)"
        elif [ "$COMP_CWORD" -eq 3 ]; then
          COMPREPLY=( $(compgen -c -- "$cur") ); return
        else
          COMPREPLY=( $(compgen -f -- "$cur") ); return
        fi ;;
      @disable@) words="$(command alm __complete active 2>/dev/null)" ;;
      @enable@) words="$(command alm __complete disabled 2>/dev/null)" ;;
      @rm@) words="$(command alm __complete all 2>/dev/null)" ;;
      @show@|@rename@) [ "$COMP_CWORD" -eq 2 ] && words="$(command alm __complete all 2>/dev/null)" ;;
      init|completion) [ "$COMP_CWORD" -eq 2 ] && words="zsh bash fish" ;;
      export) [ "$COMP_CWORD" -eq 2 ] && words="zsh bash fish json" ;;
      import) COMPREPLY=( $(compgen -f -W "--disabled --force" -- "$cur") ); return ;;
    esac
  fi
  COMPREPLY=( $(compgen -W "$words" -- "$cur") )
}
complete -F _alm_complete alm
`

const fishInit = `# alm shell integration for fish — https://github.com/shivamdevs/alm
set -q _alm_names; or set -g _alm_names
function _alm_reload
  for n in $_alm_names
    functions -e $n 2>/dev/null
  end
  set -g _alm_names
  command alm export fish | source
end
function alm
  set -lx ALM_WRAPPED 1
  command alm $argv
  set -l rc $status
  if contains -- "$argv[1]" @mutating@
    _alm_reload
  end
  return $rc
end
_alm_reload
`

const fishCompletion = `complete -c alm -f
complete -c alm -n __fish_use_subcommand -a '(command alm __complete commands fish)'
complete -c alm -n '__fish_seen_subcommand_from @ls@' -s a -l all -d 'show all aliases'
complete -c alm -n '__fish_seen_subcommand_from @ls@' -s d -l disabled -d 'show only disabled aliases'
complete -c alm -n '__fish_seen_subcommand_from @ls@' -l names -d 'print names only'
complete -c alm -n '__fish_seen_subcommand_from @ls@' -l json -d 'print JSON'
complete -c alm -n '__fish_seen_subcommand_from @disable@' -a '(command alm __complete active fish)'
complete -c alm -n '__fish_seen_subcommand_from @enable@' -a '(command alm __complete disabled fish)'
complete -c alm -n '__fish_seen_subcommand_from @rm@ @show@ @rename@' -a '(command alm __complete all fish)'
complete -c alm -n '__fish_seen_subcommand_from init completion' -a 'zsh bash fish'
complete -c alm -n '__fish_seen_subcommand_from export' -a 'zsh bash fish json'
complete -c alm -n '__fish_seen_subcommand_from import' -F
complete -c alm -n '__fish_seen_subcommand_from import' -l disabled -d 'import as disabled'
complete -c alm -n '__fish_seen_subcommand_from import' -s f -l force -d 'overwrite existing'
`

// psDefineHelper defines one alm alias as a global function. PowerShell
// resolves aliases before functions, so when a built-in alias (gc, ls, …)
// has the same name, it is repointed at an alm function and its original
// target is remembered so __alm_reload can restore it later.
const psDefineHelper = `if (-not $global:__almShadowed) { $global:__almShadowed = @{} }
function global:__alm_define([string]$Name, [string]$Body) {
  try {
    $sb = [ScriptBlock]::Create($Body)
    Set-Item -Path "function:global:$Name" -Value $sb -ErrorAction Stop
    $existing = Get-Alias -Name $Name -ErrorAction SilentlyContinue
    if ($existing) {
      if (-not $global:__almShadowed.ContainsKey($Name)) {
        $global:__almShadowed[$Name] = @{ Value = $existing.Definition; Option = $existing.Options }
      }
      Set-Item -Path "function:global:__alm_shadow_$Name" -Value $sb -ErrorAction Stop
      # Keep the alias's options: Windows PowerShell refuses to drop AllScope.
      Set-Alias -Name $Name -Value "__alm_shadow_$Name" -Option $existing.Options -Scope Global -Force -ErrorAction Stop
    }
    $global:__almNames += $Name
  } catch {
    Write-Warning "alm: cannot define '$Name' in PowerShell: $($_.Exception.Message)"
  }
}
`

// psInit hooks PreCommandLookupAction so that any change to the alias store
// (from this or another terminal) is applied before the next typed command.
const psInit = `# alm shell integration for PowerShell — https://github.com/shivamdevs/alm
$env:ALM_WRAPPED = '1'
$global:__almFile = @file@
$global:__almExe = (Get-Command alm -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1).Source
if (-not $global:__almNames) { $global:__almNames = @() }
function global:__alm_stamp {
  $i = Get-Item -LiteralPath $global:__almFile -ErrorAction SilentlyContinue
  if ($i) { $i.LastWriteTimeUtc.Ticks } else { 0 }
}
function global:__alm_reload {
  foreach ($n in @($global:__almNames)) {
    foreach ($f in @($n, "__alm_shadow_$n")) {
      for ($i = 0; $i -lt 3 -and (Test-Path -LiteralPath "Function:\$f"); $i++) {
        Remove-Item -LiteralPath "Function:\$f" -Force -ErrorAction SilentlyContinue
      }
    }
    if ($global:__almShadowed -and $global:__almShadowed.ContainsKey($n)) {
      $o = $global:__almShadowed[$n]
      try {
        Set-Alias -Name $n -Value $o.Value -Option $o.Option -Scope Global -Force -ErrorAction Stop
        if ((Get-Alias $n -Scope Global).Definition -eq $o.Value) {
          $global:__almShadowed.Remove($n)
        } else {
          # Windows PowerShell 5.1 won't repoint some built-in aliases back;
          # make the shim forward to the original command instead.
          $t = $o.Value -replace "'", "''"
          $fwd = 'if ($MyInvocation.ExpectingInput) { $input | & ''' + $t + ''' @args } else { & ''' + $t + ''' @args }'
          Set-Item -Path "function:global:__alm_shadow_$n" -Value ([ScriptBlock]::Create($fwd))
        }
      } catch {
        Write-Warning "alm: cannot restore alias '$n': $($_.Exception.Message)"
      }
    }
  }
  $global:__almNames = @()
  if ($global:__almExe) {
    $code = & $global:__almExe export powershell | Out-String
    if ($code) { Invoke-Expression $code }
  }
  $global:__almStamp = __alm_stamp
}
if (-not $global:__almHooked) {
  $global:__almPrevLookup = $ExecutionContext.InvokeCommand.PreCommandLookupAction
  $ExecutionContext.InvokeCommand.PreCommandLookupAction = {
    param($CommandName, $EventArgs)
    if ($EventArgs.CommandOrigin -eq 'Runspace' -and $CommandName -notlike '__alm_*') {
      if ((__alm_stamp) -ne $global:__almStamp) { __alm_reload }
    }
    if ($global:__almPrevLookup) { & $global:__almPrevLookup $CommandName $EventArgs }
  }
  $global:__almHooked = $true
}
__alm_reload
`

const psCompletion = `Register-ArgumentCompleter -Native -CommandName 'alm', 'alm.exe' -ScriptBlock {
  param($wordToComplete, $commandAst, $cursorPosition)
  $exe = $global:__almExe
  if (-not $exe) { $exe = (Get-Command alm -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1).Source }
  $els = @($commandAst.CommandElements | ForEach-Object { $_.Extent.Text })
  $idx = $els.Count
  if ($wordToComplete) { $idx = $els.Count - 1 }
  $sub = if ($els.Count -gt 1) { $els[1] } else { '' }
  $kind = $null
  $static = @()
  if ($idx -le 1) { $kind = 'commands' }
  else {
    switch -Regex ($sub) {
      '^(@ls@)$' { $static = '-a', '--all', '-d', '--disabled', '--names', '--json' }
      '^(@set@)$' { if ($idx -eq 2) { $kind = 'all' } }
      '^(@disable@)$' { $kind = 'active' }
      '^(@enable@)$' { $kind = 'disabled' }
      '^(@rm@)$' { $kind = 'all' }
      '^(@show@|@rename@)$' { if ($idx -eq 2) { $kind = 'all' } }
      '^(init|completion)$' { if ($idx -eq 2) { $static = 'zsh', 'bash', 'fish', 'powershell' } }
      '^export$' { if ($idx -eq 2) { $static = 'zsh', 'bash', 'fish', 'powershell', 'json' } }
      '^import$' { $static = '--disabled', '--force' }
    }
  }
  $items = @()
  if ($kind -and $exe) {
    $items = @(& $exe __complete $kind fish 2>$null | ForEach-Object {
      $p = $_ -split [char]9, 2
      , @($p[0], $(if ($p.Count -gt 1 -and $p[1]) { $p[1] } else { $p[0] }))
    })
  } else {
    $items = @($static | ForEach-Object { , @($_, $_) })
  }
  foreach ($it in $items) {
    if ($it[0] -like "$wordToComplete*") {
      [System.Management.Automation.CompletionResult]::new($it[0], $it[0], 'ParameterValue', $it[1])
    }
  }
}
`

// parsedAlias is one definition read by `alm import`.
type parsedAlias struct{ Name, Command string }

// parseAliasDefs reads output of `alias` (zsh/bash) or lines from an rc file:
//
//	name='value'      (zsh `alias`)
//	alias name='value' (bash `alias`, rc files)
//	alias name 'value' (fish)
func parseAliasDefs(r io.Reader) (out []parsedAlias, skipped []string) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1024*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		hadAliasKw := false
		if rest, ok := strings.CutPrefix(line, "alias "); ok {
			line = strings.TrimSpace(rest)
			hadAliasKw = true
			for strings.HasPrefix(line, "-") { // alias -- x=.., alias -g x=..
				f, rest, _ := strings.Cut(line, " ")
				_ = f
				line = strings.TrimSpace(rest)
			}
		}
		var name, raw string
		if i := strings.IndexAny(line, "= "); i > 0 && line[i] == '=' {
			name, raw = line[:i], line[i+1:]
		} else if hadAliasKw && i > 0 { // fish style: alias name 'value'
			name, raw = line[:i], strings.TrimSpace(line[i+1:])
		} else {
			skipped = append(skipped, line)
			continue
		}
		name = unquote(name)
		val, ok := unquoteValue(raw)
		if !ok || val == "" {
			skipped = append(skipped, name)
			continue
		}
		out = append(out, parsedAlias{Name: name, Command: val})
	}
	return out, skipped
}

func unquote(s string) string {
	v, ok := unquoteValue(s)
	if !ok {
		return s
	}
	return v
}

// unquoteValue performs shell-style quote removal on a single word.
// Trailing unquoted comments are dropped.
func unquoteValue(s string) (string, bool) {
	var b strings.Builder
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == '\'':
			j := strings.IndexByte(s[i+1:], '\'')
			if j < 0 {
				return "", false
			}
			b.WriteString(s[i+1 : i+1+j])
			i += j + 2
		case c == '$' && i+1 < len(s) && s[i+1] == '\'':
			i += 2
			for i < len(s) && s[i] != '\'' {
				if s[i] == '\\' && i+1 < len(s) {
					switch s[i+1] {
					case 'n':
						b.WriteByte('\n')
					case 't':
						b.WriteByte('\t')
					default:
						b.WriteByte(s[i+1])
					}
					i += 2
					continue
				}
				b.WriteByte(s[i])
				i++
			}
			if i >= len(s) {
				return "", false
			}
			i++
		case c == '"':
			i++
			for i < len(s) && s[i] != '"' {
				if s[i] == '\\' && i+1 < len(s) && strings.IndexByte("\"\\$`\n", s[i+1]) >= 0 {
					b.WriteByte(s[i+1])
					i += 2
					continue
				}
				b.WriteByte(s[i])
				i++
			}
			if i >= len(s) {
				return "", false
			}
			i++
		case c == '\\' && i+1 < len(s):
			b.WriteByte(s[i+1])
			i += 2
		case c == '#' && (i == 0 || s[i-1] == ' ' || s[i-1] == '\t'):
			return strings.TrimSpace(b.String()), true
		default:
			b.WriteByte(c)
			i++
		}
	}
	return strings.TrimSpace(b.String()), true
}
