package groove

import (
	"sort"
	"strings"

	"github.com/Noodle-face/drumbrain/internal/kit"
)

// Style is one groove from the library.
//
// Layers hold one or two bars of 4/4 (or PatBeats beats) per voice. Each
// character is one step; the number of steps per beat is the pattern length
// divided by PatBeats*Bars, so "x...x...x...x..." is quarter notes on a 16th
// grid and "x..x..x..x.." is quarter notes on a triplet grid.
//
//	X accent   x normal   o soft   g ghost   . or - rest   (spaces and | are ignored)
type Style struct {
	ID          string
	Name        string
	Family      string // metal, punk, rock, pop, funk, hiphop, electronic, reggae, latin, jazz, blues, country, world
	Description string // plain English, for people who don't drum
	Tempo       [2]int // typical tempo range in BPM
	Triplet     bool   // built on triplets (shuffle, swing, 6/8)
	Swing       float64
	PatBeats    int // beats per pattern bar (default 4)
	Bars        int // pattern length in bars (default 1)
	Layers      map[kit.Voice]string
	TimeVoice   kit.Voice // the cymbal/hi-hat lane that keeps time
	Accent      kit.Voice // cymbal for crashes (crash or china)
	FollowRiff  bool      // kick follows the riff by default when a riff is loaded
	DoubleBass  bool      // keep the feet going through fills
	FillType    string    // default fill
	Meter       string    // meter this style is written for, if not 4/4
	Tags        []string  // words that describe it; used for search and suggestions
}

