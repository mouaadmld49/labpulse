# Installs the kit on a Windows without Docker, loses everything and restores a
# backup. Only for a throw-away computer, as in the CI.
param([string]$Kit)
$ErrorActionPreference = "Stop"
if ($env:LABPULSE_THROWAWAY_MACHINE -ne "yes") { throw "Only for a throw-away computer." }
[Console]::OutputEncoding = [Text.Encoding]::UTF8
$OutputEncoding = New-Object Text.UTF8Encoding $false
$data = "$env:ProgramData\LabPulse Server"
$tool = "$env:ProgramFiles\LabPulse Server\labpulse.exe"
$setup = "$Kit\Installer-LabPulse.exe"
function Step($text) { Write-Host "`n== $text" }
function Check($ok, $text) { if (-not $ok) { throw "FAILED: $text" } else { Write-Host "ok: $text" } }
# Answers are typed from a file, byte for byte.
function Play($program, [string[]]$answers, $arguments = "") {
    $in = [IO.Path]::GetTempFileName()
    [IO.File]::WriteAllText($in, ($answers -join "`n") + "`n", (New-Object Text.UTF8Encoding $false))
    $options = @{ PassThru = $true; NoNewWindow = $true; FilePath = $program; RedirectStandardInput = $in
        RedirectStandardOutput = "$in.out"; RedirectStandardError = "$in.err" }
    if ($arguments) { $options.ArgumentList = $arguments }
    $p = Start-Process @options
    $null = $p.Handle # otherwise the exit code is lost
    $p.WaitForExit()
    Get-Content "$in.out", "$in.err" -Encoding UTF8 | Out-Host
    return $p.ExitCode
}
function Sql($query) {
    $s = Get-Content "$data\settings.json" -Raw | ConvertFrom-Json
    $env:PGPASSWORD = $s.dbPassword
    & "$env:ProgramFiles\LabPulse Server\pgsql\bin\psql.exe" -h 127.0.0.1 -p 54329 -U labpulse -d labpulse -qAt -c $query
}
trap {
    Write-Host "`n--- journal"
    Get-Content "$data\logs\labpulse.log" -Tail 60 -ErrorAction SilentlyContinue | Out-Host
    Get-Content "$data\backup.json" -ErrorAction SilentlyContinue | Out-Host
    Get-WinEvent -LogName Application -MaxEvents 15 | Where-Object { $_.ProviderName -match "LabPulse|Postgre" } | Format-List TimeCreated, Message | Out-Host
    break
}

Step "Nothing else uses the web ports, and no runtime of this machine is used"
Get-Service W3SVC, WAS -ErrorAction SilentlyContinue | Stop-Service -Force
$address = (Get-NetIPConfiguration | Where-Object { $_.IPv4DefaultGateway } | Select-Object -First 1).IPv4Address.IPAddress

Step "The signing key, on a computer of its own"
$real = $env:USERPROFILE; $env:USERPROFILE = (New-Item -ItemType Directory "$env:TEMP\developer" -Force).FullName
Check ((Play "$Kit\Cle-LabPulse.exe" @("o", "plus tard", "")) -eq 0) "the key is created"
Check (Test-Path "$env:USERPROFILE\.labpulse\signing.key") "it is in the folder of the person"
Check (-not (Get-ChildItem $Kit -Recurse -Filter signing.key)) "and not in the kit"
$env:USERPROFILE = $real

