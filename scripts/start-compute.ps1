param(
    [string]$Target = "",
    [string]$Plugin = "",
    [string]$Hardware = "L4",
    [string]$Profile = "",
    [switch]$NoBrowser
)

$ErrorActionPreference = 'Stop'
$appDir = Split-Path -Parent $PSScriptRoot
$daemonExe = Join-Path $appDir 'compute-pilotd.exe'
$cliExe = Join-Path $appDir 'compute-pilot.exe'
$cfgPath = Join-Path $appDir 'data\server-config.json'

$localUrl = 'http://127.0.0.1:8188'
$controlUrl = 'http://127.0.0.1:8189'
$resolvedPlugin = $Plugin.Trim()
if (Test-Path $cfgPath) {
    try {
        $cfg = Get-Content $cfgPath -Raw | ConvertFrom-Json
        if ($cfg.listen_addr) { $controlUrl = "http://$($cfg.listen_addr)" }
        if (-not $resolvedPlugin -and $cfg.default_plugin) { $resolvedPlugin = $cfg.default_plugin }
        if ($resolvedPlugin -and $cfg.plugins.$resolvedPlugin.options.default_local_port) {
            $localUrl = "http://127.0.0.1:$($cfg.plugins.$resolvedPlugin.options.default_local_port)"
        }
    } catch {}
}
$localPort = ([Uri]$localUrl).Port
$hwName = $Hardware.Trim()
if (-not $hwName) { $hwName = 'L4' }

$hfTok = [Environment]::GetEnvironmentVariable('HF_TOKEN', 'User')
if ($hfTok -and -not $env:HF_TOKEN) { $env:HF_TOKEN = $hfTok }

& $cliExe ping *> $null
$alreadyRunning = ($LASTEXITCODE -eq 0)
if (-not $alreadyRunning) {
    $tcp = New-Object System.Net.Sockets.TcpClient
    $portBusy = $false
    try {
        $ar = $tcp.BeginConnect('127.0.0.1', $localPort, $null, $null)
        if ($ar.AsyncWaitHandle.WaitOne(300) -and $tcp.Connected) { $portBusy = $true }
    } catch {} finally { $tcp.Close() }
    if ($portBusy) {
        Write-Host "检测到本机 $localPort 端口已被占用，请先关闭占用程序再启动！" -ForegroundColor Red
        exit 1
    }
}

$daemonProc = $null
if (-not $alreadyRunning) {
    Write-Host '[1/2] 正在启动微内核插件宿主服务端 (compute-pilotd)...' -ForegroundColor Cyan
    $daemonProc = Start-Process -FilePath $daemonExe -WorkingDirectory $appDir -NoNewWindow -PassThru
    $ready = $false
    for ($i = 0; $i -lt 20; $i++) {
        Start-Sleep -Milliseconds 500
        & $cliExe ping *> $null
        if ($LASTEXITCODE -eq 0) { $ready = $true; break }
    }
    if (-not $ready) {
        Write-Host '本地服务端启动失败，请检查上方日志。' -ForegroundColor Red
        exit 1
    }
} else {
    Write-Host '[1/2] 本地服务端已在运行，直接复用。' -ForegroundColor Green
}

try {
    $startArgs = @('start', '--hardware', $hwName)
    if ($resolvedPlugin) { $startArgs += @('--plugin', $resolvedPlugin) }
    if ($Profile.Trim()) { $startArgs += @('--profile', $Profile.Trim()) }

    Write-Host "[2/2] 正在唤醒场景插件 [$resolvedPlugin] ($hwName) 并打通本机 $localPort 端口，请稍候约 1 分钟..." -ForegroundColor Cyan
    & $cliExe @startArgs
    if ($LASTEXITCODE -ne 0) {
        Write-Host '云端启动失败，请查看上方日志。' -ForegroundColor Red
        exit $LASTEXITCODE
    }
    Write-Host ''
    Write-Host '======================================================' -ForegroundColor Green
    Write-Host "  compute-pilot 已就绪！插件: $resolvedPlugin | 硬件: $hwName" -ForegroundColor Green
    Write-Host "  应用访问地址:  $localUrl" -ForegroundColor Yellow
    Write-Host "  宿主控制地址:  $controlUrl" -ForegroundColor DarkGray
    Write-Host '  退卡请运行「停止ComfyUI-Colab」（勿直接强杀进程）' -ForegroundColor Cyan
    Write-Host '======================================================' -ForegroundColor Green
    Write-Host ''
    if (-not $NoBrowser) {
        try { Start-Process $localUrl } catch {}
    }
    if ($daemonProc) {
        $daemonProc.WaitForExit()
    }
} finally {
    if ($daemonProc -and -not $daemonProc.HasExited) {
        try { & $cliExe stop --reason runner_window_exit *> $null } catch {}
        Stop-Process -Id $daemonProc.Id -Force -ErrorAction SilentlyContinue
    }
}
