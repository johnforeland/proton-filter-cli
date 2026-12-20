require ["fileinto", "imap4flags"];

# Newsletters go to their own folder, read.
if anyof (header :contains "List-Unsubscribe" "@",
          header :contains "Subject" "newsletter") {
    fileinto "Newsletters";
    addflag "\\Seen";
}
