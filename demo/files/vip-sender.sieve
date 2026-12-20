require ["imap4flags"];

# Star everything from the boss.
if address :is "From" "boss@example.com" {
    addflag "\\Flagged";
}
