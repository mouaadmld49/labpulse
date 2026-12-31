package protocol

import (
	"crypto/ed25519"
	"testing"
)

func TestNewer(t *testing.T) {
	for _, tt := range []struct {
		candidate, current string
		want               bool
	}{
		{"0.7.1", "0.7.0", true}, {"0.10.0", "0.9.9", true}, {"1.0.0", "0.99.99", true},
		{"0.7.0", "0.7.0", false}, {"0.6.9", "0.7.0", false},
		{"dev", "0.7.0", false}, {"0.8.0", "dev", false}, {"0.8", "0.7.0", false}, {"0.8.0-rc1", "0.7.0", false},
		{"+1.0.0", "0.7.0", false}, {"01.0.0", "0.7.0", false}, {"-1.0.0", "0.7.0", false},
	} {
		if got := Newer(tt.candidate, tt.current); got != tt.want {
			t.Errorf("%s after %s: got %v", tt.candidate, tt.current, got)
		}
	}
}

func TestSignedManifest(t *testing.T) {
	public, private, _ := ed25519.GenerateKey(nil)
	otherPublic, _, _ := ed25519.GenerateKey(nil)
	want := Manifest{"0.8.0", "windows", "abc", 12}
	s, err := SignManifest(want, private)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := s.Open(public); err != nil || got != want {
		t.Errorf("got %+v, %v", got, err)
	}
	if _, err := s.Open(otherPublic); err == nil {
		t.Error("another key was accepted")
	}
	if _, err := s.Open(nil); err == nil {
		t.Error("an agent without a key must refuse everything")
	}
	changed := SignedManifest{append([]byte(nil), s.Manifest...), s.Signature}
	changed.Manifest[13]++
	if _, err := changed.Open(public); err == nil {
		t.Error("a changed manifest was accepted")
	}
	plain := SignedManifest{s.Manifest, ed25519.Sign(private, s.Manifest)}
	if _, err := plain.Open(public); err == nil {
		t.Error("a signature made for another use was accepted")
	}
}
