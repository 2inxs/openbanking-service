@echo off
powershell.exe -NoProfile -ExecutionPolicy RemoteSigned -File "%~dp0start-docker.ps1"
exit /b %ERRORLEVEL%
