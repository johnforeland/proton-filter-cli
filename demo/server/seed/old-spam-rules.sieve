require ["fileinto"];

# Spam rules from the old address.
if address :is "To" "me@old-domain.example" {
    fileinto "Spam";
}
