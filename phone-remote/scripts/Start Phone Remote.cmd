@echo off
rem Starts a session. This is what Jarvis runs.
if exist "%ProgramFiles%\PhoneRemote\phoneremote.exe" (
  "%ProgramFiles%\PhoneRemote\phoneremote.exe" start
) else (
  "%~dp0..\dist\phoneremote.exe" start
)
