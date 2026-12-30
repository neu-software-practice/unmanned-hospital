param([switch]$WarmupOnly)
$ErrorActionPreference = 'Stop'
$repository = Split-Path $PSScriptRoot -Parent
Push-Location $repository
try {
    # Create missing local credentials without changing any existing configuration.
    function New-LocalToken {
        $bytes = New-Object byte[] 32
        $random = [Security.Cryptography.RandomNumberGenerator]::Create()
        try { $random.GetBytes($bytes) } finally { $random.Dispose() }
        return -join ($bytes | ForEach-Object { $_.ToString('x2') })
    }
    if (!(Test-Path 'deploy/.env.local')) {
        [IO.File]::WriteAllText((Join-Path $repository 'deploy/.env.local'),
            "LOCAL_JWT_SECRET=$(New-LocalToken)`nLOCAL_ADMIN_TOKEN=$(New-LocalToken)`n")
    }
    if (!(Test-Path 'deploy/.env.local.triage')) {
        [IO.File]::WriteAllText((Join-Path $repository 'deploy/.env.local.triage'),
            "LOCAL_TRIAGE_INTERNAL_TOKEN=$(New-LocalToken)`n")
    }
    $composeArgs = @('compose','--env-file','deploy/.env.local','--env-file','deploy/.env.local.triage')
    if (Test-Path 'deploy/.env') { $composeArgs += @('--env-file','deploy/.env') }
    $composeArgs += @('-f','deploy/docker-compose.yml','-f','deploy/docker-compose.exam.yml','-f','deploy/docker-compose.navigation-voice.yml')
    function Invoke-Compose {
        & docker @composeArgs @args
        if ($LASTEXITCODE -ne 0) { throw "Docker Compose failed (exit $LASTEXITCODE)." }
    }
    function Warm-PharmacyCache {
        $gateway = & docker @composeArgs ps -q gateway
        if ($LASTEXITCODE -ne 0 -or !$gateway) { throw 'Gateway container is unavailable.' }
        $scriptPath = Join-Path $repository '.cache/hospital-warmup.sh'
        New-Item -ItemType Directory -Force -Path (Split-Path $scriptPath -Parent) | Out-Null
        $shellScript = [IO.File]::ReadAllText((Join-Path $PSScriptRoot 'warmup.sh')).Replace("`r`n", "`n")
        [IO.File]::WriteAllText($scriptPath, $shellScript, [Text.UTF8Encoding]::new($false))
        & docker cp $scriptPath "${gateway}:/tmp/hospital-warmup.sh"
        if ($LASTEXITCODE -ne 0) { throw 'Cannot copy cache warmup script.' }
        Invoke-Compose exec -T gateway sh /tmp/hospital-warmup.sh
    }
    if ($WarmupOnly) { Warm-PharmacyCache; return }
    Write-Host "[1/7] Starting infrastructure"
    Invoke-Compose up -d --wait --remove-orphans mysql redis kafka prometheus jaeger
    $mysql = & docker @composeArgs ps -q mysql
    if ($LASTEXITCODE -ne 0 -or !$mysql) { throw 'MySQL container is unavailable.' }
    Write-Host "[2/7] Initializing database structure"
    foreach ($file in @('deploy/init.sql','deploy/init-ai-triage.sql')) {
        & docker cp $file "${mysql}:/tmp/hospital-init.sql"
        if ($LASTEXITCODE -ne 0) { throw "Cannot copy initialization SQL: $file" }
        Invoke-Compose exec -T mysql sh -ec 'MYSQL_PWD="$MYSQL_ROOT_PASSWORD" mysql -uroot < /tmp/hospital-init.sql'
    }
    foreach ($topic in @('consult.events','consult.events.dlq','inpatient.events','inpatient.events.dlq')) {
        Invoke-Compose exec -T kafka /opt/kafka/bin/kafka-topics.sh --bootstrap-server kafka:29092 --create --if-not-exists --topic $topic --partitions 3 --replication-factor 1
    }
    Write-Host "[3/7] Applying schema migrations"
    & (Join-Path $PSScriptRoot 'migrate.ps1')
    if ($LASTEXITCODE -ne 0) { throw 'Database migration failed.' }
    Write-Host "[4/7] Building Go programs"
    & (Join-Path $PSScriptRoot 'build.ps1')
    if ($LASTEXITCODE -ne 0) { throw 'Go build failed.' }
    Write-Host "[5/7] Building Java containers and starting services"
    Invoke-Compose up -d --build --force-recreate --wait --remove-orphans gateway consult pharmacy billing record medicalrecordassistant medicalrecordagent pay-mock ai-triage exam-scheduling
    Write-Host "[6/7] Seeding local demonstration data"
    & (Join-Path $PSScriptRoot 'seed.ps1')
    if ($LASTEXITCODE -ne 0) { throw 'Local demonstration data seeding failed.' }
    Write-Host "[7/7] Warming pharmacy cache"
    Warm-PharmacyCache
} finally { Pop-Location }
