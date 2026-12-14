@echo off
rem Installs Phone Remote for full access (lock screen + admin prompts). Run once per PC.
net session >nul 2>&1
if %errorlevel% neq 0 (
  echo Asking Windows for administrator permission...
  powershell -NoProfile -Command "Start-Process -FilePath '%~f0' -Verb RunAs"
  exit /b
)
"%~dp0..\dist\phoneremote.exe" install
echo.
if %errorlevel% equ 0 start "" "http://127.0.0.1:47801/#pair"
pause
