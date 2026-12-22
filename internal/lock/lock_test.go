//go:build darwin || linux || freebsd || netbsd || openbsd

package lock

import (
	"testing"
	"time"
)

func TestAccount_OneAtATime(t *testing.T) {
	dir := t.TempDir()
	release, err := Account(dir, "default")
	if err != nil {
		t.Fatal(err)
	}
	other, err := Account(dir, "test")
	if err != nil {
		t.Fatal(err)
	}
	other()

	got := make(chan func())
	go func() {
		second, err := Account(dir, "default")
		if err != nil {
			t.Error(err)
		}
		got <- second
	}()
	select {
	case <-got:
		t.Fatal("two held the same account's lock")
	case <-time.After(100 * time.Millisecond):
	}
	release()
	select {
	case second := <-got:
		second()
	case <-time.After(5 * time.Second):
		t.Fatal("the lock wasn't released")
	}
}
