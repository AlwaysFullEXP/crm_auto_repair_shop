@echo off
setlocal
pushd "%~dp0" || (
  echo Cannot open the project directory.
  pause
  exit /b 1
)

echo Starting the existing CRM container if needed...
docker compose start app
if errorlevel 1 (
  echo Cannot start the existing CRM container. Check Docker Desktop and the Compose error above.
  goto failed
)

if not exist "data\backups\" mkdir "data\backups"
if not exist "data\backups\" goto failed

set "BACKUP_NAME="
for /f "delims=" %%I in ('powershell.exe -NoProfile -Command "Get-Date -Format yyyy-MM-dd_HH-mm-ss-fffffff"') do set "BACKUP_NAME=shop-%%I.sqlite3"
if not defined BACKUP_NAME goto failed
set "BACKUP_FILE=data\backups\%BACKUP_NAME%"
set "BACKUP_TEMP=%BACKUP_FILE%.part"
if exist "%BACKUP_FILE%" goto failed
if exist "%BACKUP_TEMP%" goto failed

echo Downloading the CRM backup...
curl.exe --fail --silent --show-error --connect-timeout 5 --max-time 180 --retry 5 --retry-connrefused --retry-max-time 30 --output "%BACKUP_TEMP%" "http://127.0.0.1:8080/api/backups"
if errorlevel 1 goto backup_failed
powershell.exe -NoProfile -Command "$ErrorActionPreference = 'Stop'; $file = [IO.File]::OpenRead((Join-Path (Get-Location).Path $env:BACKUP_TEMP)); try { $header = New-Object byte[] 16; if ($file.Read($header, 0, 16) -ne 16 -or [Text.Encoding]::ASCII.GetString($header) -ne ('SQLite format 3' + [char]0)) { throw 'The downloaded file is not a SQLite backup.' } } finally { $file.Dispose() }"
if errorlevel 1 goto backup_failed
ren "%BACKUP_TEMP%" "%BACKUP_NAME%"
if errorlevel 1 goto backup_failed
echo Backup saved to "%BACKUP_FILE%".

echo Building and starting the updated CRM...
docker compose up --build -d
if errorlevel 1 (
  echo Docker update failed. The backup is available at "%BACKUP_FILE%".
  goto failed
)

echo CRM updated. Open http://127.0.0.1:8080
popd
pause
exit /b 0

:backup_failed
if exist "%BACKUP_TEMP%" del "%BACKUP_TEMP%"
echo Backup failed. Docker rebuild was skipped.

:failed
popd
pause
exit /b 1
