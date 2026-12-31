package tab

import (
	"testing"

	"browser/webapi"
)

// Windows sharing a client (a page and its about:blank frame) each get
// storage events, and each other's changes, which the browser does not
// send back to their client.
func TestStorageSharedClientWindows(t *testing.T) {
	a := &remoteStorage{}
	var gotA, gotB int
	pubA, cancelA, _ := a.WatchStorage(false, func(webapi.StorageChange) { gotA++ })
	_, _, _ = a.WatchStorage(false, func(webapi.StorageChange) { gotB++ })
	pubA(webapi.StorageChange{Key: "k"})
	if gotA != 0 || gotB != 1 {
		t.Fatalf("a=%d b=%d", gotA, gotB)
	}
	cancelA()
	if len(a.storage[0]) != 1 {
		t.Fatal("cancel kept the window")
	}
}

func TestStorageSharedClientSessionEvents(t *testing.T) {
	a := &remoteStorage{}
	var local, session int
	publish, _, _ := a.WatchStorage(false, func(webapi.StorageChange) { local++ })
	sessionPublish, cancel, _ := a.WatchStorage(true, func(webapi.StorageChange) { session++ })
	_, _, _ = a.WatchStorage(true, func(webapi.StorageChange) { session++ })
	publish(webapi.StorageChange{Key: "local"})
	if local != 0 || session != 0 {
		t.Fatal("local event reached sessionStorage")
	}
	sessionPublish(webapi.StorageChange{Key: "session"})
	if local != 0 || session != 1 {
		t.Fatal("session event routed incorrectly")
	}
	cancel()
	if len(a.storage[0]) != 1 || len(a.storage[1]) != 1 {
		t.Fatal("cancel removed wrong listener")
	}
}
