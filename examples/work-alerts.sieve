require ["fileinto", "imap4flags"];

# Production alerts: flagged and filed.
if anyof (address :is "From" "alerts@pagerduty.com",
          header :contains "Subject" "[ALERT]") {
    fileinto "Alerts";
    addflag "\\Flagged";
}
