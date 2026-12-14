param(
    [string]$Target = "",
    [string]$Plugin = ""
)

$appDir = Split-Path -Parent $PSScriptRoot
$cliExe = Join-Path $appDir 'compute-pilot.exe'
$cfgPath = Join-Path $appDir 'data\server-config.json'

$sessionName = 'comfy'
$colabBin = 'colab'
if (Test-Path $cfgPath) {
    try {
        $cfg = Get-Content $cfgPath -Raw | ConvertFrom-Json
        $pidName = if ($Plugin.Trim()) { $Plugin.Trim() } else { $cfg.default_plugin }
        if ($pidName -and $cfg.plugins.$pidName.options) {
            if ($cfg.plugins.$pidName.options.session_name) { $sessionName = $cfg.plugins.$pidName.options.session_name }
            if ($cfg.plugins.$pidName.options.colab_bin) { $colabBin = $cfg.plugins.$pidName.options.colab_bin }
        }
    } catch {}
}

Write-Host '正在执行停机前成品扫尾同步并释放云端算力...' -ForegroundColor Cyan
& $cliExe ping *> $null
if ($LASTEXITCODE -eq 0) {
    & $cliExe stop --reason manual_command_runner_stop
} else {
    Write-Host '本地服务端未运行，执行 Colab 兜底退卡...' -ForegroundColor Yellow
}

for ($attempt = 1; $attempt -le 3; $attempt++) {
    $sessOut = (& $colabBin sessions 2>&1) -join "`n"
    if ($sessOut -match 'No active sessions') { break }
    Write-Host "检测到云端仍有活跃会话，正在强制退卡（第 $attempt/3 次）..." -ForegroundColor Yellow
    & $colabBin stop -s $sessionName
    if ($LASTEXITCODE -eq 0) { break }
    Start-Sleep -Seconds 2
}

Get-Process -Name 'compute-pilotd' -ErrorAction SilentlyContinue | Stop-Process -Force -ErrorAction SilentlyContinue

Write-Host ''
Write-Host '=== 云端会话与算力余量核验 ===' -ForegroundColor Green
$finalSess = (& $colabBin sessions 2>&1) -join "`n"
Write-Host $finalSess
& $colabBin usage
if ($finalSess -match 'No active sessions') {
    Write-Host '✅ 已确认云端零残留，停止计费！' -ForegroundColor Green
} else {
    Write-Host '❌ 警告：云端仍检测到活跃会话，请重试或前往 Colab 网页手动终止！' -ForegroundColor Red
    exit 1
}
