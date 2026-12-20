# Sync local filters to Proton: preview with a dry-run, then confirm.
# Render from the repository root with 'make demo'.
Output docs/demo-sync.gif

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
Type "proton-filter sync --from local --to proton"
Sleep 800ms
Enter
Sleep 4s

# Verify with a dry-run
Down@500ms 4
Sleep 600ms
Enter
Sleep 4s
Enter
Sleep 2s

# Go to confirmation, then start
Down@500ms 3
Sleep 600ms
Enter
Sleep 4s
Enter
Sleep 5s
