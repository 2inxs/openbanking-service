[CmdletBinding()]
param(
    [datetime]$From = (Get-Date).AddDays(-366),
    [datetime]$To = (Get-Date),
    [string]$EnvFile = '',
    [string]$DbUser = '',
    [string]$DbName = ''
)

# Loads official Bank of Russia exchange rates for a period into exchange_rates.
# Usage (repo root, postgres container running):
#   powershell -ExecutionPolicy Bypass -File scripts/seed-rate.ps1
#   powershell -ExecutionPolicy Bypass -File scripts/seed-rate.ps1 -From 2026-09-01 -To 2026-12-03

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'
$inv = [Globalization.CultureInfo]::InvariantCulture

$repoRoot = Split-Path -Parent $PSScriptRoot
Push-Location $repoRoot
try {
    if (-not $EnvFile) {
        if (Test-Path '.env.docker') { $EnvFile = '.env.docker' } else { $EnvFile = '.env' }
    }
    if (-not (Test-Path -LiteralPath $EnvFile)) { throw "Env file $EnvFile not found." }
    if (-not $DbUser) { $DbUser = 'postgres' }
    if (-not $DbName) { $DbName = 'openBanking' }

    # Bank of Russia internal currency codes: https://www.cbr.ru/scripts/XML_val.asp?d=0
    $codes = [ordered]@{ USD = 'R01235'; EUR = 'R01239'; JPY = 'R01820' }
    $fromText = $From.ToString('dd/MM/yyyy', $inv)
    $toText = $To.ToString('dd/MM/yyyy', $inv)
    $rows = New-Object System.Collections.Generic.List[string]

    foreach ($currency in $codes.Keys) {
        $url = "https://www.cbr.ru/scripts/XML_dynamic.asp?date_req1=$fromText&date_req2=$toText&VAL_NM_RQ=$($codes[$currency])"
        $response = Invoke-WebRequest -UseBasicParsing -Uri $url -UserAgent 'Mozilla/5.0' -TimeoutSec 30
        try { $xml = [xml]$response.Content } catch { throw "Bank of Russia returned non-XML for $currency." }

        $count = 0
        foreach ($record in $xml.SelectNodes('/ValCurs/Record')) {
            $date = [datetime]::ParseExact($record.GetAttribute('Date'), 'dd.MM.yyyy', $inv).ToString('yyyy-MM-dd')
            $value = [decimal]::Parse($record.SelectSingleNode('Value').InnerText.Replace(',', '.'), $inv)
            $nominal = [decimal]::Parse($record.SelectSingleNode('Nominal').InnerText, $inv)
            if ($value -le 0 -or $nominal -le 0) { throw "Invalid $currency rate on $date" }
            # The rate is quoted per Nominal units (JPY per 100); the database stores per one unit.
            $perUnit = [math]::Round($value / $nominal, 10)
            $rows.Add("('$currency', DATE '$date', $($perUnit.ToString($inv)))")
            $count++
        }
        if ($count -eq 0) { throw "No $currency rates for $fromText - $toText" }
        Write-Host "$currency`: $count rates"
    }

    $sql = "INSERT INTO exchange_rates (currency_code, rate_date, rub_per_unit) VALUES`n" +
        ($rows -join ",`n") +
        "`nON CONFLICT (currency_code, rate_date) DO NOTHING;"

    $sql | docker compose --env-file $EnvFile exec -T postgres psql -U $DbUser -d $DbName -v ON_ERROR_STOP=1
    if ($LASTEXITCODE -ne 0) { throw "psql exited with code $LASTEXITCODE" }
    Write-Host "Done: $($rows.Count) rows processed. Existing dates were not overwritten."
} finally {
    Pop-Location
}