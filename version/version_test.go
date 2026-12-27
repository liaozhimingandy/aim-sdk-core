package version

import (
	"strings"
	"testing"
)

// The embedded file and the Base constant must describe the same release;
// otherwise one product would ship a version the others do not share.
func TestEmbeddedMatchesBase(t *testing.T) {
	if got := strings.TrimPrefix(strings.TrimSpace(embedded), "v"); got != Base {
		t.Fatalf("version/version = %q, want %q", got, Base)
	}
	if Version != "v"+Base {
		t.Fatalf("Version = %q, want %q", Version, "v"+Base)
	}
	if String() != Base {
		t.Fatalf("String() = %q, want %q", String(), Base)
	}
}
