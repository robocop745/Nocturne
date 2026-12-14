package auth

import "testing"

func TestPassword(t *testing.T) {
	a := Hash("correct")
	if a == Hash("correct") || !Verify(a, "correct") || Verify(a, "wrong") || Verify(a[:20], "correct") {
		t.Fatal("Argon2id verification or salt invalid")
	}
}
