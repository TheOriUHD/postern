package sanitize

import "testing"

func TestStripTrackingParams(t *testing.T) {
	cases := []struct{ in, want string }{
		{"https://a.com/x?utm_source=n&id=5&fbclid=abc#top", "https://a.com/x?id=5#top"},
		{"https://a.com/x?UTM_Medium=e", "https://a.com/x"},
		{"https://a.com/x?b=2&a=1", "https://a.com/x?b=2&a=1"},
		{"https://a.com/x?q=a%20b&_hsenc=p2&mc_eid=1", "https://a.com/x?q=a%20b"},
		{"mailto:a@b.c?utm_source=x", "mailto:a@b.c?utm_source=x"},
		{"https://a.com/#utm_source=x", "https://a.com/#utm_source=x"},
	}
	for _, c := range cases {
		if got, _ := StripTrackingParams(c.in); got != c.want {
			t.Errorf("%s: got %s want %s", c.in, got, c.want)
		}
	}
}

func TestNamedTrackersAndCleanedLinks(t *testing.T) {
	in := `<p><a href="https://shop.example/sale?utm_campaign=x&id=1">Sale</a>
<img src="https://example.list-manage.com/track/open.php?u=1" width="1" height="1">
<img src="https://o.klaviyo.com/o/abc.gif" width="1" height="1">
<img src="https://cdn.example/p.gif" width="1" height="1"></p>`
	res := HTML(in, Options{StripLinkTracking: true})
	if res.TrackersBlocked != 3 {
		t.Fatalf("trackers = %d", res.TrackersBlocked)
	}
	if len(res.Trackers) != 2 || res.Trackers[0] != "Mailchimp" || res.Trackers[1] != "Klaviyo" {
		t.Fatalf("names = %v", res.Trackers)
	}
	if res.LinksCleaned != 1 || len(res.Links) != 1 || res.Links[0].Href != "https://shop.example/sale?id=1" {
		t.Fatalf("links = %d %v", res.LinksCleaned, res.Links)
	}
	if off := HTML(in, Options{}); off.LinksCleaned != 0 || off.Links[0].Href != "https://shop.example/sale?utm_campaign=x&id=1" {
		t.Fatalf("stripped while off: %v", off.Links)
	}
}
