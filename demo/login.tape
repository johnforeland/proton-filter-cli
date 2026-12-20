# Sign in with a QR code. The mock approves the code a few seconds in, as if a
# phone had scanned it. Render from the repository root with 'make demo'.
Output docs/demo-login.gif

Set Shell "bash"
Set FontSize 18
Set Width 1000
Set Height 760
Set Padding 20
Set WindowBar Colorful
Set TypingSpeed 60ms
Set WaitTimeout 180s

Hide
Type ". demo/setup.sh logged-out && clear && echo READY"
Enter
Wait+Screen /READY/
Type "clear"
Enter
Sleep 1s
Show

Sleep 1s
Type "proton-filter login"
Sleep 800ms
Enter
Wait+Screen@30s /Login successful/
Sleep 5s
