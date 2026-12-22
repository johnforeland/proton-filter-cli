require ["fileinto"];

# File receipts away.
if header :contains "Subject" "receipt" {
    fileinto "Receipts";
}
