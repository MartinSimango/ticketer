; What the installer does besides copying files. Tauri's own script calls these.

; Windows keeps the file of a running program from being replaced, but lets it be
; renamed. The daemon is asked to stop, so that it saves what it is doing. An
; agent's "ticketer mcp" may still run: it goes on with the old file, which the
; next installation deletes.
!macro FREE_TICKETER
  ${If} ${FileExists} "$INSTDIR\ticketer.exe"
    nsExec::Exec '"$INSTDIR\ticketer.exe" daemon stop'
    Pop $0
    Delete "$INSTDIR\ticketer.exe"
    ${If} ${FileExists} "$INSTDIR\ticketer.exe"
      System::Call 'kernel32::GetTickCount() i .r0'
      Rename "$INSTDIR\ticketer.exe" "$INSTDIR\ticketer-old-$0.exe"
    ${EndIf}
  ${EndIf}
  Delete "$INSTDIR\ticketer-old-*.exe"
!macroend

!macro NSIS_HOOK_PREINSTALL
  !insertmacro FREE_TICKETER
!macroend

!macro NSIS_HOOK_POSTINSTALL
  ; The ticketer command, in new terminals.
  nsExec::Exec '"$INSTDIR\ticketer.exe" link'
  Pop $0
  ; SHCNE_ASSOCCHANGED. Without it the taskbar can show a new program without its
  ; icon until the next login.
  System::Call 'shell32::SHChangeNotify(i 0x08000000, i 0, p 0, p 0)'
!macroend

!macro NSIS_HOOK_PREUNINSTALL
  nsExec::Exec '"$INSTDIR\ticketer.exe" link --remove'
  Pop $0
  !insertmacro FREE_TICKETER
!macroend
