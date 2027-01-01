# Makes the folder to copy on a USB stick, for a server and computers on Windows.
# Runs on Windows with Go and Node.js, without Docker:
#   powershell -ExecutionPolicy Bypass -File deploy\windows\package.ps1
$ErrorActionPreference = "Stop"
$ProgressPreference = "SilentlyContinue"
Set-Location (Join-Path $PSScriptRoot "..\..")
$version = (Get-Content VERSION).Trim()
$out = Join-Path (Get-Location) "dist\LabPulse-$version-Windows"
if (Test-Path $out) { throw "$out existe deja : supprime ce dossier d'abord." }
$server = Join-Path $out "server"
New-Item -ItemType Directory -Force "$server\pgsql", "$server\www", "$out\agents\windows", "$out\updates", "dist\downloads" | Out-Null

function Run($name) {
    & $name @args
    if ($LASTEXITCODE -ne 0) { throw "$name $args : code $LASTEXITCODE" }
}

# Official files, always the same: checked by their SHA-256.
function Get-Checked($url, $sha256) {
    $file = Join-Path "dist\downloads" (Split-Path $url -Leaf)
    if (-not (Test-Path $file)) { Invoke-WebRequest -UseBasicParsing $url -OutFile $file }
    if ((Get-FileHash $file -Algorithm SHA256).Hash -ne $sha256) { throw "$file ne correspond pas a son empreinte" }
    $folder = Join-Path "dist\downloads" ([IO.Path]::GetFileNameWithoutExtension($file))
    Expand-Archive -Force $file $folder
    return $folder
}
$caddy = Get-Checked "https://github.com/caddyserver/caddy/releases/download/v2.11.9/caddy_2.11.9_windows_amd64.zip" "ad93112d335ee687100c4c9f11bced16ca590377976b7fe7883882b9e797e472"
$typst = Get-Checked "https://github.com/typst/typst/releases/download/v0.15.1/typst-x86_64-pc-windows-msvc.zip" "19ce3551153c2fe7ee9fa2f95208310c8f4d3209fedb699e0333faf8913f6736"
$postgres = Get-Checked "https://github.com/theseus-rs/postgresql-binaries/releases/download/19.0.0/postgresql-19.0.0-x86_64-pc-windows-msvc.zip" "5b0ceae52de3dbb356a2003fd95c5a323e220bab1e1b6e3ba3bb0da61f8b9ef9"

Write-Host "Programmes..."
$env:CGO_ENABLED = "0"
Run go build -trimpath -ldflags "-s -w -X labpulse/internal/server.Version=$version" -o "$server\server.exe" ./cmd/server
Run go build -trimpath -ldflags "-s -w" -o "$server\labpulse.exe" ./cmd/labpulse
Run go build -trimpath -ldflags "-s -w" -o "$out\Installer-LabPulse.exe" ./cmd/setup
Run go build -trimpath -ldflags "-s -w -X labpulse/internal/agent.Version=$version" -o "$out\agents\windows\labpulse-agent.exe" ./cmd/agent
Push-Location web
Run npm.cmd ci --no-audit --no-fund
Run npm.cmd run generate
Run npm.cmd run build
Pop-Location
Copy-Item -Recurse web\dist\* "$server\www\"

Copy-Item "$caddy\caddy.exe", "deploy\Caddyfile" $server
Copy-Item (Get-ChildItem $typst -Recurse -Filter typst.exe).FullName $server
# Only what a database server needs: no Python, no Tcl, no headers.
$pg = (Get-ChildItem $postgres -Directory | Select-Object -First 1).FullName
New-Item -ItemType Directory "$server\pgsql\bin" | Out-Null
Get-ChildItem "$pg\bin" -File | Where-Object { $_.Name -notmatch "^(python|tcl|tk|perl)" } | Copy-Item -Destination "$server\pgsql\bin"
Copy-Item -Recurse "$pg\lib", "$pg\share" "$server\pgsql\"
Copy-Item -Recurse "$pg\dependency-notices" "$server\pgsql\notices"

# The Microsoft runtime, which a new Windows may not have. Microsoft allows it to
# be given beside a program.
$vswhere = "${env:ProgramFiles(x86)}\Microsoft Visual Studio\Installer\vswhere.exe"
$vs = if (Test-Path $vswhere) { & $vswhere -latest -products * -property installationPath }
$crt = if ($vs) { Get-ChildItem "$vs\VC\Redist\MSVC" -Recurse -Directory -Filter "Microsoft.VC*.CRT" -ErrorAction SilentlyContinue | Where-Object { $_.FullName -match "\\x64\\" -and $_.FullName -notmatch "onecore|debug_nonredist" } | Sort-Object FullName | Select-Object -Last 1 }
# Without the C++ tools of Visual Studio: the runtime installed on this computer.
$crt = if ($crt) { $crt.FullName } else { Join-Path $env:SystemRoot "System32" }
foreach ($dll in "vcruntime140.dll", "vcruntime140_1.dll", "msvcp140.dll") {
    Copy-Item (Join-Path $crt $dll) "$server\pgsql\bin\"
    Copy-Item (Join-Path $crt $dll) $server
}

Run go build -trimpath -ldflags "-s -w" -o "$out\Cle-LabPulse.exe" ./cmd/key

# Signed agents, when the signing key is on this computer.
$key = if ($env:LABPULSE_SIGNING_KEY) { $env:LABPULSE_SIGNING_KEY } else { Join-Path $HOME ".labpulse\signing.key" }
if (Test-Path $key) {
    Run go run ./cmd/release sign -key $key -public internal/agent/update/public.key -version $version -out "$out\updates" -system windows -in "$out\agents\windows\labpulse-agent.exe"
} else {
    Write-Host "Sans cle de signature : les agents ne se mettront pas a jour seuls."
}

Copy-Item deploy\windows\installer-gpo.cmd "$out\agents\windows\"
Copy-Item VERSION, docs\INSTALL-WINDOWS.md, docs\GUIDE.md, docs\ESSAI.md, docs\DEMARCHES.md, docs\PRIVACY.md, docs\TEST-WINDOWS.md, docs\affiche\affiche-information.pdf $out
$size = [math]::Round((Get-ChildItem $out -Recurse -File | Measure-Object Length -Sum).Sum / 1MB)
Write-Host "Pret : $out ($size Mo). Copie ce dossier sur la cle USB."
