<#
  一键启动 WeKnora，并用 cpolar 大陆节点对外开放 HTTPS 访问地址。

  用法（双击项目根目录 start-public.bat 即可）：
    powershell -ExecutionPolicy Bypass -File scripts\start-public.ps1 [-Region cn]

  说明：
    - 默认使用大陆节点 cn（cpolar 客户端默认是 us，国内访问会慢或不通）
    - 脚本会自动从 cpolar 日志中提取公网地址并验证可访问性
    - 守护逻辑：定时检测隧道（进程存活 + 公网地址返回 HTTP 200），
      连续失败或进程退出时自动重启隧道并打印新地址
    - 按 Ctrl+C 停止隧道（WeKnora 容器继续在后台运行）
#>
param(
    [string]$Region = 'cn',
    [int]$CheckIntervalSeconds = 30,
    [int]$FailThreshold = 2
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root

$port = if ($env:WEKNORA_PUBLIC_PORT) { $env:WEKNORA_PUBLIC_PORT } else { '80' }
$localUrl = "http://localhost:$port"
$toolsDir = Join-Path $root '.local-tools'
$cpolarExe = Join-Path $toolsDir 'cpolar\cpolar.exe'
$urlFile = Join-Path $root '.local-tools\public-url.txt'
$logDir = Join-Path $env:TEMP 'weknora-cpolar'
$outLog = Join-Path $logDir 'stdout.log'
$errLog = Join-Path $logDir 'stderr.log'

function Wait-Docker {
    param([int]$TimeoutSeconds = 180)
    $deadline = (Get-Date).AddSeconds($TimeoutSeconds)
    while ((Get-Date) -lt $deadline) {
        docker info *> $null
        if ($LASTEXITCODE -eq 0) { return }
        Start-Sleep -Seconds 3
    }
    throw 'Docker 未就绪，请先手动启动 Docker Desktop 后重试'
}

function Ensure-Cpolar {
    if (Test-Path $cpolarExe) { return }
    Write-Host '    未检测到 cpolar，正在下载...' -ForegroundColor Yellow
    New-Item -ItemType Directory -Force -Path $toolsDir | Out-Null
    $zip = Join-Path $toolsDir 'cpolar.zip'
    Invoke-WebRequest -Uri 'https://www.cpolar.com/static/downloads/cpolar-stable-windows-amd64.zip' -OutFile $zip -UseBasicParsing
    Expand-Archive -Path $zip -DestinationPath (Join-Path $toolsDir 'cpolar') -Force
}

function Test-CpolarAuth {
    # 认证信息由 cpolar authtoken 写入用户目录下的 cpolar.yml
    $cfg = Join-Path $env:USERPROFILE '.cpolar\cpolar.yml'
    if ((Test-Path $cfg) -and (Get-Content $cfg -Raw) -match 'authtoken:\s*\S+') { return $true }
    if ($env:CPOLAR_AUTH_TOKEN) { return $true }
    $tokenFile = Join-Path $toolsDir 'cpolar.token'
    if ((Test-Path $tokenFile) -and ((Get-Content $tokenFile -Raw).Trim())) { return $true }
    return $false
}

function Show-PublicUrl {
    param([string]$Url)
    $line = '=' * 68
    Write-Host ''
    Write-Host $line -ForegroundColor Green
    Write-Host '  公网访问地址（发给别人即可打开）' -ForegroundColor Green
    Write-Host ''
    Write-Host "  $Url" -ForegroundColor White
    Write-Host ''
    Write-Host $line -ForegroundColor Green
    Write-Host ''
}

function Start-CpolarTunnel {
    # 启动 cpolar 进程并等待公网地址；失败返回 $null
    New-Item -ItemType Directory -Force -Path $logDir | Out-Null
    Remove-Item $outLog, $errLog -ErrorAction SilentlyContinue
    $proc = Start-Process -FilePath $cpolarExe `
        -ArgumentList 'http', $port, "-region=$Region", '-log=stdout', '-log-level=INFO' `
        -RedirectStandardOutput $outLog -RedirectStandardError $errLog `
        -PassThru -WindowStyle Hidden

    $url = $null
    for ($i = 0; $i -lt 60; $i++) {
        if ($proc.HasExited) { break }
        $txt = (Get-Content $outLog -Raw -ErrorAction SilentlyContinue) + "`n" + (Get-Content $errLog -Raw -ErrorAction SilentlyContinue)
        $m = [regex]::Match($txt, 'https://[a-zA-Z0-9.-]+\.cpolar\.(?:top|cn)')
        if ($m.Success) { $url = $m.Value; break }
        Start-Sleep -Seconds 1
    }

    if (-not $url) {
        if (-not $proc.HasExited) { Stop-Process -Id $proc.Id -Force -ErrorAction SilentlyContinue }
        return $null
    }
    return [pscustomobject]@{ Process = $proc; Url = $url }
}

function Test-TunnelUrl {
    param([string]$Url)
    # 请求公网地址，返回 HTTP 200 才算隧道在线
    try {
        $r = Invoke-WebRequest -Uri $Url -UseBasicParsing -TimeoutSec 15
        return ($r.StatusCode -eq 200)
    } catch {
        return $false
    }
}

