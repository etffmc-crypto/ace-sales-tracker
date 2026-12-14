@echo off
if exist "%ProgramFiles%\PhoneRemote\phoneremote.exe" (
  "%ProgramFiles%\PhoneRemote\phoneremote.exe" stop
) else (
  "%~dp0..\dist\phoneremote.exe" stop
)
