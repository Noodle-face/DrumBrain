package groove

import (
	"testing"

	"github.com/Noodle-face/drumbrain/internal/kit"
	"github.com/Noodle-face/drumbrain/internal/spec"
)

// By default a part crashes on beat 1 of every 4-bar phrase, not just once.
func TestPhraseCrashes(t *testing.T) {
	sp := spec.Default()
	sp.Sections[0].Bars = 16
	res, err := Generate(sp, nil)
	if err != nil {
		t.Fatal(err)
	}
	crashBars := map[int]bool{}
	for _, h := range res.Hits {
		d := h.Tick - h.Bar*res.BarTicks // humanize may nudge a hit slightly early
		if (h.Voice == kit.Crash || h.Voice == kit.Crash2) && d > -PPQ/8 && d < PPQ/8 {
			crashBars[h.Bar] = true
		}
	}
	for _, b := range []int{0, 4, 8, 12} {
		if !crashBars[b] {
			t.Errorf("no crash at the start of bar %d (crashes in bars %v)", b+1, crashBars)
		}
	}
	if crashBars[2] {
		t.Error("unexpected crash in bar 3")
	}
}

// One crash cymbal unless two are asked for; then they alternate.
func TestTwoCrashes(t *testing.T) {
	count := func(two bool) (c1, c2 int) {
		sp := spec.Default()
		sp.TwoCrashes = two
		sp.Sections[0].Bars = 16
		res, err := Generate(sp, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, h := range res.Hits {
			switch h.Voice {
			case kit.Crash:
				c1++
			case kit.Crash2:
				c2++
			}
		}
		return
	}
	if c1, c2 := count(false); c1 < 4 || c2 != 0 {
		t.Errorf("one crash: crash %d, crash2 %d", c1, c2)
	}
	if c1, c2 := count(true); c1 == 0 || c2 == 0 {
		t.Errorf("two crashes: crash %d, crash2 %d", c1, c2)
	}
}

// The Crashes switch off removes phrase crashes; fills are off by default.
func TestNoCrashesAndFillsOffByDefault(t *testing.T) {
	cymbalHits := func(sp spec.Spec) (crashes, toms int) {
		res, err := Generate(sp, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, h := range res.Hits {
			switch h.Voice {
			case kit.Crash, kit.Crash2, kit.China, kit.Splash:
				crashes++
			case kit.TomHi, kit.TomMid, kit.TomLow, kit.TomFloor:
				toms++
			}
		}
		return
	}
	sp := spec.Default()
	sp.Sections[0].Bars = 8
	if sp.Sections[0].Fill.End || sp.Sections[0].Fill.Every != 0 {
		t.Fatalf("fills should be off by default: %+v", sp.Sections[0].Fill)
	}
	crashes, toms := cymbalHits(sp)
	if crashes == 0 {
		t.Error("crashes should be on by default")
	}
	if toms != 0 {
		t.Errorf("no fill asked for, but %d tom hits", toms)
	}
	sp.Sections[0].NoCrashes = true
	sp.Sections[0].Fill = spec.Fill{Every: 4, Type: "toms"} // the crash after a fill must go too
	if crashes, toms = cymbalHits(sp); crashes != 0 || toms == 0 {
		t.Errorf("no_crashes with fills: %d crashes, %d tom hits", crashes, toms)
	}
}
