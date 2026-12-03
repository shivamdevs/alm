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
$env:ALM_DEBUG = '1'
__alm_reload
$env:ALM_DEBUG = $null
Check 'rm removes function' { -not (Get-Command greet -ErrorAction SilentlyContinue) }
Check 'rm restores built-in alias' { (Get-Alias gc -ErrorAction SilentlyContinue).Definition -eq 'Get-Content' }
$g = Get-Alias gc -ErrorAction SilentlyContinue
if ($g.Definition -ne 'Get-Content') {
  Write-Host "     gc -> '$($g.Definition)' options=$($g.Options) shadowed=[$(@($global:__almShadowed.Keys) -join ',')] names=[$($global:__almNames -join ',')]"
  Write-Host "     global=$((Get-Alias gc -Scope Global).Definition) scope0=$((Get-Alias gc -Scope 0).Definition)"
  Write-Host "     functions: $(@(Get-ChildItem Function:\ | Where-Object Name -like '*gc*' | ForEach-Object Name) -join ',')"
}

Remove-Item -LiteralPath $env:ALM_FILE -ErrorAction SilentlyContinue
if ($failures.Count) { Write-Host "$($failures.Count) failure(s)"; exit 1 }
