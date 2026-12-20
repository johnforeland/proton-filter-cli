require ["fileinto", "imap4flags"];

# Calendar invites get their own folder.
if header :contains "Content-Type" "text/calendar" {
    fileinto "Calendar";
    addflag "\\Flagged";
}
