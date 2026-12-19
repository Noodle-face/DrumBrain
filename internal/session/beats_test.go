package session

import "testing"

func TestBeatPatterns(t *testing.T) {
	got := beatPatterns("kick on 1 and the and of 2, snare on 3", "4/4")
	if got["kick"] != "x.....x........." || got["snare"] != "........x......." {
		t.Fatalf("%v", got)
	}
	got = beatPatterns("hats on every 8th and snare on 2 and 4", "4/4")
	if got["hihat"] != "x.x.x.x.x.x.x.x." || got["snare"] != "....x.......x..." {
		t.Fatalf("%v", got)
	}
	got = beatPatterns("kick on 1, the e of 2 and the a of 3", "3/4")
	if got["kick"] != "x....x.....x" {
		t.Fatalf("%v", got)
	}
	if beatPatterns("make it heavier with double bass", "4/4") != nil {
		t.Fatal("no counts, no patterns")
	}
	if beatPatterns("snare on 2 and 4", "7/8") != nil {
		t.Fatal("8th-note meters are not handled")
	}
}
