#requires -Version 5.0
<#
.SYNOPSIS
  验证 ReqTap HTTPS 拦截链路: 导入 CA → 启动 → 规则测试 → 核对流量
.DESCRIPTION
  专为 Windows 11 优化，包含更详细的证书诊断信息。
#>

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

$Root      = Split-Path -Parent $MyInvocation.MyCommand.Path
$CaPath    = Join-Path $Root 'data\ca\ca.crt'
$Exe       = Join-Path $Root 'ReqTap.exe'
$Api       = 'http://127.0.0.1:9091'
$Proxy     = '127.0.0.1:9090'
$TestHost  = 'example.com'
$TestUrl   = "https://$TestHost/"
$TestRuleId = 'rule_verify_tmp'

function Write-Step($msg) { Write-Host "`n[step] $msg" -ForegroundColor Cyan }
function Write-OK($msg)   { Write-Host "  [✅] $msg" -ForegroundColor Green }
function Write-FAIL($msg) { Write-Host "  [❌] $msg" -ForegroundColor Red }
function Write-WARN($msg) { Write-Host "  [⚠️] $msg" -ForegroundColor Yellow }
function Write-INFO($msg) { Write-Host "  [i ] $msg" -ForegroundColor DarkGray }

$global:overall = $true

# ========== 0. 预检 ==========
Write-Step '0. 预检环境与诊断信息'

Write-INFO "操作系统: $([System.Environment]::OSVersion.VersionString)"
Write-INFO "PowerShell: $($PSVersionTable.PSVersion)"

if (-not (Test-Path $CaPath)) {
    Write-WARN "CA 证书不存在: $CaPath"
    Write-INFO "请先启动 ReqTap.exe 让它生成 CA 证书，或运行: .\ReqTap.exe"
    # 尝试直接生成
    if (Test-Path $Exe) {
        Write-INFO '尝试启动 ReqTap 以生成 CA...'
        $p = Start-Process -FilePath $Exe -WorkingDirectory $Root -WindowStyle Hidden -PassThru
        Start-Sleep -Seconds 3
        if (Test-Path $CaPath) { Write-OK 'CA 证书已生成' } else { Write-FAIL '仍无法生成 CA'; $global:overall = $false }
    }
}

if (-not (Test-Path $CaPath)) { Write-FAIL "找不到 CA 证书。无法继续"; exit 1 }

# 检查 CA 证书内容
Write-INFO "CA 证书路径: $CaPath"
$caInfo = & certutil -dump $CaPath 2>&1 | Select-String -Pattern 'Subject:|Issuer:|NotBefore:|NotAfter:|Serial:|ExtKeyUsage|BasicConstraints|KeyUsage' | ForEach-Object { $_.Line.Trim() }
foreach ($l in $caInfo) { Write-INFO "  $l" }

# Edge 路径
if (-not (Get-Command edge -ErrorAction SilentlyContinue)) {
    $edgePaths = @(
        'C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe',
        'C:\Program Files\Microsoft\Edge\Application\msedge.exe'
    )
    $edge = $null
    foreach ($p in $edgePaths) { if (Test-Path $p) { $edge = $p; break } }
    if (-not $edge) { Write-FAIL '找不到 Edge'; exit 1 }
} else { $edge = (Get-Command edge).Source }
Write-OK "Edge: $edge"

# ========== 1. 清理旧证书 ==========
Write-Step '1. 清理旧 ReqTab/ReqTap 证书'
$oldCerts = @()
try {
    $allStores = @('Cert:\LocalMachine\Root', 'Cert:\CurrentUser\Root')
    foreach ($s in $allStores) {
        $found = Get-ChildItem $s -ErrorAction SilentlyContinue | Where-Object {
            $_.Subject -match 'Req[Tt]ap|Req[Tt]ab'
        }
        $oldCerts += $found
    }
} catch { }