var library = []Style{
	// ---------------- Metal ----------------
	{ID: "blast_traditional", Name: "Traditional blast beat", Family: "metal",
		Description: "The classic extreme-metal blast: kick and snare alternate as fast as possible while the cymbal plays along with the kick. A wall of speed used in death, black and grindcore.",
		Tempo:       [2]int{170, 260}, Layers: map[kit.Voice]string{
			kit.Kick:  "x.x.x.x.x.x.x.x.",
			kit.Snare: ".x.x.x.x.x.x.x.x",
			kit.Ride:  "X.x.x.x.X.x.x.x.",
		}, TimeVoice: kit.Ride, Accent: kit.Crash, DoubleBass: true, FillType: "toms",
		Tags: []string{"blast", "blast beat", "black metal", "death metal", "grindcore", "grind", "extreme", "fast", "tremolo"}},
	{ID: "blast_hammer", Name: "Hammer blast", Family: "metal",
		Description: "Kick, snare and cymbal all hit together on every 8th note. Sounds like a machine gun; very common in American death metal.",
		Tempo:       [2]int{180, 280}, Layers: map[kit.Voice]string{
			kit.Kick:  "x.x.x.x.x.x.x.x.",
			kit.Snare: "x.x.x.x.x.x.x.x.",
			kit.Ride:  "X.x.x.x.X.x.x.x.",
		}, TimeVoice: kit.Ride, Accent: kit.Crash, DoubleBass: true, FillType: "toms",
		Tags: []string{"hammer blast", "unison blast", "death metal", "blast", "extreme"}},
	{ID: "blast_bomb", Name: "Bomb blast", Family: "metal",
		Description: "Snare and cymbal on 8th notes over a nonstop double-bass kick. The heaviest-sounding blast; a death-metal staple.",
		Tempo:       [2]int{140, 240}, Layers: map[kit.Voice]string{
			kit.Kick:  "xxxxxxxxxxxxxxxx",
			kit.Snare: "X.x.x.x.X.x.x.x.",
			kit.Ride:  "X.x.x.x.X.x.x.x.",
		}, TimeVoice: kit.Ride, Accent: kit.Crash, DoubleBass: true, FillType: "toms",
		Tags: []string{"bomb blast", "blast", "double bass", "double kick", "death metal", "brutal"}},
	{ID: "blast_gravity", Name: "Gravity blast", Family: "metal",
		Description: "A snare roll at blast speed (played with one hand) over steady kicks. Extremely dense; used at the top end of tech-death.",
		Tempo:       [2]int{200, 300}, Layers: map[kit.Voice]string{
			kit.Kick:  "x.x.x.x.x.x.x.x.",
			kit.Snare: "xoxoxoxoxoxoxoxo",
			kit.Ride:  "x.x.x.x.x.x.x.x.",
		}, TimeVoice: kit.Ride, Accent: kit.Crash, DoubleBass: true, FillType: "toms",
		Tags: []string{"gravity blast", "hyper blast", "tech death", "blast"}},
	{ID: "skank", Name: "Skank / thrash beat", Family: "metal",
		Description: "Kick on the beat, snare in between, cymbal on everything: a sped-up polka. The thrash, crossover and hardcore-punk engine (often called the 'Slayer beat').",
		Tempo:       [2]int{150, 240}, Layers: map[kit.Voice]string{
			kit.Kick:  "x...x...x...x...",
			kit.Snare: "..x...x...x...x.",
			kit.Crash: "X.x.x.x.X.x.x.x.",
		}, TimeVoice: kit.Crash, Accent: kit.China, FillType: "snare",
		Tags: []string{"skank", "skank beat", "thrash", "thrash beat", "slayer beat", "polka", "crossover", "hardcore", "speed metal"}},
	{ID: "dbeat", Name: "D-beat", Family: "punk",
		Description: "The driving crust-punk beat named after Discharge: kick, snare, kick-kick, snare, with the cymbal on every 8th. Raw and relentless.",
		Tempo:       [2]int{150, 210}, Layers: map[kit.Voice]string{
			kit.Kick:  "x.....x.x.......",
			kit.Snare: "....X.......X...",
			kit.Crash: "X.x.x.x.X.x.x.x.",
		}, TimeVoice: kit.Crash, Accent: kit.China, FillType: "snare",
		Tags: []string{"d-beat", "dbeat", "crust", "crust punk", "motorhead", "discharge", "kang"}},
	{ID: "gallop", Name: "Double-bass gallop", Family: "metal",
		Description: "The kick plays 'da-da-dum' (an 8th and two 16ths) like a galloping horse under a steady backbeat. Classic heavy and power metal.",
		Tempo:       [2]int{110, 200}, Layers: map[kit.Voice]string{
			kit.Kick:  "x.xxx.xxx.xxx.xx",
			kit.Snare: "....X.......X...",
			kit.Ride:  "X...x...X...x...",
		}, TimeVoice: kit.Ride, Accent: kit.Crash, DoubleBass: true, FillType: "toms",
		Tags: []string{"gallop", "galloping", "iron maiden", "heavy metal", "power metal", "nwobhm"}},
	{ID: "double_bass", Name: "Double-bass groove", Family: "metal",
		Description: "Continuous 16th-note double kick with the snare on 2 and 4. Big, driving and heavy; power, melodic death and modern metal.",
		Tempo:       [2]int{90, 200}, Layers: map[kit.Voice]string{
			kit.Kick:  "xxxxxxxxxxxxxxxx",
			kit.Snare: "....X.......X...",
			kit.Ride:  "X.x.X.x.X.x.X.x.",
		}, TimeVoice: kit.Ride, Accent: kit.Crash, DoubleBass: true, FillType: "toms",
		Tags: []string{"double bass", "double kick", "power metal", "melodeath", "16ths", "driving"}},
	{ID: "double_bass_triplet", Name: "Triplet double bass", Family: "metal",
		Description: "Rolling triplet double-kick under a backbeat. Feels like a rumbling wave instead of a straight machine.",
		Tempo:       [2]int{80, 160}, Triplet: true, Layers: map[kit.Voice]string{
			kit.Kick:  "xxxxxxxxxxxx",
			kit.Snare: "...X.....X..",
			kit.Ride:  "X..x..X..x..",
		}, TimeVoice: kit.Ride, Accent: kit.Crash, DoubleBass: true, FillType: "triplet_toms",
		Tags: []string{"triplet", "triplets", "rolling", "double bass", "doom", "sludge"}},
	{ID: "double_bass_shuffle", Name: "Double-bass shuffle", Family: "metal",
		Description: "Triplets on the kick with the middle note left out, giving a bouncing gallop with swing. Think 80s hard-rock shred.",
		Tempo:       [2]int{130, 210}, Triplet: true, Layers: map[kit.Voice]string{
			kit.Kick:     "x.xx.xx.xx.x",
			kit.Snare:    "...X.....X..",
			kit.RideBell: "xx.xx.xx.xx.",
		}, TimeVoice: kit.RideBell, Accent: kit.Crash, DoubleBass: true, FillType: "triplet_toms",
		Tags: []string{"shuffle", "double bass shuffle", "hard rock", "shred", "van halen"}},
	{ID: "metal_groove", Name: "Heavy metal groove", Family: "metal",
		Description: "A pounding mid-tempo backbeat with extra kicks and the cymbal on 8ths. The default headbang groove for heavy riffs.",
		Tempo:       [2]int{90, 160}, Layers: map[kit.Voice]string{
			kit.Kick:  "x.....x.x.x.....",
			kit.Snare: "....X.......X...",
			kit.Ride:  "X.x.X.x.X.x.X.x.",
		}, TimeVoice: kit.Ride, Accent: kit.Crash, FillType: "toms",
		Tags: []string{"metal", "heavy", "headbang", "mid tempo", "thrash", "classic metal"}},
	{ID: "groove_metal", Name: "Groove metal", Family: "metal",
		Description: "Syncopated kicks that lock to the riff's chugs with a fat snare on 2 and 4. Big swagger; groove metal and nu-metal territory.",
		Tempo:       [2]int{85, 135}, Layers: map[kit.Voice]string{
			kit.Kick:  "x..x..x...x..x..",
			kit.Snare: "....X.......X...",
			kit.HiHat: "X.x.X.x.X.x.X.x.",
		}, TimeVoice: kit.HiHat, Accent: kit.China, FollowRiff: true, FillType: "toms",
		Tags: []string{"groove metal", "nu metal", "nu-metal", "pantera", "syncopated", "bounce"}},
	{ID: "breakdown", Name: "Breakdown", Family: "metal",
		Description: "Half-time crush: the kick hits with every guitar chug, the snare lands once a bar on beat 3, and a china cymbal marks the beats. The mosh part.",
		Tempo:       [2]int{60, 140}, Layers: map[kit.Voice]string{
			kit.Kick:  "x..x..x...x.x...",
			kit.Snare: "........X.......",
			kit.China: "X...x...X...x...",
		}, TimeVoice: kit.China, Accent: kit.China, FollowRiff: true, FillType: "crash_stop",
		Tags: []string{"breakdown", "mosh", "metalcore", "deathcore", "hardcore", "half time", "halftime", "chug", "heavy", "slam"}},
	{ID: "nu_metal", Name: "Nu-metal bounce", Family: "metal",
		Description: "A bouncy, hip-hop-flavoured metal groove: a syncopated kick that skips around the riff, a fat snare on 2 and 4 and steady 8th hi-hats. Made for jumping.",
		Tempo:       [2]int{80, 115}, Layers: map[kit.Voice]string{
			kit.Kick:  "x.x..x....xx.x..",
			kit.Snare: "....X.......X...",
			kit.HiHat: "x.x.x.x.x.x.x.o.",
		}, TimeVoice: kit.HiHat, Accent: kit.Crash, FollowRiff: true, FillType: "toms",
		Tags: []string{"nu metal", "nu-metal", "bounce", "jump", "korn", "limp", "rap metal"}},
	{ID: "industrial", Name: "Industrial stomp", Family: "metal",
		Description: "A machine-like march: kick on every beat, a hard snare on 2 and 4 and busy, even 16th hi-hats. Cold, mechanical and heavy.",
		Tempo:       [2]int{100, 140}, Layers: map[kit.Voice]string{
			kit.Kick:  "x...x...x...x...",
			kit.Snare: "....X.......X...",
			kit.HiHat: "xoxoxoxoxoxoxoxo",
		}, TimeVoice: kit.HiHat, Accent: kit.Crash, FillType: "snare",
		Tags: []string{"industrial", "industrial metal", "rammstein", "ministry", "nin", "march", "stomp", "mechanical"}},
	{ID: "hardcore_two_step", Name: "Hardcore two-step", Family: "metal",
		Description: "The fast hardcore pit beat: kick on 1 and 3, snare on 2 and 4, with a crash or open hat bashing every beat. Simple, driving and loud.",
		Tempo:       [2]int{140, 200}, Layers: map[kit.Voice]string{
			kit.Kick:  "x.......x.......",
			kit.Snare: "....X.......X...",
			kit.Crash: "X...x...x...x...",
		}, TimeVoice: kit.Crash, Accent: kit.China, FillType: "snare",
		Tags: []string{"two step", "two-step", "2 step", "hardcore punk", "beatdown", "pit", "crossover"}},
	{ID: "halftime_double_bass", Name: "Half-time over double bass", Family: "metal",
		Description: "A slow, huge half-time snare on beat 3 over nonstop 16th double bass, with a china or crash on the beats. Epic and crushing at the same time.",
		Tempo:       [2]int{70, 130}, DoubleBass: true, Layers: map[kit.Voice]string{
			kit.Kick:  "xxxxxxxxxxxxxxxx",
			kit.Snare: "........X.......",
			kit.China: "X...x...X...x...",
		}, TimeVoice: kit.China, Accent: kit.Crash, FillType: "double_bass_toms",
		Tags: []string{"post metal", "melodic deathcore", "half time double bass", "epic", "atmospheric", "crushing"}},
	{ID: "prog_seven", Name: "Prog groove in 7/4", Family: "metal", Meter: "7/4", PatBeats: 7,
		Description: "An odd-time prog groove in seven, counted 4 + 3: the kick weaves around the riff, the snare lands on beats 3 and 6, and the ride bell counts the beats.",
		Tempo:       [2]int{90, 150}, Layers: map[kit.Voice]string{
			kit.Kick:     "x..x..x.x..x..x.x...x.x.....",
			kit.Snare:    "........X...........X.......",
			kit.RideBell: "X...x...x...x...X...x...x...",
		}, TimeVoice: kit.RideBell, Accent: kit.China, FollowRiff: true, FillType: "linear",
		Tags: []string{"7/4", "seven", "odd time", "odd meter", "progressive", "prog metal", "math metal", "tool"}},
	{ID: "djent", Name: "Djent / prog groove", Family: "metal",
		Description: "The kick mirrors the riff's stop-start chugs while the snare holds a steady half-time on beat 3 and the ride bell counts quarters. Modern prog-metal feel.",
		Tempo:       [2]int{90, 150}, Layers: map[kit.Voice]string{
			kit.Kick:     "x.xx..x..x.x..x.",
			kit.Snare:    "........X.......",
			kit.RideBell: "X...x...X...x...",
		}, TimeVoice: kit.RideBell, Accent: kit.China, FollowRiff: true, FillType: "kick_snare",
		Tags: []string{"djent", "prog", "progressive", "meshuggah", "polyrhythm", "syncopated", "modern metal"}},
	{ID: "doom", Name: "Doom / sludge crawl", Family: "metal",
		Description: "Slow, huge and sparse: a few heavy kicks, a big snare on beat 3 and washy cymbals. Leaves room for long ringing chords.",
		Tempo:       [2]int{50, 90}, Layers: map[kit.Voice]string{
			kit.Kick:  "x.........x.....",
			kit.Snare: "........X.......",
			kit.Ride:  "X...x...X...x...",
		}, TimeVoice: kit.Ride, Accent: kit.Crash, FillType: "toms",
		Tags: []string{"doom", "sludge", "stoner", "slow", "crushing", "funeral"}},
	{ID: "tribal", Name: "Tribal tom groove", Family: "metal",
		Description: "Toms carry the rhythm instead of cymbals, with the kick on every beat. Primal and pounding; great for intros and builds.",
		Tempo:       [2]int{80, 150}, Layers: map[kit.Voice]string{
			kit.Kick:     "x...x...x...x...",
			kit.TomFloor: "X.xxX.xxX.xxX.x.",
			kit.TomLow:   "..............x.",
			kit.Snare:    "............X...",
		}, TimeVoice: kit.TomFloor, Accent: kit.Crash, FillType: "toms",
		Tags: []string{"tribal", "toms", "tom groove", "primal", "build", "intro", "floor tom"}},

	// ---------------- Punk / hardcore ----------------
	{ID: "punk", Name: "Punk beat", Family: "punk",
		Description: "Kick, snare, kick-kick, snare with crashing 8ths. Fast, simple and loud; pop-punk and skate-punk.",
		Tempo:       [2]int{150, 210}, Layers: map[kit.Voice]string{
			kit.Kick:      "x.......x.x.....",
			kit.Snare:     "....X.......X...",
			kit.OpenHiHat: "X.x.x.x.X.x.x.x.",
		}, TimeVoice: kit.OpenHiHat, Accent: kit.Crash, FillType: "snare",
		Tags: []string{"punk", "pop punk", "skate punk", "fast", "ramones", "blink"}},
	{ID: "polka", Name: "Punk polka", Family: "punk",
		Description: "Kick on every beat and snare on every 'and': the bouncy 'oom-pah' that skate punk and ska-punk run on.",
		Tempo:       [2]int{160, 240}, Layers: map[kit.Voice]string{
			kit.Kick:  "x...x...x...x...",
			kit.Snare: "..X...X...X...X.",
			kit.HiHat: "x.x.x.x.x.x.x.x.",
		}, TimeVoice: kit.HiHat, Accent: kit.Crash, FillType: "snare",
		Tags: []string{"polka", "oom pah", "skate punk", "ska punk", "bounce", "two step"}},

	// ---------------- Rock / pop ----------------
	{ID: "rock", Name: "Rock beat", Family: "rock",
		Description: "The basic backbeat behind most rock and pop: kick on 1 and 3, snare on 2 and 4, hi-hat counting 8ths.",
		Tempo:       [2]int{80, 160}, Bars: 2, Layers: map[kit.Voice]string{
			kit.Kick:  "x.......x.......x.......x.x.....",
			kit.Snare: "....X.......X.......X.......X...",
			kit.HiHat: "X.x.X.x.X.x.X.x.X.x.X.x.X.x.X.x.",
		}, TimeVoice: kit.HiHat, Accent: kit.Crash, FillType: "toms",
		Tags: []string{"rock", "backbeat", "basic", "pop rock", "alt rock", "indie", "straight"}},
	{ID: "hard_rock", Name: "Hard rock", Family: "rock",
		Description: "A heavier rock backbeat with a pushed kick and the ride (or a washy hat) on 8ths. Big and confident.",
		Tempo:       [2]int{90, 150}, Layers: map[kit.Voice]string{
			kit.Kick:  "x.....x.x.......",
			kit.Snare: "....X.......X...",
			kit.Ride:  "X.x.X.x.X.x.X.x.",
		}, TimeVoice: kit.Ride, Accent: kit.Crash, FillType: "toms",
		Tags: []string{"hard rock", "heavy rock", "arena", "classic rock", "stoner rock", "grunge"}},
	{ID: "halftime", Name: "Half-time groove", Family: "rock",
		Description: "The snare moves to beat 3 so everything feels twice as slow and heavy, even though the tempo hasn't changed.",
		Tempo:       [2]int{60, 160}, Layers: map[kit.Voice]string{
			kit.Kick:  "x.........x.....",
			kit.Snare: "........X.......",
			kit.HiHat: "X.x.x.x.X.x.x.x.",
		}, TimeVoice: kit.HiHat, Accent: kit.Crash, FillType: "toms",
		Tags: []string{"half time", "halftime", "half-time", "slow feel", "heavy", "dubstep", "post rock"}},
	{ID: "ballad", Name: "Ballad", Family: "pop",
		Description: "A gentle, sparse backbeat for slow songs: soft hi-hat, light kick, snare on 2 and 4.",
		Tempo:       [2]int{55, 90}, Layers: map[kit.Voice]string{
			kit.Kick:  "x.........x.....",
			kit.Snare: "....x.......x...",
			kit.HiHat: "x.o.x.o.x.o.x.o.",
		}, TimeVoice: kit.HiHat, Accent: kit.Crash, FillType: "toms",
		Tags: []string{"ballad", "slow", "soft", "power ballad", "gentle", "emotional"}},
	{ID: "motown", Name: "Motown / soul", Family: "pop",
		Description: "The snare (often with tambourine) on all four beats with a bouncing kick. Upbeat 60s soul and modern retro pop.",
		Tempo:       [2]int{100, 150}, Layers: map[kit.Voice]string{
			kit.Kick:       "x.......x.x.....",
			kit.Snare:      "x...X...x...X...",
			kit.Tambourine: "x...x...x...x...",
			kit.HiHat:      "x.x.x.x.x.x.x.x.",
		}, TimeVoice: kit.HiHat, Accent: kit.Crash, FillType: "snare",
		Tags: []string{"motown", "soul", "60s", "retro", "northern soul", "four on the floor snare"}},
	{ID: "four_on_floor", Name: "Four on the floor", Family: "electronic",
		Description: "A kick on every beat, snare or clap on 2 and 4, and open hi-hats on the 'and's. Disco, dance-rock, industrial and lots of pop.",
		Tempo:       [2]int{110, 135}, Layers: map[kit.Voice]string{
			kit.Kick:      "x...x...x...x...",
			kit.Snare:     "....X.......X...",
			kit.HiHat:     "x...x...x...x...",
			kit.OpenHiHat: "..x...x...x...x.",
		}, TimeVoice: kit.HiHat, Accent: kit.Crash, FillType: "snare",
		Tags: []string{"four on the floor", "disco", "dance", "dance rock", "industrial", "pop", "club"}},
	{ID: "house", Name: "House", Family: "electronic",
		Description: "Steady kick on every beat, clap on 2 and 4 and the signature open hi-hat between kicks. Built to loop.",
		Tempo:       [2]int{118, 130}, Layers: map[kit.Voice]string{
			kit.Kick:      "x...x...x...x...",
			kit.Clap:      "....X.......X...",
			kit.OpenHiHat: "..x...x...x...x.",
			kit.HiHat:     ".o.o.o.o.o.o.o.o",
		}, TimeVoice: kit.OpenHiHat, Accent: kit.Crash, FillType: "snare",
		Tags: []string{"house", "techno", "edm", "club", "deep house"}},
	{ID: "train_beat", Name: "Country train beat", Family: "country",
		Description: "A snare 'chugga-chugga' of soft notes with accents on every 'and', over a steady kick. Sounds like a train rolling down the tracks.",
		Tempo:       [2]int{100, 190}, Layers: map[kit.Voice]string{
			kit.Kick:  "x...o...x...o...",
			kit.Snare: "ggXgggXgggXgggXg",
		}, TimeVoice: kit.Snare, Accent: kit.Crash, FillType: "snare",
		Tags: []string{"train beat", "country", "bluegrass", "rockabilly", "johnny cash", "train"}},
	{ID: "waltz", Name: "Waltz (3/4)", Family: "pop", Meter: "3/4", PatBeats: 3,
		Description: "Three beats to the bar: kick on 1, snare on 2 and 3. Country waltzes, folk and ballads in 3/4.",
		Tempo:       [2]int{80, 180}, Layers: map[kit.Voice]string{
			kit.Kick:  "x...........",
			kit.Snare: "....x...x...",
			kit.HiHat: "X.x.x.x.x.x.",
		}, TimeVoice: kit.HiHat, Accent: kit.Crash, FillType: "toms",
		Tags: []string{"waltz", "3/4", "three four", "folk", "country waltz"}},
	{ID: "post_punk", Name: "Post-punk tom beat", Family: "rock",
		Description: "A driving, dark beat where the floor tom pounds 8th notes instead of a cymbal, with the snare on 2 and 4. Post-punk, goth and darkwave.",
		Tempo:       [2]int{120, 170}, Layers: map[kit.Voice]string{
			kit.Kick:     "x.......x.x.....",
			kit.Snare:    "....X.......X...",
			kit.TomFloor: "x.x.x.x.x.x.x.x.",
		}, TimeVoice: kit.TomFloor, Accent: kit.Crash, FillType: "toms",
		Tags: []string{"post punk", "post-punk", "tom beat", "goth", "gothic rock", "darkwave", "new wave", "tribal rock"}},
	{ID: "six_eight", Name: "6/8 groove", Family: "rock", Meter: "6/8", PatBeats: 3,
		Description: "A rolling feel in six: kick on 1, snare on 4, hi-hat on every 8th. Blues ballads, power ballads and doom in 6/8 or 12/8.",
		Tempo:       [2]int{40, 90}, Layers: map[kit.Voice]string{
			kit.Kick:  "x.....",
			kit.Snare: "...X..",
			kit.HiHat: "Xxx" + "Xxx",
		}, TimeVoice: kit.HiHat, Accent: kit.Crash, FillType: "triplet_toms",
		Tags: []string{"6/8", "12/8", "six eight", "compound", "blues ballad", "slow blues"}},

	// ---------------- Blues / shuffle / jazz ----------------
	{ID: "shuffle", Name: "Shuffle", Family: "blues",
		Description: "The swinging 'long-short' blues feel: hi-hat on a skipping triplet, kick on 1 and 3, snare on 2 and 4.",
		Tempo:       [2]int{80, 150}, Triplet: true, Layers: map[kit.Voice]string{
			kit.Kick:  "x.....x.....",
			kit.Snare: "...X.....X..",
			kit.HiHat: "X.xx.xX.xx.x",
		}, TimeVoice: kit.HiHat, Accent: kit.Crash, FillType: "triplet_toms",
		Tags: []string{"shuffle", "blues", "swing", "texas", "boogie", "swung"}},
	{ID: "halftime_shuffle", Name: "Half-time shuffle", Family: "funk",
		Description: "A laid-back shuffle with the snare on beat 3 and soft ghost notes filling the triplets (the famous 'Purdie shuffle' family).",
		Tempo:       [2]int{70, 110}, Triplet: true, Bars: 2, Layers: map[kit.Voice]string{
			kit.Kick:  "x....x..x...x....x...x..",
			kit.Snare: "......X...........X.....",
			kit.Ghost: ".g..g.....g..g..g.....g.",
			kit.HiHat: "x.xx.xx.xx.xx.xx.xx.xx.x",
		}, TimeVoice: kit.HiHat, Accent: kit.Crash, FillType: "triplet_toms",
		Tags: []string{"purdie", "half time shuffle", "halftime shuffle", "rosanna", "ghost notes", "funk shuffle"}},
	{ID: "jazz_swing", Name: "Jazz swing", Family: "jazz",
		Description: "The 'spang-a-lang' ride pattern with the hi-hat foot on 2 and 4 and a barely-there kick on every beat. Straight-ahead jazz.",
		Tempo:       [2]int{90, 260}, Triplet: true, Layers: map[kit.Voice]string{
			kit.Ride:       "X..x.xX..x.x",
			kit.PedalHiHat: "...x.....x..",
			kit.Kick:       "g..g..g..g..",
		}, TimeVoice: kit.Ride, Accent: kit.Crash, FillType: "snare",
		Tags: []string{"jazz", "swing", "bebop", "big band", "spang a lang", "ride"}},

	// ---------------- Funk / hip-hop ----------------
	{ID: "funk", Name: "Funk", Family: "funk",
		Description: "Syncopated kick, a cracking backbeat and quiet ghost notes on the snare under busy 16th hi-hats. Tight and danceable.",
		Tempo:       [2]int{85, 120}, Layers: map[kit.Voice]string{
			kit.Kick:  "x.x....x..x.....",
			kit.Snare: "....X.......X...",
			kit.Ghost: ".......g.g....g.",
			kit.HiHat: "XoxoXoxoXoxoXoxo",
		}, TimeVoice: kit.HiHat, Accent: kit.Crash, FillType: "snare",
		Tags: []string{"funk", "ghost notes", "groovy", "james brown", "16ths", "syncopated", "rnb"}},
	{ID: "boom_bap", Name: "Boom bap", Family: "hiphop",
		Description: "Classic 90s hip-hop: a fat kick that skips around beat 3, a hard snare on 2 and 4 and lightly swung hi-hats.",
		Tempo:       [2]int{80, 98}, Swing: 58, Layers: map[kit.Voice]string{
			kit.Kick:  "x......x..x.....",
			kit.Snare: "....X.......X...",
			kit.HiHat: "x.o.x.o.x.o.x.o.",
		}, TimeVoice: kit.HiHat, Accent: kit.Crash, FillType: "snare",
		Tags: []string{"boom bap", "hip hop", "hiphop", "rap", "90s", "lofi", "lo-fi", "golden age"}},
	{ID: "trap", Name: "Trap", Family: "hiphop",
		Description: "Half-time kick and snare (snare on beat 3) under fast hi-hats with stuttering rolls. Modern hip-hop and its metal crossovers.",
		Tempo:       [2]int{130, 170}, Layers: map[kit.Voice]string{
			kit.Kick:  "x.....x...x.....",
			kit.Snare: "........X.......",
			kit.HiHat: "x.x.x.x.x.x.x.x.x.x.x.x.xxxxxxxx",
		}, TimeVoice: kit.HiHat, Accent: kit.Crash, FillType: "snare",
		Tags: []string{"trap", "808", "hi hat rolls", "drill", "modern hip hop", "trap metal"}},

	// ---------------- Electronic ----------------
	{ID: "dnb", Name: "Drum and bass two-step", Family: "electronic",
		Description: "Very fast (around 174 BPM) with the kick on 1 and just after 3, snare on 2 and 4: the rolling 'two-step' of drum and bass.",
		Tempo:       [2]int{160, 180}, Layers: map[kit.Voice]string{
			kit.Kick:  "x.........x.....",
			kit.Snare: "....X.......X...",
			kit.Ghost: ".......g......g.",
			kit.HiHat: "x.x.x.x.x.x.x.x.",
		}, TimeVoice: kit.HiHat, Accent: kit.Crash, FillType: "snare",
		Tags: []string{"drum and bass", "dnb", "d&b", "jungle", "two step", "breakbeat", "liquid"}},

	// ---------------- Reggae / Latin ----------------
	{ID: "one_drop", Name: "Reggae one drop", Family: "reggae",
		Description: "Beat 1 is left empty; the kick and a cross-stick land together on beat 3. Relaxed roots reggae.",
		Tempo:       [2]int{60, 90}, Swing: 60, Layers: map[kit.Voice]string{
			kit.Kick:      "........x.......",
			kit.SideStick: "........X.......",
			kit.HiHat:     "x.x.x.x.x.x.x.x.",
		}, TimeVoice: kit.HiHat, Accent: kit.Crash, FillType: "snare",
		Tags: []string{"reggae", "one drop", "roots", "dub", "bob marley"}},
	{ID: "rockers", Name: "Reggae rockers", Family: "reggae",
		Description: "Like the one drop but the kick also plays on beat 1, giving more push.",
		Tempo:       [2]int{60, 95}, Swing: 58, Layers: map[kit.Voice]string{
			kit.Kick:      "x.......x.......",
			kit.SideStick: "........X.......",
			kit.HiHat:     "x.x.x.x.x.x.x.x.",
		}, TimeVoice: kit.HiHat, Accent: kit.Crash, FillType: "snare",
		Tags: []string{"rockers", "reggae", "sly and robbie"}},
	{ID: "steppers", Name: "Reggae steppers", Family: "reggae",
		Description: "Kick on all four beats with the cross-stick on 3: a marching, driving reggae and dub feel.",
		Tempo:       [2]int{65, 95}, Layers: map[kit.Voice]string{
			kit.Kick:      "x...x...x...x...",
			kit.SideStick: "........X.......",
			kit.HiHat:     "x.x.x.x.x.x.x.x.",
		}, TimeVoice: kit.HiHat, Accent: kit.Crash, FillType: "snare",
		Tags: []string{"steppers", "reggae", "dub", "marching"}},
	{ID: "ska", Name: "Ska", Family: "reggae",
		Description: "Upbeat and bouncy: open hi-hats on the off-beats answering the guitar's upstrokes, snare on 2 and 4.",
		Tempo:       [2]int{140, 200}, Layers: map[kit.Voice]string{
			kit.Kick:      "x.......x.......",
			kit.Snare:     "....X.......X...",
			kit.OpenHiHat: "..x...x...x...x.",
		}, TimeVoice: kit.OpenHiHat, Accent: kit.Crash, FillType: "snare",
		Tags: []string{"ska", "two tone", "offbeat", "upstroke", "ska punk"}},
	{ID: "dembow", Name: "Reggaeton / dembow", Family: "latin",
		Description: "Kick on every beat with the snare answering in a 3+3+2 pattern ('boom-ch-boom-chick'). The beat of reggaeton.",
		Tempo:       [2]int{88, 102}, Layers: map[kit.Voice]string{
			kit.Kick:  "x...x...x...x...",
			kit.Snare: "...x..x....x..x.",
			kit.HiHat: "x.x.x.x.x.x.x.x.",
		}, TimeVoice: kit.HiHat, Accent: kit.Crash, FillType: "snare",
		Tags: []string{"reggaeton", "dembow", "latin pop", "tresillo", "dancehall"}},
	{ID: "bossa_nova", Name: "Bossa nova", Family: "latin",
		Description: "Soft and swaying: a 'heartbeat' kick, the bossa clave on cross-stick across two bars and gentle 8th notes on the hi-hat.",
		Tempo:       [2]int{100, 150}, Bars: 2, Layers: map[kit.Voice]string{
			kit.Kick:      "x..ox..ox..ox..ox..ox..ox..ox..o",
			kit.SideStick: "x.....x.....x.......x.....x.....",
			kit.HiHat:     "x.o.x.o.x.o.x.o.x.o.x.o.x.o.x.o.",
		}, TimeVoice: kit.HiHat, Accent: kit.Crash, FillType: "snare",
		Tags: []string{"bossa nova", "bossa", "brazilian", "latin jazz", "samba", "clave"}},
}

