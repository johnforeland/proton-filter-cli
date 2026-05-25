require ["fileinto", "imap4flags"];

# Example: archive messages with "invoice" in the subject.
if header :contains "Subject" "invoice" {
    fileinto "Archive";
    setflag "\\Seen";
}
