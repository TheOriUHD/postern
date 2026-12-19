package mail

import (
	"strings"
	"testing"
)

func TestCleanSignatureKeepsSignaturePictures(t *testing.T) {
	got := cleanSignature(`<p><b>Alice</b></p><img src="/api/v1/uploads/upl_01jabc" width="300" height="80" alt="Handwritten signature"><img src="/api/v1/attachments/att_1"><img src="/api/v1/uploads/upl_x/../../admin">`)
	if !strings.Contains(got, `<img src="/api/v1/uploads/upl_01jabc" width="300" height="80" alt="Handwritten signature"`) {
		t.Errorf("signature picture dropped: %s", got)
	}
	if strings.Contains(got, "att_1") || strings.Contains(got, "admin") {
		t.Errorf("other Hub URLs kept: %s", got)
	}
}
