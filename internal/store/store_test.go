package store

import (
	"context"
	"testing"
)

func TestOpenAndMigrateIdempotent(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	s, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, err = Open(ctx, dir) // second open must not re-apply migrations
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var n int
	if err := s.DB.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("migrations=%d err=%v", n, err)
	}
	if _, err := s.DB.Exec(`INSERT INTO users(username,password_hash,role) VALUES('a','x','root')`); err == nil {
		t.Fatal("role CHECK constraint not enforced")
	}
	var fk int
	s.DB.QueryRow(`PRAGMA foreign_keys`).Scan(&fk)
	if fk != 1 {
		t.Fatal("foreign_keys pragma off")
	}
}
