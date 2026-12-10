@echo off
setlocal
chcp 65001 >nul
cd /d "%~dp0"
title Farm Workbench

if not exist ".env" (
  echo [!] Файл .env не знайдено. Створюю його з .env.example - впишіть LLM_API_KEY, збережіть і запустіть знову.
  copy ".env.example" ".env" >nul
  notepad ".env"
  exit /b 1
)

if not exist "bin\factory.exe" (
  echo [i] bin\factory.exe не знайдено - збираю з вихідного коду...
  where go >nul 2>nul || (
    echo [!] Go не встановлено. Встановіть Go або зберіть factory.exe на іншій машині.
    pause
    exit /b 1
  )
  set "GOCACHE=%~dp0.cache\go-build"
  set "GOMODCACHE=%~dp0.cache\gomod"
  set "GOPATH=%~dp0.cache\gopath"
  set "GOTOOLCHAIN=local"
  go build -o bin\factory.exe .\cmd\factory || (
    pause
    exit /b 1
  )
)

echo Visual Workbench запускається. Браузер відкриється автоматично; щоб зупинити - закрийте це вікно або Ctrl+C.
"bin\factory.exe" ui
if errorlevel 1 pause
