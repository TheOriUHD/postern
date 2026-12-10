package phish

import "testing"

const gmailHeaders = "Delivered-To: ada@gmail.com\r\n" +
	"Received: by 2002:a05:7300:1234 with SMTP id abc; Thu, 10 Dec 2026 11:00:02 -0800 (PST)\r\n" +
	"Received: from mail-sor-f41.google.com (mail-sor-f41.google.com. [209.85.220.41])\r\n" +
	"        by mx.google.com with ESMTPS id x1sor; Thu, 10 Dec 2026 11:00:01 -0800 (PST)\r\n" +
	"Authentication-Results: mx.google.com;\r\n" +
	"       dkim=pass header.i=@accounts.google.com header.s=20230601 header.b=abc;\r\n" +
	"       spf=pass (google.com: domain of 3abc@gaia.bounces.google.com designates 209.85.220.41 as permitted sender) smtp.mailfrom=3abc@gaia.bounces.google.com;\r\n" +
	"       dmarc=pass (p=REJECT sp=REJECT dis=NONE) header.from=accounts.google.com\r\n" +
	"Return-Path: <3abc@gaia.bounces.google.com>\r\n" +
	"From: Google <no-reply@accounts.google.com>\r\n" +
	"Subject: =?UTF-8?Q?Sicherheitswarnung_f=C3=BCr_Ihr_Konto?=\r\n" +
	"X-Mailer: Google Accounts\r\n" +
	"\r\n" +
	"body\r\n"

func TestOriginFromGmailHeaders(t *testing.T) {
	lines, h, err := Headers([]byte(gmailHeaders))
	if err != nil {
		t.Fatal(err)
	}
	o := MessageOrigin(h)
	if o.MailedBy != "gaia.bounces.google.com" || o.SignedBy != "accounts.google.com" {
		t.Errorf("mailed-by %q signed-by %q", o.MailedBy, o.SignedBy)
	}
	if o.SPF != "pass" || o.DKIM != "pass" || o.DMARC != "pass" {
		t.Errorf("results %q %q %q", o.SPF, o.DKIM, o.DMARC)
	}
	if o.Encrypted == nil || !*o.Encrypted {
		t.Errorf("encrypted = %v, want true (ESMTPS into Gmail; its internal hop says SMTP)", o.Encrypted)
	}
	if o.ReturnPath != "3abc@gaia.bounces.google.com" || o.Mailer != "Google Accounts" {
		t.Errorf("return-path %q mailer %q", o.ReturnPath, o.Mailer)
	}
	var subject string
	for _, l := range lines {
		if l[0] == "Subject" {
			subject = l[1]
		}
	}
	if subject != "Sicherheitswarnung für Ihr Konto" {
		t.Errorf("subject %q", subject)
	}
	if len(lines) != 8 {
		t.Errorf("%d header lines, want 8 (folded lines joined)", len(lines))
	}
}

func TestOriginPlainHops(t *testing.T) {
	h := map[string][]string{
		"Received": {"by b.example with LMTP id 0", "from a.example by b.example with ESMTP id 1", "from c.example by a.example with ESMTPSA id 2"},
	}
	if o := MessageOrigin(h); o.Encrypted == nil || *o.Encrypted {
		t.Errorf("arrived without TLS: encrypted = %v, want false", o.Encrypted)
	}
	if o := MessageOrigin(map[string][]string{"Subject": {"x"}}); o.Encrypted != nil || o.SPF != "" {
		t.Errorf("no hops, no results: %+v", o)
	}
}
