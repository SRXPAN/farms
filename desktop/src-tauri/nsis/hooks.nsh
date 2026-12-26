; Explorer keeps the picture of a shortcut in memory, so an update of the program would leave the old
; icon on the desktop and the taskbar until the next sign-in. Ask it to read the icons again.
!macro NSIS_HOOK_POSTINSTALL
  ; SHCNE_UPDATEITEM with SHCNF_PATHW | SHCNF_FLUSHNOWAIT
  System::Call 'shell32::SHChangeNotify(i 0x2000, i 0x3005, w "$INSTDIR\${MAINBINARYNAME}.exe", p 0)'
  System::Call 'shell32::SHChangeNotify(i 0x2000, i 0x3005, w "$DESKTOP\${PRODUCTNAME}.lnk", p 0)'
  System::Call 'shell32::SHChangeNotify(i 0x2000, i 0x3005, w "$SMPROGRAMS\$AppStartMenuFolder\${PRODUCTNAME}.lnk", p 0)'
  ; SHCNE_ASSOCCHANGED drops the image list of Explorer, ie4uinit the icon cache on the disk.
  System::Call 'shell32::SHChangeNotify(i 0x08000000, i 0x1000, p 0, p 0)'
  nsExec::Exec '"$SYSDIR\ie4uinit.exe" -show'
  Pop $0
!macroend
