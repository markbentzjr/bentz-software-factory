@echo off
setlocal EnableExtensions

set "FACTORY_ROOT=%~dp0"
if "%FACTORY_ROOT:~-1%"=="\" set "FACTORY_ROOT=%FACTORY_ROOT:~0,-1%"
set "NOODLE_PROJECT_DIR=%FACTORY_ROOT%"
set "LAUNCHER=%~dp0noodle\noodle.bat"

if not exist "%LAUNCHER%" (
  echo Noodle launcher not found at %LAUNCHER%.
  echo Expected the noodle folder beside this file.
  exit /b 1
)

call "%LAUNCHER%" %*
exit /b %ERRORLEVEL%
