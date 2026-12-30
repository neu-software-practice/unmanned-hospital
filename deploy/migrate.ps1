$ErrorActionPreference = 'Stop'

$composeArgs = @(
    'compose',
    '--env-file', 'deploy/.env.local',
    '--env-file', 'deploy/.env.local.triage',
    '-f', 'deploy/docker-compose.yml',
    '-f', 'deploy/docker-compose.exam.yml',
    '-f', 'deploy/docker-compose.navigation-voice.yml'
)
if (Test-Path 'deploy/.env') {
    $composeArgs += @('--env-file', 'deploy/.env')
}

function Invoke-ComposeSql {
    param(
        [Parameter(Mandatory = $true)][string]$Database,
        [Parameter(Mandatory = $true)][string]$Username,
        [Parameter(Mandatory = $true)][string]$Password,
        [Parameter(Mandatory = $true)][string]$Path
    )

    $containerId = docker @composeArgs ps -q mysql
    if ($LASTEXITCODE -ne 0 -or [string]::IsNullOrWhiteSpace($containerId)) {
        throw 'Could not resolve the MySQL container for migrations.'
    }
    docker cp $Path "${containerId}:/tmp/codex-migration.sql"
    if ($LASTEXITCODE -ne 0) {
        throw "Could not copy migration into MySQL container: $Path"
    }
    docker @composeArgs exec -T -e "MYSQL_PWD=$Password" mysql mysql --default-character-set=utf8mb4 "-u$Username" $Database -e 'source /tmp/codex-migration.sql'
    if ($LASTEXITCODE -ne 0) {
        throw "MySQL migration failed: $Path"
    }
}

$containerId = docker @composeArgs ps -q mysql
if ($LASTEXITCODE -ne 0 -or [string]::IsNullOrWhiteSpace($containerId)) {
    throw 'Could not resolve the MySQL container for the online-exam migration.'
}
docker cp 'deploy/migrate-online-exams.sql' "${containerId}:/tmp/codex-online-exams.sql"
if ($LASTEXITCODE -ne 0) {
    throw 'Could not copy the online-exam migration into MySQL.'
}
docker @composeArgs exec -T mysql sh -ec 'MYSQL_PWD="$MYSQL_ROOT_PASSWORD" mysql -uroot hospital_triage < /tmp/codex-online-exams.sql'
if ($LASTEXITCODE -ne 0) {
    throw 'Online-exam migration failed.'
}

Get-ChildItem -LiteralPath 'migrations/pharmacy' -Filter '*.up.sql' | Sort-Object Name | ForEach-Object {
    Invoke-ComposeSql -Database 'hospital_pharmacy' -Username 'pharmacy' -Password 'hospital-pharmacy-local' -Path $_.FullName
}
Get-ChildItem -LiteralPath 'migrations/billing' -Filter '*.up.sql' | Sort-Object Name | ForEach-Object {
    Invoke-ComposeSql -Database 'hospital_billing' -Username 'billing' -Password 'hospital-billing-local' -Path $_.FullName
}
Get-ChildItem -LiteralPath 'migrations/record' -Filter '*.up.sql' | Sort-Object Name | ForEach-Object {
    Invoke-ComposeSql -Database 'hospital_record' -Username 'record' -Password 'hospital-record-local' -Path $_.FullName
}

$containerId = docker @composeArgs ps -q mysql
if ($LASTEXITCODE -ne 0 -or [string]::IsNullOrWhiteSpace($containerId)) {
    throw 'Could not resolve the MySQL container for legacy database migration.'
}
docker cp 'deploy/migrate-medicalrecordassistant-db.sql' "${containerId}:/tmp/codex-migration.sql"
if ($LASTEXITCODE -ne 0) {
    throw 'Could not copy legacy database migration into MySQL container.'
}
docker @composeArgs exec -T mysql mysql -uroot -e 'source /tmp/codex-migration.sql'
if ($LASTEXITCODE -ne 0) {
    throw 'Legacy medical record assistant database migration failed.'
}

Get-ChildItem -LiteralPath 'migrations/medicalrecordassistant' -Filter '*.up.sql' | Sort-Object Name | ForEach-Object {
    Invoke-ComposeSql -Database 'hospital_medicalrecordassistant' -Username 'medicalrecordassistant' -Password 'hospital-medicalrecordassistant-local' -Path $_.FullName
}
Get-ChildItem -LiteralPath 'migrations/medicalrecordagent' -Filter '*.up.sql' | Sort-Object Name | ForEach-Object {
    Invoke-ComposeSql -Database 'hospital_medicalrecordagent' -Username 'medicalrecordagent' -Password 'hospital-medicalrecordagent-local' -Path $_.FullName
}
