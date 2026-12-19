# One screenshot per colour mode at 80x24, from procstream --demo (made-up data).
# Run from the repo root after make build: vhs scripts/vhs/compact.tape (make shots runs both).
Output dist/shots/compact.gif
Set Shell bash
Set FontSize 14
Set Width 750
Set Height 450
Set Padding 0
Set TypingSpeed 0

Hide
Type "export PATH=$PWD/bin:$PATH PS1='> '; mkdir -p dist/shots; clear"
Enter
Show

Type "procstream --demo"
Enter
Sleep 2.5s
Screenshot dist/shots/dark-compact.png
Type "q"
Sleep 700ms

Type "procstream --demo --theme light"
Enter
Sleep 2.5s
Screenshot dist/shots/light-compact.png
Type "q"
Sleep 700ms

Type "procstream --demo --color 256"
Enter
Sleep 2.5s
Screenshot dist/shots/256-compact.png
Type "q"
Sleep 700ms

Type "procstream --demo --color 16"
Enter
Sleep 2.5s
Screenshot dist/shots/16-compact.png
Type "q"
Sleep 700ms

Type "NO_COLOR=1 procstream --demo"
Enter
Sleep 2.5s
Screenshot dist/shots/nocolor-compact.png
Type "q"
Sleep 700ms

Type "tput cols; tput lines"
Enter
Sleep 300ms
Screenshot dist/shots/size-compact.png