var byID = map[string]*Style{}

func init() {
	for i := range library {
		s := &library[i]
		if s.PatBeats == 0 {
			s.PatBeats = 4
		}
		if s.Bars == 0 {
			s.Bars = 1
		}
		if s.Swing == 0 {
			s.Swing = 50
		}
		byID[s.ID] = s
	}
}

// Styles returns the whole library, sorted by family then name.
func Styles() []Style {
	out := append([]Style(nil), library...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Family != out[j].Family {
			return out[i].Family < out[j].Family
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// Lookup finds a style by id (case-insensitive, spaces or dashes allowed).
func Lookup(id string) (*Style, bool) {
	k := strings.ToLower(strings.TrimSpace(id))
	k = strings.NewReplacer(" ", "_", "-", "_").Replace(k)
	s, ok := byID[k]
	return s, ok
}

// Match finds the style whose id, name or tags best match free text.
// It returns nil when nothing matches.
// featureTags describe something any groove can have (and that the settings
// can add), so they only count a little towards picking a groove.
var featureTags = map[string]bool{
	"ghost notes": true, "double bass": true, "double kick": true, "16ths": true, "heavy": true,
	"groovy": true, "driving": true, "chug": true, "rolling": true, "syncopated": true, "slow feel": true,
}

func Match(text string) *Style {
	t := " " + strings.ReplaceAll(strings.ToLower(text), "-", " ") + " "
	var best *Style
	bestScore := 0
	for i := range library {
		s := &library[i]
		score := 0
		if id := strings.ReplaceAll(s.ID, "_", " "); strings.Contains(t, id) {
			if featureTags[id] {
				score++
			} else {
				score += 3
			}
		}
		if strings.Contains(t, strings.ReplaceAll(strings.ToLower(s.Name), "-", " ")) {
			score += 6
		}
		for _, tag := range s.Tags {
			if strings.Contains(t, " "+tag+" ") || strings.Contains(t, " "+tag+"s ") {
				if featureTags[tag] {
					score++ // "add ghost notes" must not switch the groove by itself
				} else {
					score += 2*len(strings.Fields(tag)) + 1 // longer phrases are more specific
				}
			}
		}
		if score < 3 {
			continue
		}
		if score > bestScore {
			best, bestScore = s, score
		}
	}
	return best
}
