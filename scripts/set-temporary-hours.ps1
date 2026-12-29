[CmdletBinding(DefaultParameterSetName = 'Until')]
param(
    [Parameter(Mandatory, ParameterSetName = 'Until')][DateTimeOffset]$Until,
    [Parameter(Mandatory, ParameterSetName = 'Disable')][switch]$Disable,
    [switch]$Apply
)
$ErrorActionPreference = 'Stop'
if (!$Disable -and $Until -le [DateTimeOffset]::Now) { throw 'Until must be in the future and should include a timezone, for example +08:00.' }
$expires = if ($Disable) { 0L } else { $Until.ToUnixTimeMilliseconds() }
$backendRoot = Split-Path $PSScriptRoot -Parent
$frontendRoot = [IO.Path]::GetFullPath((Join-Path $backendRoot '../yunnao-medical-v2/patient-frontend'))
$backendEnv = Join-Path $backendRoot 'deploy/.env'
$frontendEnv = Join-Path $frontendRoot '.env.local'
foreach ($file in @($backendEnv, $frontendEnv)) {
    if (!(Test-Path -LiteralPath $file)) { throw "Missing local configuration: $file" }
}
function Set-LocalValue([string]$File, [string]$Key, [long]$Value) {
    $text = [IO.File]::ReadAllText($File)
    $pattern = '(?m)^' + [regex]::Escape($Key) + '=[^\r\n]*'
    $line = "$Key=$Value"
    if ([regex]::IsMatch($text, $pattern)) { $text = [regex]::Replace($text, $pattern, $line) }
    else { $text = $text.TrimEnd() + "`n$line`n" }
    [IO.File]::WriteAllText($File, $text, [Text.UTF8Encoding]::new($false))
}
Set-LocalValue $backendEnv 'HOSPITAL_TEMPORARY_24H_CHECK_IN_UNTIL_MS' $expires
Set-LocalValue $frontendEnv 'VITE_TEMP_24H_CHECK_IN_UNTIL_MS' $expires
if ($Disable) { Write-Host 'Temporary all-day check-in disabled.' }
else { Write-Host ('Temporary all-day check-in expires: ' + $Until.ToString('o')) }
if (!$Apply) { Write-Host 'Configurations updated. Run again with -Apply to update the local service and mini-program build.'; return }
Push-Location $backendRoot
try {
    $compose = @('compose','--env-file','deploy/.env.local','--env-file','deploy/.env.local.triage','--env-file','deploy/.env',
        '-f','deploy/docker-compose.yml','-f','deploy/docker-compose.exam.yml','-f','deploy/docker-compose.navigation-voice.yml')
    & docker @compose up -d --no-deps ai-triage
    if ($LASTEXITCODE -ne 0) { throw 'Service update failed; the local configuration is saved for retry.' }
} finally { Pop-Location }
$previousOutput = $env:UNI_OUTPUT_DIR
Push-Location $frontendRoot
try {
    $env:UNI_OUTPUT_DIR = Join-Path $frontendRoot 'dist/dev/mp-weixin'
    & npm run build:mp-weixin
    if ($LASTEXITCODE -ne 0) { throw 'Mini-program build failed; retry after resolving the build error.' }
} finally { $env:UNI_OUTPUT_DIR = $previousOutput; Pop-Location }
