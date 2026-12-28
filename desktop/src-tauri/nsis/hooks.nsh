; Setup skips WebView2 when the registry names a version. The record can outlive the files (a cleaned disk), then the
; window would not open. Microsoft's installer refuses to repair a machine-wide record without an administrator, so the
; person is asked for that permission only in this case.
!define WV2 "Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}"
!macro FindWebView2
  ReadRegStr $1 HKLM "SOFTWARE\WOW6432Node\${WV2}" "pv"
  ReadRegStr $2 HKLM "SOFTWARE\WOW6432Node\${WV2}" "location"
  ${If} $2 == ""
    StrCpy $2 "$PROGRAMFILES32\Microsoft\EdgeWebView\Application"
  ${EndIf}
  ReadRegStr $3 HKCU "SOFTWARE\${WV2}" "pv"
  ReadRegStr $4 HKCU "SOFTWARE\${WV2}" "location"
  ${If} $4 == ""
    StrCpy $4 "$LOCALAPPDATA\Microsoft\EdgeWebView\Application"
  ${EndIf}
  StrCpy $0 ""
  ${If} ${FileExists} "$2\$1\msedgewebview2.exe"
  ${OrIf} ${FileExists} "$4\$3\msedgewebview2.exe"
    StrCpy $0 "found"
  ${EndIf}
!macroend

!macro RepairWebView2
  !insertmacro FindWebView2
  ${If} $0 == ""
    DetailPrint "$(installingWebview2)"
    File "/oname=$TEMP\MicrosoftEdgeWebview2Setup.exe" "${WEBVIEW2BOOTSTRAPPERPATH}"
    ExecWait '"$TEMP\MicrosoftEdgeWebview2Setup.exe" ${WEBVIEW2INSTALLERARGS} /install' $5
    !insertmacro FindWebView2
  ${EndIf}
  ${If} $0 == ""
  ${AndIf} ${Cmd} `MessageBox MB_YESNO|MB_ICONQUESTION "Файли Microsoft WebView2 на цьому комп’ютері пошкоджено, без них вікно програми не відкриється.$\n$\nПолагодити зараз? Windows попросить дозвіл адміністратора." /SD IDNO IDYES`
    ExecShellWait "runas" "$TEMP\MicrosoftEdgeWebview2Setup.exe" "${WEBVIEW2INSTALLERARGS} /install"
    !insertmacro FindWebView2
    ${If} $0 == ""
      MessageBox MB_OK|MB_ICONEXCLAMATION "WebView2 не встановлено. Перевірте інтернет і запустіть Setup ще раз." /SD IDOK
    ${EndIf}
  ${EndIf}
!macroend

; The farm stands beside the program and stays after an uninstall, together with the keys of the services. The person
; hears about it and may remove the keys. An update and a silent run ask nothing and keep everything.
!macro KeysLeftIn DIR
  ${If} ${FileExists} "${DIR}\.env"
  ${OrIf} ${FileExists} "${DIR}\.env.vault"
    ${If} ${Cmd} `MessageBox MB_YESNO|MB_ICONQUESTION|MB_DEFBUTTON2 "Ваші відео, канали й розклад лишилися в теці$\n${DIR}$\n$\nТам само лежать ключі підключених сервісів. Видалити ключі й налаштування? Відео й база лишаться." /SD IDNO IDYES`
      Delete "${DIR}\.env.vault*"
      Delete "${DIR}\.env.bak"
      Delete "${DIR}\.env.lock"
      Delete "${DIR}\.env"
    ${EndIf}
  ${EndIf}
!macroend

!macro NSIS_HOOK_POSTUNINSTALL
  ${If} $UpdateMode <> 1
    ; An update from the program brings files this uninstaller has never heard of. Version 0.1 kept the farm here: such a
    ; folder is left alone.
    ${IfNot} ${FileExists} "$INSTDIR\data\factory.db"
      Delete "$INSTDIR\factory.exe"
      Delete "$INSTDIR\package.json"
      RMDir /r "$INSTDIR\adapters"
      RMDir /r "$INSTDIR\config"
      RMDir /r "$INSTDIR\licenses"
      RMDir /r "$INSTDIR\data\assets\fonts"
      RMDir "$INSTDIR\data\assets"
      RMDir "$INSTDIR\data"
      RMDir "$INSTDIR"
    ${EndIf}
    ${GetFileName} "$INSTDIR" $R9
    !insertmacro KeysLeftIn "$INSTDIR"
    !insertmacro KeysLeftIn "$INSTDIR-data"
    ${If} "$INSTDIR-data" != "$LOCALAPPDATA\$R9-data"
      !insertmacro KeysLeftIn "$LOCALAPPDATA\$R9-data"
    ${EndIf}
  ${EndIf}
!macroend

; Explorer keeps the picture of a shortcut in memory, so an update of the program would leave the old
; icon on the desktop and the taskbar until the next sign-in. Ask it to read the icons again.
!macro NSIS_HOOK_POSTINSTALL
  !insertmacro RepairWebView2
  ; SHCNE_UPDATEITEM with SHCNF_PATHW | SHCNF_FLUSHNOWAIT
  System::Call 'shell32::SHChangeNotify(i 0x2000, i 0x3005, w "$INSTDIR\${MAINBINARYNAME}.exe", p 0)'
  System::Call 'shell32::SHChangeNotify(i 0x2000, i 0x3005, w "$DESKTOP\${PRODUCTNAME}.lnk", p 0)'
  System::Call 'shell32::SHChangeNotify(i 0x2000, i 0x3005, w "$SMPROGRAMS\$AppStartMenuFolder\${PRODUCTNAME}.lnk", p 0)'
  ; SHCNE_ASSOCCHANGED drops the image list of Explorer, ie4uinit the icon cache on the disk.
  System::Call 'shell32::SHChangeNotify(i 0x08000000, i 0x1000, p 0, p 0)'
  nsExec::Exec '"$SYSDIR\ie4uinit.exe" -show'
  Pop $0
!macroend
