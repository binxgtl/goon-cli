# Local Windows x64 preview build. Does not install dependencies, publish, or sign.
[CmdletBinding()]
param([string]$OutputDir)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
if (!$OutputDir) { $OutputDir = Join-Path $root 'dist/studio' }
$OutputDir = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($OutputDir)
$target = 'x86_64-pc-windows-msvc'
$oldGOOS = $env:GOOS; $oldGOARCH = $env:GOARCH; $oldCGO = $env:CGO_ENABLED
$oldTargetDir = $env:CARGO_TARGET_DIR
$oldTargetFlags = $env:CARGO_TARGET_X86_64_PC_WINDOWS_MSVC_RUSTFLAGS
$buildDir = Join-Path $root 'target/studio'
function Assert-Success([string]$Step) {
  if ($LASTEXITCODE -ne 0) { throw "$Step failed (exit $LASTEXITCODE)" }
}
Push-Location $root
try {
  foreach ($program in @('cargo', 'go', 'python', 'node', 'git')) {
    if (!(Get-Command $program -ErrorAction SilentlyContinue)) { throw "Missing prerequisite: $program" }
  }
  New-Item -Force -ItemType Directory $buildDir | Out-Null
  if (!$env:CARGO_TARGET_DIR) { $env:CARGO_TARGET_DIR = Join-Path $root 'target' }
  $cargoDir = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($env:CARGO_TARGET_DIR)
  # A portable ZIP must not depend on a separately installed MSVC runtime DLL.
  $env:CARGO_TARGET_X86_64_PC_WINDOWS_MSVC_RUSTFLAGS = "$oldTargetFlags -Ctarget-feature=+crt-static".Trim()
  & cargo build --release --locked --target $target --bin goon
  Assert-Success 'Rust CLI build'
  $cli = Join-Path $cargoDir "$target/release/goon.exe"
  $env:GOOS = 'windows'; $env:GOARCH = 'amd64'; $env:CGO_ENABLED = '0'
  $studio = Join-Path $buildDir 'Goon-Studio.exe'
  Push-Location (Join-Path $root 'desktop')
  try {
    & go build -trimpath -buildvcs=false -ldflags '-s -w -H=windowsgui' -o $studio .
    Assert-Success 'Go Studio build'
  } finally { Pop-Location }

  & node scripts/third-party-notices.mjs
  Assert-Success 'Rust dependency notices'
  & python scripts/pack-desktop.py pack --studio $studio --cli $cli --out $OutputDir
  Assert-Success 'Windows x64 packaging'
} finally {
  $env:GOOS = $oldGOOS; $env:GOARCH = $oldGOARCH; $env:CGO_ENABLED = $oldCGO
  $env:CARGO_TARGET_DIR = $oldTargetDir
  $env:CARGO_TARGET_X86_64_PC_WINDOWS_MSVC_RUSTFLAGS = $oldTargetFlags
  Pop-Location
}
