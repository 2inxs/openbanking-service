[CmdletBinding()]
param()

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

function New-LocalSecret {
    $bytes = New-Object byte[] 32
    $rng = [System.Security.Cryptography.RandomNumberGenerator]::Create()
    try { $rng.GetBytes($bytes) } finally { $rng.Dispose() }
    return [Convert]::ToBase64String($bytes)
}

$repoRoot = Split-Path -Parent $PSScriptRoot
Push-Location $repoRoot
try {
    if (-not (Get-Command docker -ErrorAction SilentlyContinue)) {
        throw 'Docker CLI is not installed. Install Docker Desktop and reopen the terminal.'
    }
    $osType = & docker info --format '{{.OSType}}'
    if ($LASTEXITCODE -ne 0 -or $osType -ne 'linux') {
        throw 'Start Docker Desktop in Linux containers mode, then run this script again.'
    }

    $envFile = Join-Path $repoRoot '.env.docker'
    if (-not (Test-Path -LiteralPath $envFile)) {
        $settings = @(
            '# Local Docker settings. Do not commit this file.'
            'COMPOSE_PROJECT_NAME=openbanking_demo'
            "POSTGRES_PASSWORD=$(New-LocalSecret)"
            "MOCKBANK_DEMO_TOKEN=$(New-LocalSecret)"
            "NORTHBANK_DEMO_TOKEN=$(New-LocalSecret)"
            "CURSOR_SIGNING_SECRET=$(New-LocalSecret)"
        )
        [System.IO.File]::WriteAllLines($envFile, $settings, [System.Text.UTF8Encoding]::new($false))
    }

    & docker compose --env-file $envFile up --build -d --wait --wait-timeout 180
    if ($LASTEXITCODE -ne 0) { throw 'Compose failed. Check: docker compose --env-file .env.docker logs --tail 100' }
    $address = & docker compose --env-file $envFile port web 8080
    if ($LASTEXITCODE -eq 0) { Write-Host "OpenBanking Service: http://$address" }
} finally {
    Pop-Location
}
