!macro customUnInstall
  DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "evwatch-gui"
  nsExec::Exec 'schtasks.exe /Delete /TN "evwatch-daemon" /F'
!macroend
