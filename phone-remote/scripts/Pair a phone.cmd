@echo off
rem Starts a session if needed and opens the pairing page with the QR code.
if exist "%ProgramFiles%\PhoneRemote\phoneremote.exe" (
  "%ProgramFiles%\PhoneRemote\phoneremote.exe" start
) else (
  "%~dp0..\dist\phoneremote.exe" start
)
start "" "http://127.0.0.1:47801/#pair"
