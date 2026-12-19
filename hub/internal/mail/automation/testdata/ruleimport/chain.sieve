require ["fileinto", "regex"];
/* An if / elsif / else chain */
if header :matches "subject" "*[Jira]*" {
	fileinto "Work/Jira";
} elsif address :regex "from" "^alerts?@monitoring\\.example$" {
	fileinto "Work/Alerts";
	stop;
} else {
	fileinto "Other";
}
if header :contains "X-Spam-Flag" "YES" {
	discard;
	stop;
}
if body :contains "unsubscribe" {
	fileinto "Promotions";
}
if currentdate :value "ge" "date" "2026-01-01" {
	fileinto "Future";
}
