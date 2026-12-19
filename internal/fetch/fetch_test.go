package fetch

import "testing"

func TestFindURLAndTimes(t *testing.T) {
	text := "use https://www.youtube.com/watch?v=abc123&t=5s, the part from 1:32 to 1:50."
	if got := FindURL(text); got != "https://www.youtube.com/watch?v=abc123&t=5s" {
		t.Fatalf("url %q", got)
	}
	from, to, ok := FindTimes(text)
	if !ok || from != "1:32" || to != "1:50" {
		t.Fatalf("times %q %q %v", from, to, ok)
	}
	if _, _, ok := FindTimes("blast beat at 220"); ok {
		t.Fatal("found times in a plain request")
	}
	if FindURL("make it heavier") != "" {
		t.Fatal("found a link in a plain request")
	}
}

func TestTarget(t *testing.T) {
	if Target(" https://youtu.be/x ") != "https://youtu.be/x" {
		t.Fatal("links must be used as they are")
	}
	if Target("Hypocrisy - Roswell 47") != "ytsearch1:Hypocrisy - Roswell 47" {
		t.Fatal("song names become a search")
	}
}
