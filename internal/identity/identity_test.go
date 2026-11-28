package identity

import "testing"

func TestShort(t *testing.T) {
	id := &Identity{Fingerprint: "938314736188c99c9e8416763765c9a216c8415ac5191ca504fb3e31066e4661"}
	if got, want := id.Short(), "9383 1473 6188 C99C 9E84"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
