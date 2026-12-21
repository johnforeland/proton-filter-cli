# Run Proton filters on existing mail: tick All rules, then confirm.
# Render from the repository root with 'make demo'.
Output docs/demo-run.gif

Set Shell "bash"
Set FontSize 18
Set Width 1000
Set Height 720
Set Padding 20
Set WindowBar Colorful
Set TypingSpeed 60ms
Set WaitTimeout 180s

Hide
Type ". demo/setup.sh && clear && echo READY"
Enter
Wait+Screen /READY/
Type "clear"
Enter
Sleep 1s
Show

Sleep 1s
Type "proton-filter run"
Sleep 800ms
Enter
Sleep 4s

# Tick All rules, go to confirmation, then start
Enter
Sleep 1s
Down@500ms 7
Sleep 600ms
Enter
Sleep 4s
Enter
Sleep 4s
