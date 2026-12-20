require ["fileinto"];

# Production alerts.
if address :is "From" "alerts@pagerduty.com" {
    fileinto "Alerts";
}
