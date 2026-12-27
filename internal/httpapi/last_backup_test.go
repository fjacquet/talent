package httpapi

import (
	"context"
	"testing"
	"time"
)

// Nothing is said on a server that never made a backup.
func TestProfileSaysWhenTheLastBackupWas(t *testing.T) {
	w := newWorld(t)
	c, _ := w.founder("Ann")
	if m := c.want(c.do("GET", "/me", nil), 200); m["last_backup_at"] != nil {
		t.Fatalf("profile = %v", m)
	}
	if _, err := w.db.Super.Exec(context.Background(), "SELECT talent.record_backup()"); err != nil {
		t.Fatal(err)
	}
	at, _ := c.want(c.do("GET", "/me", nil), 200)["last_backup_at"].(string)
	if when, err := time.Parse(time.RFC3339, at); err != nil || time.Since(when) > time.Minute {
		t.Fatalf("last_backup_at = %q", at)
	}
}
