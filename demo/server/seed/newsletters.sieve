require ["fileinto"];

# Newsletters go to their own folder.
if header :contains "List-Unsubscribe" "@" {
    fileinto "Newsletters";
}
