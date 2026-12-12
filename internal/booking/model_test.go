package booking

import (
	"crypto/sha256"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestCanonicalSeats(t *testing.T) {
	original := []string{"E11", "A1", "E10"}
	got, err := CanonicalSeats(original)
	if err != nil || !reflect.DeepEqual(got, []string{"A1", "E10", "E11"}) {
		t.Fatalf("CanonicalSeats = %v, %v", got, err)
	}
	if original[0] != "E11" {
		t.Fatal("input slice was mutated")
	}
	for _, invalid := range [][]string{nil, {"A0"}, {"A1", "A1"}, {"b2"}, {"A1", "A2", "A3", "A4", "A5", "A6", "A7"}} {
		if _, err := CanonicalSeats(invalid); !errors.Is(err, ErrInvalid) {
			t.Errorf("expected invalid selection for %v, got %v", invalid, err)
		}
	}
}

func TestTokenHash(t *testing.T) {
	token := strings.Repeat("ab", 32)
	got, err := TokenHash(token)
	want := sha256.Sum256([]byte(strings.Repeat("\xab", 32)))
	if err != nil || got != want {
		t.Fatalf("TokenHash = %x, %v", got, err)
	}
	for _, invalid := range []string{token[:63], token + "1", strings.Repeat("gh", 32)} {
		if _, err := TokenHash(invalid); !errors.Is(err, ErrUnauthorized) {
			t.Errorf("expected invalid token, got %v", err)
		}
	}
}
