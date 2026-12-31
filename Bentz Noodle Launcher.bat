@echo off
setlocal EnableExtensions

set "LAUNCHER=%~dp0noodle\noodle.bat"

if not exist "%LAUNCHER%" (
  echo Noodle launcher not found at %LAUNCHER%.
  echo Expected the noodle folder beside this file.
  exit /b 1
)

call "%LAUNCHER%" %*
exit /b %ERRORLEVEL%