if ($oldCerts.Count -eq 0) {
    Write-OK '无残留旧证书'
} else {
    foreach ($c in $oldCerts) {
        Write-INFO "删除旧证书: $($c.Subject) (thumb=$($c.Thumbprint))"
        $storePath = if ($c.PSParentPath -match 'LocalMachine') { 'LocalMachine' } else { 'CurrentUser' }
        if ($storePath -eq 'LocalMachine') {
            $null = & certutil -delstore Root $c.Thumbprint 2>&1
        } else {
            $null = & certutil -user -delstore Root $c.Thumbprint 2>&1
        }
    }
    Write-OK '已清理旧证书'
}

# ========== 2. 安装当前 CA ==========
Write-Step '2. 安装 CA 到受信任根证书颁发机构'

$alreadyTrusted = $false
try {
    $found = Get-ChildItem Cert:\LocalMachine\Root -ErrorAction SilentlyContinue | Where-Object { $_.Subject -match 'ReqTap' }
    if ($found) { $alreadyTrusted = $true; Write-INFO "已在 LocalMachine\Root 中: $($found.Thumbprint)" }
} catch { }
if (-not $alreadyTrusted) {
    try {
        $found = Get-ChildItem Cert:\CurrentUser\Root -ErrorAction SilentlyContinue | Where-Object { $_.Subject -match 'ReqTap' }
        if ($found) { $alreadyTrusted = $true; Write-INFO "已在 CurrentUser\Root 中: $($found.Thumbprint)" }
    } catch { }
}

