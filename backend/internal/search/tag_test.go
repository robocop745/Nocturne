package search

import "testing"

func TestMatchesTag(t *testing.T) {
	for _, q := range []string{"Ball Gag", "BALL-GAG", "ball_gag", "ballg", "ballgags", "gag"} {
		if !MatchesTag("Ball Gag", q) {
			t.Error(q)
		}
	}
	for _, q := range []string{"-", "_", "ballgagss", "balls"} {
		if MatchesTag("Ball Gag", q) {
			t.Error(q)
		}
	}
}
