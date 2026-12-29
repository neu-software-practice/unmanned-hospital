$ErrorActionPreference = 'Stop'
$composeArgs = @(
    'compose', '--env-file', 'deploy/.env.local', '--env-file', 'deploy/.env.local.triage',
    '-f', 'deploy/docker-compose.yml', '-f', 'deploy/docker-compose.exam.yml',
    '-f', 'deploy/docker-compose.navigation-voice.yml'
)
if (Test-Path 'deploy/.env') { $composeArgs += @('--env-file', 'deploy/.env') }
foreach ($service in @('pharmacy', 'billing', 'record', 'medicalrecordassistant')) {
    if ($service -eq 'medicalrecordassistant') {
        $existingDemoCase = docker @composeArgs exec -T mysql mysql -uroot -Nse "SELECT COUNT(*) FROM hospital_medicalrecordassistant.inpatient_cases WHERE case_no='CASE_DEMO_01'"
        if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
        if (($existingDemoCase | Out-String).Trim() -eq '1') {
            Write-Host 'Skipping existing medical record assistant demo seed.'
            continue
        }
    }
    $entrypoint = switch ($service) {
        'pharmacy' { '/app/seed-drugs' }
        'billing' { '/app/seed-billing' }
        'record' { '/app/seed-records' }
        'medicalrecordassistant' { '/app/seed-medicalrecordassistant' }
    }
    docker @composeArgs run --rm -T --no-deps $service $entrypoint
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
}
