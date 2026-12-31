@echo off
setlocal EnableExtensions

set "ROOT=%~dp0"
if "%ROOT:~-1%"=="\" set "ROOT=%ROOT:~0,-1%"

where py >nul 2>nul
if not errorlevel 1 goto use_py

where python >nul 2>nul
if not errorlevel 1 goto use_python

echo Python 3 was not found. Install Python 3, then run this file again.
exit /b 1

:use_py
py -3 "%ROOT%\scripts\noodlectl.py" %*
exit /b %ERRORLEVEL%

:use_python
python "%ROOT%\scripts\noodlectl.py" %*
exit /b %ERRORLEVEL%
