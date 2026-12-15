# Isolated probe of the configured health window. No published ports or project volumes.
$ErrorActionPreference = 'Stop'
$postgres = (docker compose config --format json | ConvertFrom-Json).services.postgres
$health = $postgres.healthcheck
if ($health.test[0] -ne 'CMD' -or !$health.start_period) { throw 'Missing PostgreSQL startup grace' }
$probe = $health.test[1..($health.test.Length - 1)] -join ' '
$name = 'grid-start-test-' + [guid]::NewGuid().ToString('N')
$prior = $env:POSTGRES_PASSWORD
try {
    $env:POSTGRES_PASSWORD = [guid]::NewGuid().ToString('N')
    docker run --rm --detach --network none --name $name --tmpfs /var/lib/postgresql/data `
        --env POSTGRES_PASSWORD --env POSTGRES_DB=grid --env POSTGRES_USER=grid `
        --health-cmd $probe --health-start-period $health.start_period --health-retries $health.retries `
        --health-interval $health.interval --health-timeout $health.timeout `
        $postgres.image sh -c 'sleep 70 && exec docker-entrypoint.sh postgres'
    if ($LASTEXITCODE) { throw 'PostgreSQL probe did not start' }
    try {
        $elapsed = [Diagnostics.Stopwatch]::StartNew()
        while ($elapsed.Elapsed.TotalSeconds -lt 150) {
            $status = docker inspect --format '{{.State.Health.Status}}' $name
            if ($LASTEXITCODE -or $status -eq 'unhealthy') { throw 'Premature health failure' }
            if ($status -eq 'healthy') {
                if ($elapsed.Elapsed.TotalSeconds -lt 65) { throw 'Premature ready' }
                Write-Output "Healthy after $($elapsed.Elapsed.TotalSeconds) seconds"
                return
            }
            Start-Sleep -Seconds 3
        }
        throw 'PostgreSQL probe did not become ready'
    } finally {
        docker stop --timeout 30 $name
    }
} finally {
    $env:POSTGRES_PASSWORD = $prior
}
