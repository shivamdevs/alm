# End-to-end checks of `alm init powershell`. Requires `alm` on PATH.
# Works on Windows PowerShell 5.1 and PowerShell 7+ (any OS).
$ErrorActionPreference = 'Continue'
$failures = @()
function Check([string]$what, [bool]$ok) {
  if ($ok) { Write-Host "ok   $what" } else { Write-Host "FAIL $what"; $script:failures += $what }
}

$env:ALM_FILE = Join-Path ([IO.Path]::GetTempPath()) ("alm-test-{0}.json" -f [guid]::NewGuid())
Write-Host "PowerShell $($PSVersionTable.PSVersion) on $([Environment]::OSVersion.Platform)"

alm init powershell | Out-String | Invoke-Expression
Check 'init defines reload' ([bool](Get-Command __alm_reload -ErrorAction SilentlyContinue))

alm set greet Write-Output hello | Out-Null
__alm_reload
Check 'alias passes extra args' (((greet world) -join ' ') -eq 'hello world')

# `gc` is a built-in alias (Get-Content); alm must win over it.
alm set gc Write-Output overridden | Out-Null
__alm_reload
Check 'overrides built-in alias' ((gc) -eq 'overridden')

alm disable greet | Out-Null
__alm_reload
$left = Get-Command greet -ErrorAction SilentlyContinue
Check 'disable removes function' (-not $left)
if ($left) {
  Write-Host "     still defined: $($left.CommandType) names=[$($global:__almNames -join ',')] store:"
  alm ls -a | ForEach-Object { Write-Host "     $_" }
  Remove-Item -Path 'function:global:greet' -ErrorAction Continue
  Write-Host "     after function:global: remove -> $([bool](Get-Command greet -ErrorAction SilentlyContinue))"
  Remove-Item -LiteralPath 'Function:\greet' -ErrorAction Continue
  Write-Host "     after Function:\ remove -> $([bool](Get-Command greet -ErrorAction SilentlyContinue))"
}

alm enable greet | Out-Null
__alm_reload
Check 'enable restores function' ([bool](Get-Command greet -ErrorAction SilentlyContinue))

$c = TabExpansion2 -inputScript 'alm en' -cursorColumn 6
Check 'completes subcommands' (@($c.CompletionMatches.CompletionText) -contains 'enable')

alm disable greet | Out-Null
$c = TabExpansion2 -inputScript 'alm enable ' -cursorColumn 11
Check 'completes disabled alias names' (@($c.CompletionMatches.CompletionText) -contains 'greet')

alm rm greet gc | Out-Null
__alm_reload
Check 'rm removes function' (-not (Get-Command greet -ErrorAction SilentlyContinue))

Remove-Item -LiteralPath $env:ALM_FILE -ErrorAction SilentlyContinue
if ($failures.Count) { Write-Host "$($failures.Count) failure(s)"; exit 1 }
