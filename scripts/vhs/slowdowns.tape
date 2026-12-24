# The README's picture of the slowdown list, from procstream --demo (made-up data). Run from the
# repo root after make build: vhs scripts/vhs/slowdowns.tape (make shots runs it).
Output dist/shots/slowdowns.gif
Set Shell bash
Set FontSize 14
Set Width 1470
Set Height 880
Set Padding 0
Set Framerate 12
Set TypingSpeed 0

Hide
Type "export PATH=$PWD/bin:$PATH PS1='> '; clear; procstream --demo"
Enter
Sleep 2.5s
Type "i"
Sleep 1s
Show
Sleep 300ms
Screenshot docs/img/slowdowns.png
Sleep 500ms
Hide
Escape
Type "q"
