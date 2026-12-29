#requires -Version 7.0
param([string]$TriageImage = 'unmanned-hospital-ai-triage:latest')
$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot -Parent
$jar = Join-Path $root 'service/ai-triage/target/ai-triage.jar'
if (-not (Test-Path $jar)) { throw 'Build ai-triage with Maven before running this check.' }
$suffix = [Guid]::NewGuid().ToString('N').Substring(0, 10)
$network = "hospital-fresh-$suffix"
$mysql = "$network-mysql"
$app = "$network-triage"
$password = [Guid]::NewGuid().ToString('N')
function Docker-Checked {
    & docker @args
    if ($LASTEXITCODE -ne 0) { throw 'Docker verification command failed.' }
}
function Wait-Ready([scriptblock]$Probe, [string]$Label) {
    $ErrorActionPreference = 'Continue'
    for ($attempt = 0; $attempt -lt 60; $attempt++) {
        $exitCode = & $Probe
        if ($exitCode -eq 0) { return }
        Start-Sleep -Seconds 2
    }
    throw "$Label did not become ready."
}
function Query([string]$Sql) {
    Docker-Checked exec $mysql sh -ec 'MYSQL_PWD="$MYSQL_PASSWORD" mysql -utriage --default-character-set=utf8mb4 hospital_triage -Nse "$1"' sh $Sql
}
try {
    Docker-Checked network create $network | Out-Null
    Docker-Checked run -d --name $mysql --network $network --network-alias fresh-mysql --tmpfs /var/lib/mysql -e "MYSQL_ROOT_PASSWORD=$password" -e "MYSQL_PASSWORD=$password" -e MYSQL_DATABASE=hospital_triage -e MYSQL_USER=triage mysql:8.4 | Out-Null
    Wait-Ready { docker exec $mysql sh -ec 'MYSQL_PWD="$MYSQL_PASSWORD" mysql -utriage hospital_triage -e "SELECT 1"' *> $null; $LASTEXITCODE } 'Fresh MySQL'
    Docker-Checked run -d --name $app --network $network --mount "type=bind,source=$jar,target=/app/app.jar,readonly" -e SPRING_PROFILES_ACTIVE=demo -e 'TRIAGE_DB_URL=jdbc:mysql://fresh-mysql:3306/hospital_triage?useUnicode=true&characterEncoding=utf8&serverTimezone=Asia/Shanghai' -e TRIAGE_DB_USER=triage -e "TRIAGE_DB_PASSWORD=$password" -e "TRIAGE_INTERNAL_TOKEN=$password" $TriageImage | Out-Null
    Wait-Ready { docker exec $app wget -qO- http://127.0.0.1:8890/readyz *> $null; $LASTEXITCODE } 'Fresh ai-triage'
    $counts = @(Query 'SELECT COUNT(*) FROM ai_triage_navigation_locations; SELECT COUNT(*) FROM ai_triage_navigation_nodes; SELECT COUNT(*) FROM ai_triage_navigation_edges; SELECT COUNT(*) FROM ai_triage_navigation_costs; SELECT COUNT(*) FROM ai_triage_navigation_places; SELECT COUNT(DISTINCT calculation_version) FROM ai_triage_navigation_costs;')
    if (($counts -join ',') -ne '121,566,1134,14641,375,1') { throw "Unexpected fresh database counts: $($counts -join ',')" }
    Query "UPDATE ai_triage_navigation_places SET description='fresh-check-preserved',version=7 WHERE place_id='demo-1-07';" | Out-Null
    Docker-Checked restart $app | Out-Null
    Wait-Ready { docker exec $app wget -qO- http://127.0.0.1:8890/readyz *> $null; $LASTEXITCODE } 'Restarted ai-triage'
    $preserved = Query "SELECT CONCAT(description,':',version) FROM ai_triage_navigation_places WHERE place_id='demo-1-07';"
    if ($preserved -ne 'fresh-check-preserved:7') { throw 'Restart overwrote the edited description.' }
    $response = Docker-Checked exec $app sh -ec 'wget -qO- --header="X-Triage-Token: $TRIAGE_INTERNAL_TOKEN" --header="X-Patient-ID: P10001" --header="X-Request-ID: fresh-check" http://127.0.0.1:8890/v1/ai-triage/navigation/place-descriptions'
    $body = $response | ConvertFrom-Json
    if ($body.code -ne 0 -or $body.data.items.Count -ne 375) { throw 'Description API failed.' }
    Write-Output 'PASS: fresh MySQL automatic schema/demo initialization; 121 locations, 14641 costs, 375 descriptions; restart preserves edited content; description API succeeds.'
} catch {
    $failure = $_
    $ErrorActionPreference = 'Continue'
    docker logs --tail 65 $app
    throw $failure
} finally {
    $ErrorActionPreference = 'Continue'
    # Only the two containers and network with this invocation's unique suffix.
    docker rm -f $app $mysql 2>$null | Out-Null
    docker network rm $network 2>$null | Out-Null
}
