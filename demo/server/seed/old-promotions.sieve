require ["fileinto"];

# Promotions from last year's campaign.
if header :contains "Subject" "50% off" {
    fileinto "Promotions";
}
