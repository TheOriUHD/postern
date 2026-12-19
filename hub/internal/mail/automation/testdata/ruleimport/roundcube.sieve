require ["fileinto","imap4flags","copy","vacation"];
# rule:[Newsletters]
if anyof (header :contains "list-id" "newsletter", address :domain :is "from" "news.example")
{
	fileinto "INBOX.Newsletters";
	addflag "\\Seen";
	stop;
}
# rule:[Boss]
if allof (address :is "from" "boss@corp.example", header :contains "subject" ["urgent", "asap"])
{
	addflag "\\Flagged";
}
# rule:[Old rule]
if false # header :contains "subject" "lottery"
{
	discard;
}
# rule:[Big mail]
if size :over 10M
{
	fileinto :copy "Large";
	keep;
}
# rule:[Not from friends]
if not address :domain :is "from" ["friends.example", "family.example"]
{
	redirect :copy "archive@backup.example";
}
# rule:[Away]
if true
{
	vacation :days 7 :subject "Away" "I'm away until Monday.";
}
