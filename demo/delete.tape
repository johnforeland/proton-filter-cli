# Delete filters: tick two that only exist on Proton, confirm.
# Render from the repository root with 'make demo'.
Output docs/demo-delete.gif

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
Type "proton-filter delete"
Sleep 800ms
Enter
Sleep 4s

# Tick the two filters that only exist on Proton
Down@500ms 4
Sleep 400ms
Space
Sleep 600ms
Down@500ms 1
Sleep 400ms
Space
Sleep 800ms

# Go to confirmation, then delete
Down@500ms 4
Sleep 600ms
Enter
Sleep 4s
Enter
Sleep 5s