if (-not $alreadyTrusted) {
    $imported = $false

    # 策略 1: certutil → LocalMachine\Root (直接)
    $cu = & certutil -addstore -f Root $CaPath 2>&1
    if ($LASTEXITCODE -eq 0) {
        Write-OK '导入 LocalMachine\Root 成功（全机生效）'
        $imported = $true
    } else {
        Write-INFO "certutil 命令输出: $($cu -join '; ')"
        Write-INFO '尝试 UAC 提权...'

        # 策略 2: RunAs 提权
        $r = Start-Process certutil "-addstore -f Root `"$CaPath`"" -Verb RunAs -Wait -PassThru -WindowStyle Hidden
        if ($r.ExitCode -eq 0) {
            Write-OK '通过 UAC 提权导入 LocalMachine\Root 成功'
            $imported = $true
        } else {
            # 策略 3: CurrentUser\Root
            Write-INFO '退到 CurrentUser\Root...'
            $cuUser = & certutil -user -addstore -f Root $CaPath 2>&1
            if ($LASTEXITCODE -eq 0) {
                Write-OK '导入 CurrentUser\Root 成功（当前用户）'
                $imported = $true
            } else {
                Write-FAIL "所有导入策略均失败: $($cuUser -join '; ')"
                $global:overall = $false
            }
        }
    }

    if ($imported) {
        # 验证导入后证书确实在存储中
        Start-Sleep -Seconds 1
        $verifyFound = Get-ChildItem Cert:\LocalMachine\Root -ErrorAction SilentlyContinue | Where-Object { $_.Subject -match 'ReqTap' }
        if (-not $verifyFound) {
            $verifyFound = Get-ChildItem Cert:\CurrentUser\Root -ErrorAction SilentlyContinue | Where-Object { $_.Subject -match 'ReqTap' }
        }
        if ($verifyFound) {
            Write-OK "验证通过: 证书已在受信任根存储中"
        } else {
            Write-WARN "导入命令成功但未在存储中找到证书，请检查"
        }
    }
} else {
    Write-OK 'CA 已在受信任根中，跳过安装'
}

# ========== 3. 启动 ReqTap ==========
Write-Step '3. 确认 ReqTap 运行中'

function Test-Port($port) {
    $c = Get-NetTCPConnection -LocalPort $port -State Listen -ErrorAction SilentlyContinue
    return [bool]$c
}

$reqtapStartedByUs = $false
if (-not (Test-Port 9090)) {
    Write-INFO '端口 9090 无监听，启动 ReqTap...'
    if (-not (Test-Path $Exe)) {
        Push-Location $Root
        try { go build -o $Exe .; if ($LASTEXITCODE -ne 0) { throw 'go build failed' } }
        finally { Pop-Location }
    }
    $p = Start-Process -FilePath $Exe -WorkingDirectory $Root -WindowStyle Hidden -PassThru
    $reqtapStartedByUs = $p.Id
    $ok = $false
    for ($i = 0; $i -lt 30; $i++) {
        Start-Sleep -Milliseconds 300
        if (Test-Port 9090) { $ok = $true; break }
    }
    if ($ok) { Write-OK "ReqTap 已启动 (pid=$reqtapStartedByUs)" }
    else { Write-FAIL 'ReqTap 启动超时'; exit 1 }
} else {
    Write-OK 'ReqTap 已在监听 9090'
}

# ========== 4. API 诊断 ==========
Write-Step '4. 检查 API 及 CA 安装状态'

try {
    $status = Invoke-RestMethod "$Api/api/status" -TimeoutSec 5
    Write-OK "API 就绪: status=$($status.status), rules=$($status.rules), traffic=$($status.traffic)"
} catch {
    Write-FAIL "API 不可达: $($_.Exception.Message)"
    $global:overall = $false
}

# 尝试通过 API 触发 CA 安装
try {
    $installResult = Invoke-RestMethod "$Api/api/ca/install" -Method Post -TimeoutSec 15
    Write-INFO "API 安装结果: $($installResult.result)"
} catch {
    Write-INFO "API 安装调用失败 (可能已安装): $($_.Exception.Message)"
}

# ========== 5. 临时规则 ==========
Write-Step '5. 安装测试 block 规则'

try { Invoke-RestMethod "$Api/api/rules/$TestRuleId" -Method Delete -TimeoutSec 5 | Out-Null } catch { }

$rule = [PSCustomObject]@{
    id      = $TestRuleId
    name    = 'verify_tmp_block'
    enabled = $true
    priority = 999
    match   = [PSCustomObject]@{ type = 'url_contains'; value = $TestHost }
    action  = 'block'
    block   = [PSCustomObject]@{ status_code = 418; body = 'REQTAP_VERIFY_BLOCKED' }
} | ConvertTo-Json -Depth 6

try {
    Invoke-RestMethod "$Api/api/rules" -Method Post -Body $rule -ContentType 'application/json' -TimeoutSec 5 | Out-Null
    Write-OK '测试规则已安装'
} catch {
    Write-FAIL "规则安装失败: $($_.Exception.Message)"
    $global:overall = $false
}

# ========== 6. 清空流量 + Edge 访问 ==========
Write-Step '6. 清空流量 → Edge 访问 → 等待拦截'

try { Invoke-RestMethod "$Api/api/traffic" -Method Delete -TimeoutSec 5 | Out-Null } catch { }

$tmpProfile = Join-Path $env:TEMP ("reqtap_verify_edge_" + [guid]::NewGuid().ToString('N'))
Write-INFO "临时 Profile: $tmpProfile"

$args = @(
    '--headless=new', '--disable-gpu', '--no-sandbox',
    "--user-data-dir=$tmpProfile",
    '--dump-dom', '--virtual-time-budget=15000',
    "--proxy-server=http://$Proxy",
    $TestUrl
)

Write-INFO "启动 Edge 访问 $TestUrl ..."
$domOutput = & $edge @args 2>&1
$domText   = ($domOutput | Out-String)

# 诊断 Edge 输出
if ($domText -match 'REQTAP_VERIFY_BLOCKED') {
    Write-OK 'Edge 输出包含 REQTAP_VERIFY_BLOCKED — block 直接生效！'
} elseif ($domText -match 'ERR_CERT|err_cert|certificate|SSL_ERROR|security') {
    Write-WARN 'Edge 输出含证书/安全相关错误，请检查 CA 是否正确安装'
    Write-INFO "Edge 错误摘要: $(($domText -split '\n' | Select-String -Pattern 'ERR_|error|Error|cert|ssl' | ForEach-Object { $_ }) -join ' | ')"
} elseif ($domText -match 'Example Domain') {
    Write-OK 'Edge 成功加载 example.com（可能绕过了代理或证书正常）'
} else {
    Write-INFO "Edge 输出 (200字): $(($domText -replace '\s+',' ').Substring(0,[Math]::Min(200,$domText.Length)))"
}

# ========== 7. 核对流量 ==========
Write-Step '7. 核对 ReqTap 流量'
Start-Sleep -Milliseconds 1000

$captured = $false
$hit = $null
for ($i = 0; $i -lt 15; $i++) {
    try {
        $list = Invoke-RestMethod "$Api/api/traffic" -TimeoutSec 5
        $hit  = $list | Where-Object { $_.url -match [regex]::Escape($TestHost) }
        if ($hit) { $captured = $true; break }
    } catch { }
    Start-Sleep -Milliseconds 500
}

if ($captured) {
    Write-OK 'ReqTap 捕获到 example.com 的 HTTPS 请求 — MITM 链路正常！'
    foreach ($h in $hit) {
        Write-INFO "  $($h.method) $($h.url) → status=$($h.status_code) hooked=$($h.hooked) blocked=$($h.blocked)"
    }
    if (($hit | Where-Object { $_.blocked }).Count -gt 0) {
        Write-OK 'block 规则命中，阻断生效！'
    }
} else {
    Write-FAIL "未在 ReqTap 流量中捕获到 $TestHost"

    Write-Host ''
    Write-Host '  ▸ Windows 11 诊断建议:' -ForegroundColor Yellow
    Write-Host '    1. 确认系统代理已设置为 127.0.0.1:9090'
    Write-Host '      设置 → 网络和 Internet → 代理 → 手动代理设置'
    Write-Host '    2. 以管理员身份运行 ReqTap.exe 让 CA 自动安装到 LocalMachine'
    Write-Host '    3. 打开 certmgr.msc → 受信任的根证书颁发机构 → 证书'
    Write-Host '       查找 "ReqTap Root CA"，双击 → 证书路径 应显示 "该证书没有问题"'
    Write-Host '    4. 若 Edge 仍然不信任，尝试在 Edge 中访问:'
    Write-Host '       edge://settings/privacy → 安全性 → 关闭"增强的 Web 安全性"（如有）'
    Write-Host '    5. 备选方案: 用 -ignore-certificate-errors 启动 Edge 验证代理本身'
    Write-Host "       edge --ignore-certificate-errors --proxy-server=http://$Proxy $TestUrl"
    $global:overall = $false
}

# ========== 8. 清理 ==========
Write-Step '8. 清理'

try { Invoke-RestMethod "$Api/api/rules/$TestRuleId" -Method Delete -TimeoutSec 5 | Out-Null; Write-OK '已删除临时规则' }
catch { Write-INFO '删除临时规则失败（可忽略）' }

Remove-Item -Recurse -Force $tmpProfile -ErrorAction SilentlyContinue

# ========== 汇总 ==========
Write-Host ''
if ($global:overall) {
    Write-Host '======== ✅ 全部通过：ReqTap HTTPS 拦截链路正常 ========' -ForegroundColor Green
} else {
    Write-Host '======== ❌ 有检查未通过，请按上述诊断排查 ========' -ForegroundColor Red
    Write-Host ''
    Write-Host '快速验证（绕过证书检查测试代理）：' -ForegroundColor Yellow
    Write-Host "  & '$edge' --ignore-certificate-errors --proxy-server=http://$Proxy $TestUrl" -ForegroundColor White
}

if ($reqtapStartedByUs) {
    Write-INFO "ReqTap 仍在运行 (pid=$reqtapStartedByUs)，如需关闭请手动结束进程"
}