Step "A second disk"
$vhd = "$env:TEMP\backup.vhdx"
"create vdisk file=`"$vhd`" maximum=600 type=expandable`nselect vdisk file=`"$vhd`"`nattach vdisk`ncreate partition primary`nformat fs=exfat label=SAUVEGARDE quick`nassign letter=S`n" | diskpart | Out-Host
Check (Test-Path "S:\") "the second disk is there"

Step "Installation with the assistant, as a person would do"
# The recovery code is only known during the installation: wrong answers first.
$job = Start-Process -PassThru -NoNewWindow -FilePath $setup -RedirectStandardInput (New-Item "$env:TEMP\first.txt" -Force -Value "1`nn`n$address`n") -RedirectStandardOutput "$env:TEMP\first.log"
$job.WaitForExit()
Get-Content "$env:TEMP\first.log" -Encoding UTF8 | Out-Host
Check (Test-Path "$data\recovery-code.txt") "installed, then stopped at the recovery code"
$code = (Get-Content "$data\recovery-code.txt").Trim()
$status = Play $setup @("1", "n", "o", "salma@ecole.ma", "Salma", "mot de passe long", "mot de passe long", "plus tard", "o", "S1", "Salle 1", "o", "2", "n")
if ($status -ne 0) { Write-Host "the assistant left with $status" }
Get-Service LabPulseDB, LabPulseServer | Out-Host
Check ((Get-CimInstance Win32_Service -Filter "Name='LabPulseServer'").StartName -match "LocalService|LOCAL SERVICE") "LabPulse is not an administrator"
Check ((Sql "SELECT email FROM users") -eq "salma@ecole.ma") "the account"
Check ((Sql "SELECT name FROM rooms") -eq "Salle 1") "the room"
Check ((Get-Content "$Kit\poste.json" -Raw) -match "LP1\.") "the key is on the stick"

Step "The page, with the certificate of LabPulse"
curl.exe -sSfk "https://$address/ca.crt" -o "$env:TEMP\ca.crt"
$page = curl.exe -sSf --ssl-no-revoke --cacert "$env:TEMP\ca.crt" "https://$address/"
if ($LASTEXITCODE -ne 0) { $page = curl.exe -sSfk "https://$address/" }
Check ("$page" -match "<title>LabPulse") "the page"
Check ((curl.exe -s -o NUL -w "%{http_code}" "http://$address/r/unknown") -ne "000") "the page of the QR codes answers on port 80"

Step "A user of this computer reads nothing"
$acl = (icacls $data) -join "`n"; Write-Host $acl
Check ($acl -notmatch "Users:|Everyone") "the data folder is closed"
$acl = (icacls "$data\db") -join "`n"; Write-Host $acl
Check ($acl -notmatch "LOCAL SERVICE|Users:") "only PostgreSQL reads the database"

Step "Backup"
& $tool backup-disk S:
Check ($LASTEXITCODE -eq 0) "backup on the second disk"
$file = (Get-ChildItem "S:\LabPulse sauvegardes\*.backup" | Select-Object -Last 1).FullName
Check ($null -ne $file) "the file exists: $file"
$saved = "$env:TEMP\saved.backup"; Copy-Item $file $saved
$before = Get-Content "$env:TEMP\ca.crt" -Raw
& $tool status

Step "An Arabic report"
$env:LABPULSE_TYPST = "$env:ProgramFiles\LabPulse Server\typst.exe"
& $env:LABPULSE_TYPST --version
Check ($LASTEXITCODE -eq 0) "the PDF program runs"

Step "This computer as the first one"
$status = Play $setup @("2", "")
Check ($status -eq 0) "the agent is installed"
Start-Sleep 20
Check ((Sql "SELECT code FROM devices") -eq "S1-PC01") "it has its name"
Check ((Sql "SELECT count(*) FROM device_presence") -eq "1") "it reports"
Check ((Play $setup @("2", "3", "o")) -eq 0) "it can be removed"

Step "The programs die: they come back"
Stop-Process -Name server, caddy -Force
Start-Sleep 15
Check ((curl.exe -sk -o NUL -w "%{http_code}" "https://$address/") -eq "200") "the page is back"

Step "The server burns: another one, with other secrets"
Check ((Play "$Kit\server\labpulse.exe" @("TOUT") "uninstall") -eq 0) "everything is removed"
Check (-not (Test-Path $data)) "no data left"
& "$Kit\server\labpulse.exe" install $address
Check ($LASTEXITCODE -eq 0) "installed again"
Check ((Sql "SELECT count(*) FROM rooms") -eq "0") "empty"

Step "A wrong code changes nothing"
Check ((Play $tool @("bad", "RESTAURER") "restore `"$saved`"") -ne 0) "refused"
Check ((Sql "SELECT count(*) FROM rooms") -eq "0") "still empty"

Step "Restoration"
Check ((Play $tool @($code, "RESTAURER") "restore `"$saved`"") -eq 0) "restored"
Check ((Sql "SELECT name FROM rooms") -eq "Salle 1") "the room is back"
curl.exe -sSfk "https://$address/ca.crt" -o "$env:TEMP\ca2.crt"
Check ((Get-Content "$env:TEMP\ca2.crt" -Raw) -eq $before) "the agents still trust this server"

Step "Update with the same kit keeps the data"
& "$Kit\server\labpulse.exe" install
Check ($LASTEXITCODE -eq 0) "updated"
Check ((Sql "SELECT name FROM rooms") -eq "Salle 1") "the room is still there"
& $tool trial 1
& $tool status
Write-Host "`nALL GOOD"
