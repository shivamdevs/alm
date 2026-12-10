# End-to-end checks of `alm init powershell`. Requires `alm` on PATH.
# Works on Windows PowerShell 5.1 and PowerShell 7+ (any OS).
# Dot-source it (`. ./scripts/test-integration.ps1`) so it runs at global
# scope like an interactive session; built-in AllScope aliases behave
# differently inside a script's own scope on Windows PowerShell 5.1.
$ErrorActionPreference = 'Continue'
$global:failures = @()
function Check([string]$what, [scriptblock]$test) {
  $ok = $false
  try { $ok = [bool](& $test) } catch { Write-Host "     error: $($_.Exception.Message)" }
  if ($ok) { Write-Host "ok   $what" } else { Write-Host "FAIL $what"; $global:failures += $what }
}

$env:ALM_FILE = Join-Path ([IO.Path]::GetTempPath()) ("alm-test-{0}.json" -f [guid]::NewGuid())
Write-Host "PowerShell $($PSVersionTable.PSVersion) on $([Environment]::OSVersion.Platform)"

alm init powershell | Out-String | Invoke-Expression
Check 'init defines reload' { Get-Command __alm_reload -ErrorAction SilentlyContinue }

alm set greet Write-Output hello | Out-Null
__alm_reload
Check 'alias passes extra args' { ((greet world) -join ' ') -eq 'hello world' }

# `gc` is a built-in alias (Get-Content): alm must win, and restore it afterwards.
alm set gc Write-Output overridden | Out-Null
__alm_reload
Check 'overrides built-in alias' { (gc) -eq 'overridden' }

alm disable greet | Out-Null
__alm_reload
Check 'disable removes function' { -not (Get-Command greet -ErrorAction SilentlyContinue) }

alm enable greet | Out-Null
__alm_reload
Check 'enable restores function' { Get-Command greet -ErrorAction SilentlyContinue }

Check 'completes subcommands' {
  $c = TabExpansion2 -inputScript 'alm en' -cursorColumn 6
  @($c.CompletionMatches.CompletionText) -contains 'enable'
}
alm disable greet | Out-Null
Check 'completes disabled alias names' {
  $c = TabExpansion2 -inputScript 'alm enable ' -cursorColumn 11
  @($c.CompletionMatches.CompletionText) -contains 'greet'
}

alm rm greet gc | Out-Null
__alm_reload
Check 'rm removes function' { -not (Get-Command greet -ErrorAction SilentlyContinue) }
$probe = Join-Path ([IO.Path]::GetTempPath()) ("alm-probe-{0}.txt" -f [guid]::NewGuid())
Set-Content -LiteralPath $probe -Value 'probe'
Check 'rm restores built-in alias' { (gc $probe) -eq 'probe' }
Check 'restored alias accepts pipeline input' { (Get-Item -LiteralPath $probe | gc) -eq 'probe' }
Remove-Item -LiteralPath $probe -ErrorAction SilentlyContinue

# Script aliases: saved from a file, run through `alm run`, completed natively.
$svc = Join-Path ([IO.Path]::GetTempPath()) ("alm-svc-{0}.sh" -f [guid]::NewGuid())
[IO.File]::WriteAllText($svc, "#!/bin/sh`n# alm:complete: start[Start it] stop`n# alm:complete start: fast slow`necho ""svc:`$*:`$ALM_SCRIPT_ID""`n")
alm script svc $svc | Out-Null
__alm_reload
Check 'alm run runs a script' { (alm run svc start fast) -eq 'svc:start fast:svc' }
Check 'script alias runs it' { (svc stop) -eq 'svc:stop:svc' }
Check 'completes script words' {
  $c = TabExpansion2 -inputScript 'alm run svc st' -cursorColumn 14
  @($c.CompletionMatches.CompletionText) -contains 'start'
}
Check 'completes nested script words' {
  $c = TabExpansion2 -inputScript 'alm run svc start ' -cursorColumn 18
  @($c.CompletionMatches.CompletionText) -contains 'fast'
}
alm rm svc | Out-Null
Remove-Item -LiteralPath $svc -ErrorAction SilentlyContinue

# A script alias can move the shell by writing a directory to $ALM_CD_FILE.
$hop = Join-Path ([IO.Path]::GetTempPath()) ("alm-hop-{0}.sh" -f [guid]::NewGuid())
[IO.File]::WriteAllText($hop, "#!/bin/sh`nprintf '%s' ""`$1"" > ""`$ALM_CD_FILE""`n")
$dest = New-Item -ItemType Directory -Path (Join-Path ([IO.Path]::GetTempPath()) ("alm dest {0}" -f [guid]::NewGuid()))
alm script hop $hop | Out-Null
__alm_reload
$here = Get-Location
Check 'script alias can cd the shell' { hop $dest.FullName; (Get-Location).Path -eq $dest.FullName }
Set-Location $here
alm rm hop | Out-Null
Remove-Item -LiteralPath $hop, $dest.FullName -Recurse -ErrorAction SilentlyContinue

Remove-Item -LiteralPath $env:ALM_FILE -ErrorAction SilentlyContinue
if ($failures.Count) { Write-Host "$($failures.Count) failure(s)"; exit 1 }
