package crypt

import "testing"

func TestSealOpen(t *testing.T) {
	b, _ := New("s3cret")
	c := b.Seal([]byte("sk-abc"))
	got, err := b.Open(c)
	if err != nil || string(got) != "sk-abc" {
		t.Fatalf("roundtrip: %q %v", got, err)
	}
	b2, _ := New("other")
	if _, err := b2.Open(c); err == nil {
		t.Fatal("wrong key must fail")
	}
	if _, err := b.Open([]byte("x")); err == nil {
		t.Fatal("short must fail")
	}
}
