package groove

import (
	"strings"
	"testing"
)

func TestClosestStyle(t *testing.T) {
	if got := Closest("blast_blast"); !strings.HasPrefix(got, "blast_") {
		t.Errorf("blast_blast -> %s, want a blast beat", got)
	}
	if got := Closest("deathcore_breakdown"); got != "breakdown" {
		t.Errorf("deathcore_breakdown -> %s", got)
	}
	if got := Closest("gallop"); got != "gallop" {
		t.Errorf("an existing id must stay: %s", got)
	}
	if got := Closest("zzz"); got != "rock" {
		t.Errorf("nonsense -> %s, want rock", got)
	}
}
