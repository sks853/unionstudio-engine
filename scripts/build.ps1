# 读取 VERSION 并把版本、提交号、构建时间注入二进制。
# 用法: pwsh -File scripts/build.ps1 [-OutDir <目录>]
param(
    [string]$OutDir = "bin"
)

$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
Push-Location $root
try {
    $version = (Get-Content VERSION -Raw).Trim()
    $commit = "none"
    if (Test-Path .git) { $commit = (git rev-parse --short HEAD 2>$null) }
    if (-not $commit) { $commit = "none" }
    $builtAt = (Get-Date).ToUniversalTime().ToString("yyyy-MM-ddTHH:mm:ssZ")

    $ldflags = "-s -w -X main.version=$version -X main.commit=$commit -X main.builtAt=$builtAt"
    Write-Host "构建 unionstudio-engine $version ($commit)"

    New-Item -ItemType Directory -Force -Path $OutDir | Out-Null
    go build -trimpath -ldflags $ldflags -o "$OutDir/unionstudio-engine.exe" ./cmd/unionstudio-engine
    if ($LASTEXITCODE -ne 0) { throw "go build 失败" }

    $size = [math]::Round((Get-Item "$OutDir/unionstudio-engine.exe").Length / 1MB, 2)
    Write-Host "完成: $OutDir/unionstudio-engine.exe  ($size MB)"

    # 默认社区插件：和引擎放在同一个目录，由平台按文件名找到它。
    # 它走的是和第三方插件完全相同的协议，编在引擎里会破坏「所有社区平等」这件事。
    Write-Host "构建 unionstudio-hub-modelscope $version"
    go build -trimpath -ldflags "-s -w" -o "$OutDir/unionstudio-hub-modelscope.exe" ./cmd/hub-modelscope
    if ($LASTEXITCODE -ne 0) { throw "go build 插件失败" }
    $psize = [math]::Round((Get-Item "$OutDir/unionstudio-hub-modelscope.exe").Length / 1MB, 2)
    Write-Host "完成: $OutDir/unionstudio-hub-modelscope.exe  ($psize MB)"
}
finally {
    Pop-Location
}
