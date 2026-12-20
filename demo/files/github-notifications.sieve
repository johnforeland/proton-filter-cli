require ["fileinto"];

# Keep GitHub notifications out of the inbox.
if address :is "From" "notifications@github.com" {
    fileinto "GitHub";
}