# 1. 确保 Docker 可用
if (-not (Get-Command docker -ErrorAction SilentlyContinue)) {
    throw '未找到 docker 命令，请先安装 Docker Desktop'
}
docker info *> $null
if ($LASTEXITCODE -ne 0) {
    Write-Host '[1/4] Docker 未运行，尝试启动 Docker Desktop...' -ForegroundColor Yellow
    $dd = Join-Path $env:ProgramFiles 'Docker\Docker\Docker Desktop.exe'
    if (Test-Path $dd) { Start-Process $dd }
    Wait-Docker 180
}
Write-Host '[1/4] Docker 已就绪' -ForegroundColor Green

# 2. 启动 WeKnora 全部容器
Write-Host '[2/4] 启动 WeKnora 服务...'
docker compose up -d
if ($LASTEXITCODE -ne 0) { throw 'docker compose up -d 执行失败' }

# 3. 等待前端可访问
Write-Host '[3/4] 等待 WeKnora 就绪...'
$ready = $false
for ($i = 0; $i -lt 60; $i++) {
    try {
        $resp = Invoke-WebRequest -Uri $localUrl -UseBasicParsing -TimeoutSec 3
        if ($resp.StatusCode -eq 200) { $ready = $true; break }
    } catch {
        Start-Sleep -Seconds 3
    }
}
if (-not $ready) { throw 'WeKnora 未在预期时间内就绪，请检查 docker compose ps 与容器日志' }
Write-Host '    WeKnora 已就绪' -ForegroundColor Green

# 4. 启动 cpolar 隧道
Ensure-Cpolar
if (-not (Test-CpolarAuth)) {
    Write-Host '[4/4] 缺少 cpolar 认证信息，无法启动。' -ForegroundColor Red
    Write-Host '    请到 https://www.cpolar.com 注册（免费），在后台复制 authtoken，然后执行：' -ForegroundColor Yellow
    Write-Host "    `"$cpolarExe`" authtoken 你的token" -ForegroundColor Yellow
    throw '未配置 cpolar authtoken'
}

Write-Host "[4/4] 启动 cpolar 隧道（地区：$Region）..." -ForegroundColor Cyan

$tunnel = Start-CpolarTunnel
if (-not $tunnel) {
    throw '未能在 60 秒内获取公网地址，请稍后重试或检查 cpolar 账号状态'
}

Set-Content -Path $urlFile -Value $tunnel.Url -Encoding UTF8
Show-PublicUrl $tunnel.Url
if (Test-TunnelUrl $tunnel.Url) {
    Write-Host '  状态：已验证可访问 (HTTP 200)' -ForegroundColor Green
} else {
    Write-Host '  状态：地址已分配，但本机探测未通过（可能需等待几秒或对端网络受限）' -ForegroundColor Yellow
}
Write-Host '  提示：免费版地址每 24 小时变化，重启后也会变化' -ForegroundColor DarkGray
Write-Host "  守护已开启：每 $CheckIntervalSeconds 秒检测一次，连续 $FailThreshold 次失败自动重连" -ForegroundColor DarkGray
Write-Host '  按 Ctrl+C 停止隧道（容器保持运行）' -ForegroundColor DarkGray
Write-Host ''

# 5. 守护循环：检测隧道状态，失效自动重连
$failCount = 0
$retryDelay = 5
try {
    while ($true) {
        Start-Sleep -Seconds $CheckIntervalSeconds

        $alive = (-not $tunnel.Process.HasExited)
        $ok = $alive -and (Test-TunnelUrl $tunnel.Url)
        if ($ok) {
            if ($failCount -gt 0) {
                Write-Host "[守护] $(Get-Date -Format 'HH:mm:ss') 隧道已恢复正常" -ForegroundColor Green
            }
            $failCount = 0
            $retryDelay = 5
            continue
        }

        if ($alive) {
            $failCount++
            Write-Host "[守护] $(Get-Date -Format 'HH:mm:ss') 检测失败（$failCount/$FailThreshold）" -ForegroundColor Yellow
            if ($failCount -lt $FailThreshold) { continue }
        } else {
            Write-Host "[守护] $(Get-Date -Format 'HH:mm:ss') cpolar 进程已退出，准备重连..." -ForegroundColor Yellow
        }

        # 需要重连：先停掉旧进程
        Write-Host '[守护] 正在重启隧道...' -ForegroundColor Cyan
        if ($alive) { Stop-Process -Id $tunnel.Process.Id -Force -ErrorAction SilentlyContinue }
        Start-Sleep -Seconds 2

        $tunnel = $null
        while (-not $tunnel) {
            $tunnel = Start-CpolarTunnel
            if (-not $tunnel) {
                Write-Host "[守护] 重连失败，${retryDelay} 秒后重试..." -ForegroundColor Yellow
                Start-Sleep -Seconds $retryDelay
                $retryDelay = [Math]::Min($retryDelay * 2, 60)
            }
        }

        $failCount = 0
        $retryDelay = 5
        Set-Content -Path $urlFile -Value $tunnel.Url -Encoding UTF8
        Write-Host '[守护] 已重新建立隧道，新地址如下（旧地址已失效）：' -ForegroundColor Green
        Show-PublicUrl $tunnel.Url
        if (Test-TunnelUrl $tunnel.Url) {
            Write-Host '  状态：已验证可访问 (HTTP 200)' -ForegroundColor Green
        } else {
            Write-Host '  状态：地址已分配，但本机探测未通过（可能需等待几秒）' -ForegroundColor Yellow
        }
        Write-Host ''
    }
}
finally {
    if ($tunnel -and $tunnel.Process -and -not $tunnel.Process.HasExited) {
        Stop-Process -Id $tunnel.Process.Id -Force -ErrorAction SilentlyContinue
    }
    Write-Host '隧道已停止。' -ForegroundColor DarkGray
}
