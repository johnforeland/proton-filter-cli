# Sync local filters to Proton: preview with a dry-run, then sync.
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

# View the changes: open one diff, then back
Down@500ms 5
Sleep 600ms
Enter
Sleep 2s
Down@500ms 3
Enter
Sleep 4s
Enter
Sleep 1s
Down@200ms 4
Sleep 600ms
Enter
Sleep 2s

# Verify with a dry-run, then sync
Down@500ms 4
Sleep 600ms
Enter
Sleep 4s
Enter
Sleep 5s
