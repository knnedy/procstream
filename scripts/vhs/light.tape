# A light terminal at 160x48: auto must find the light background on its own, from --demo.
# Run from the repo root after make build: vhs scripts/vhs/light.tape (make shots runs it).
Output dist/shots/light.gif
Set Shell bash
Set FontSize 14
Set Width 1470
Set Height 880
Set Padding 0
Set TypingSpeed 0
Set Theme "Builtin Light"

Hide
Type "export PATH=$PWD/bin:$PATH PS1='> '; mkdir -p dist/shots; clear"
Enter
Show

Type "procstream --demo"
Enter
Sleep 2.5s
Screenshot dist/shots/auto-light-terminal.png
Type "q"
Sleep 700ms
