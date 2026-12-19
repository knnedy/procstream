# One screenshot per colour mode at 160x48, from procstream --demo (made-up data).
# Run from the repo root after make build: vhs scripts/vhs/wide.tape (make shots runs both).
Output dist/shots/wide.gif
Set Shell bash
Set FontSize 14
Set Width 1470
Set Height 880
Set Padding 0
Set TypingSpeed 0

Hide
Type "export PATH=$PWD/bin:$PATH PS1='> '; mkdir -p dist/shots; clear"
Enter
Show

Type "procstream --demo"
Enter
Sleep 2.5s
Screenshot dist/shots/dark-wide.png
Type "q"
Sleep 700ms

Type "procstream --demo --theme light"
Enter
Sleep 2.5s
Screenshot dist/shots/light-wide.png
Type "q"
Sleep 700ms

Type "procstream --demo --color 256"
Enter
Sleep 2.5s
Screenshot dist/shots/256-wide.png
Type "q"
Sleep 700ms

Type "procstream --demo --color 16"
Enter
Sleep 2.5s
Screenshot dist/shots/16-wide.png
Type "q"
Sleep 700ms

Type "NO_COLOR=1 procstream --demo"
Enter
Sleep 2.5s
Screenshot dist/shots/nocolor-wide.png
Type "q"
Sleep 700ms

Type "tput cols; tput lines"
Enter
Sleep 300ms
Screenshot dist/shots/size-wide.png
