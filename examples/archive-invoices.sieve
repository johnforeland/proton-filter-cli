require ["fileinto", "imap4flags"];

# Archive invoices and mark them read.
if header :contains "Subject" "invoice" {
    fileinto "Archive";
    addflag "\\Seen";
}
