# Copy filters between local and Proton: view a diff, tick one, confirm.
# Render from the repository root with 'make demo'.
Output docs/demo-copy.gif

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
Type "proton-filter copy"
Sleep 800ms
Enter
Sleep 4s

# View the diff of newsletters, then go back
Down@500ms 3
Right@500ms 2
Sleep 600ms
Enter
Sleep 4s
Enter
Sleep 1s

# Tick calendar-invites for Proton, go to confirmation, then start
Up@500ms 2
Sleep 400ms
Space
Sleep 800ms
Down@300ms 8
Sleep 600ms
Enter
Sleep 4s
Enter
Sleep 5s
