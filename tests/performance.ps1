param([int]$Seconds=20,[switch]$Background,[switch]$ClosePanel)
$ErrorActionPreference="Stop"
Set-Location (Split-Path $PSScriptRoot)
$exe=Join-Path $PWD "out\DesktopHub.exe"
$duration=($Seconds+27).ToString()+'s'
$params=@("--smoke=$duration")
if($Background){$params+="--background"}
$proc=Start-Process -FilePath $exe -ArgumentList $params -WindowStyle Hidden -PassThru
function Get-HubSample([int]$RootId){
 $processes=Get-CimInstance -Query "SELECT ProcessId,ParentProcessId,Name FROM Win32_Process WHERE Name = 'msedgewebview2.exe' OR Name = 'DesktopHub.exe'"
 $ids=@($RootId)
 do {
 $size=$ids.Count
 foreach($p in $processes){if($ids -contains $p.ParentProcessId -and $ids -notcontains $p.ProcessId){$ids+=[int]$p.ProcessId}}
 }while ($size -ne $ids.Count)
 $group=Get-Process -Id $ids -ErrorAction SilentlyContinue
 $main=Get-Process -Id $RootId
 [pscustomobject]@{
 Time=Get-Date; Processes=$group.Count; MainMiB=[math]::Round($main.WorkingSet64/1MB,2)
 TreeMiB=[math]::Round(($group | Measure-Object WorkingSet64 -Sum).Sum/1MB,2)
 PrivateMiB=[math]::Round(($group | Measure-Object PrivateMemorySize64 -Sum).Sum/1MB,2)
 CPU=($group | Measure-Object CPU -Sum).Sum
 }
}
Start-Sleep -Seconds 10
if ($ClosePanel) {
 Write-Output "Before closing"
 Get-HubSample $proc.Id
 $ui = Get-CimInstance -Query "SELECT ProcessId FROM Win32_Process WHERE ParentProcessId=$($proc.Id) AND Name='DesktopHub.exe'"
 if (!$ui) { throw 'No UI process' }
 $panel=Get-Process -Id $ui.ProcessId
 if (!$panel.CloseMainWindow() -or !$panel.WaitForExit(4500)) { throw 'Panel did not exit' }
 Start-Sleep -Seconds 3
 Write-Output 'After closing'
}
$first=Get-HubSample $proc.Id
$first
Start-Sleep -Seconds $Seconds
$last=Get-HubSample $proc.Id
$last
$oneCore=100*($last.CPU-$first.CPU)/($last.Time-$first.Time).TotalSeconds
Write-Output ("CPU (one core) {0:N3}% ; CPU (whole machine) {1:N3}%" -f $oneCore,($oneCore/[Environment]::ProcessorCount))
if ($ClosePanel) {
 $another=Start-Process -FilePath $exe -ArgumentList "--smoke=15s" -WindowStyle Hidden -PassThru
 if (!$another.WaitForExit(3000) -or $another.ExitCode -ne 0) {throw "Duplicate did not exit"}
 Start-Sleep -Seconds 5
 Write-Output "Reopened"
 $again=Get-HubSample $proc.Id
 $again
 if($again.Processes -le 1){throw 'UI not reopened'}
}
if(!$proc.WaitForExit(22000)){throw 'Exit timeout'}
Write-Output "Exit $($proc.ExitCode)"
