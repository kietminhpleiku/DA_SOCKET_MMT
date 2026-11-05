# Launch three instances on one Windows machine for local testing.
$ErrorActionPreference = "Stop"
Set-Location (Join-Path $PSScriptRoot "..")

go build -o bin/chat.exe ./cmd/chat

$names = @("Quan", "Minh", "Huy")
$ports = @(5001, 5002, 5003)
$procs = @()

for ($i = 0; $i -lt 3; $i++) {
  $procs += Start-Process -PassThru -NoNewWindow `
    -FilePath ".\bin\chat.exe" `
    -ArgumentList "--name", $names[$i], "--port", $ports[$i]
}

$procs | Wait-Process
