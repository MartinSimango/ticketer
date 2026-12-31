# Installs the app in dist on this computer, checks that it shows the web UI of
# its own daemon, installs it again while it runs, and removes it. For a computer
# that is thrown away. The picture is in screenshots\.
param([Parameter(Mandatory)][string]$Version)
$ErrorActionPreference = "Stop"
$PSNativeCommandUseErrorActionPreference = $true
Set-Location "$PSScriptRoot\.."

$setup = "$PWD\dist\Ticketer-setup.exe"
$dir = "$env:LOCALAPPDATA\Ticketer"
$exe = "$dir\ticketer.exe"
$data = "$env:USERPROFILE\.ticketer"
$log = "$data\logs\ticketer.log"

function Fail($why) { throw "release check: $why" }
function Wait-For($what, [scriptblock]$test, $seconds = 60) {
  for ($i = 0; $i -lt $seconds; $i++) { if (& $test) { return }; Start-Sleep 1 }
  Fail "waited in vain for $what"
}
function User-Path { [Environment]::GetEnvironmentVariable("Path", "User") }
function Install {
  $p = Start-Process $setup /S -PassThru
  if (-not $p.WaitForExit(180000)) { Fail "the installer doesn't finish" }
  if ($p.ExitCode -ne 0) { Fail "the installer says $($p.ExitCode)" }
  $is = & $exe --version
  if ($is -ne $Version) { Fail "installed version $is" }
}
# Lines of the log can be read while the daemon writes them.
function Asked { (Test-Path $log) -and [bool](Get-Content $log | Select-Object -Skip $script:before | Select-String -SimpleMatch 'projects/{project}/columns') }

if (Test-Path $data) { Fail "$data is there already" }
$pathBefore = User-Path
Install
if (-not ((User-Path) -split ";" -contains $dir)) { Fail "PATH lacks ${dir}: $(User-Path)" }
if (-not (Get-ChildItem "$env:APPDATA\Microsoft\Windows\Start Menu" -Recurse -Filter Ticketer.lnk)) { Fail "it isn't in the Start menu" }
foreach ($file in "LICENSE", "THIRD_PARTY_LICENSES.txt") { if (-not (Test-Path "$dir\$file")) { Fail "$file is missing" } }
"Installed in $dir"

& $exe daemon start
& $exe project create WEB "Web App"
& $exe ticket create WEB "Installed on Windows" --status todo
$before = (Get-Content $log).Count
$app = Start-Process "$dir\ticketer-desktop.exe" -PassThru
try {
  # The web UI asks for the columns once it runs in the app's window.
  Wait-For "the web UI in the app's window" { if ($app.HasExited) { Fail "the app has quit" }; Asked }
  Start-Sleep 4
}
finally {
  Add-Type -AssemblyName System.Windows.Forms, System.Drawing
  $all = [System.Windows.Forms.SystemInformation]::VirtualScreen
  $image = [System.Drawing.Bitmap]::new($all.Width, $all.Height)
  [System.Drawing.Graphics]::FromImage($image).CopyFromScreen($all.Location, [System.Drawing.Point]::Empty, $all.Size)
  New-Item -ItemType Directory -Force screenshots | Out-Null
  $image.Save("$PWD\screenshots\windows.png")
}
"The app shows the web UI"

# Again, with the daemon, the app and an agent's "ticketer mcp" running.
$start = [Diagnostics.ProcessStartInfo]@{ FileName = $exe; Arguments = "mcp"; RedirectStandardInput = $true; RedirectStandardOutput = $true; UseShellExecute = $false }
$mcp = [Diagnostics.Process]::Start($start)
Start-Sleep 3
if ($mcp.HasExited) { Fail "ticketer mcp has quit" }
Install
if ($mcp.HasExited) { Fail "installing again ended ticketer mcp" }
if (@((User-Path) -split ";" | Where-Object { $_ -eq $dir }).Count -ne 1) { Fail "PATH has $dir more than once" }
& $exe daemon start
$titles = & $exe ticket list --project WEB
if (-not ("$titles" -match "Installed on Windows")) { Fail "the ticket is gone: $titles" }
"Installed again while it ran, and the ticket is still there"
$mcp.StandardInput.Close()
$mcp.WaitForExit(10000) | Out-Null

Start-Process "$dir\uninstall.exe" /S -Wait
Wait-For "the program to be gone" { -not (Test-Path $exe) }
Wait-For "PATH to be as before" { (User-Path).TrimEnd(";") -eq "$pathBefore".TrimEnd(";") }
if (-not (Test-Path "$data\ticketer.db")) { Fail "removing the app deleted the tickets" }
if (Get-Process ticketer -ErrorAction SilentlyContinue) { Fail "the daemon still runs" }
"Removed, and the tickets are still there"
