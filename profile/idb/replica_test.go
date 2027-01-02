package idb

import "testing"

func TestReplicaDurability(t *testing.T) {
	dir := t.TempDir()
	parent := NewFactory(Options{Dir: dir})
	copyDB := func() *Factory {
		image, lease := parent.Snapshot()
		if lease == nil {
			t.Fatal("snapshot unavailable")
		}
		f := NewReplica(image, lease.Apply)
		if f == nil {
			t.Fatal("invalid snapshot")
		}
		t.Cleanup(f.Close)
		return f
	}
	a := copyDB()
	c := open(t, a, "library", 1, setupBooks).conn
	stale := open(t, copyDB(), "library", 1, nil).conn
	write := func(c *Conn) error {
		tx, _ := mustTx(t, c, []string{"books"}, ReadWrite)
		put(t, tx, 1, `{"title":"keep"}`)
		return tx.Commit(true)
	}
	if err := write(c); err != nil {
		t.Fatal(err)
	}
	if err := write(stale); err == nil {
		t.Fatal("stale writer committed")
	}
	parent.Close()
	parent = NewFactory(Options{Dir: dir})
	defer parent.Close()
	d := open(t, copyDB(), "library", 1, nil).conn
	tx, _ := mustTx(t, d, []string{"books"}, ReadOnly)
	rows, err := tx.GetAll(Source{Store: 1}, nil, 0, Next, true)
	if err != nil || len(rows) != 1 {
		t.Fatal(rows, err)
	}
	tx.Commit(false)
	parent.DeleteAll()
	tx, _ = mustTx(t, d, []string{"books"}, ReadWrite)
	put(t, tx, 1, `{"title":"second"}`)
	if err := tx.Commit(true); err == nil {
		t.Fatal("stale data restored")
	}
	if len(parent.Databases()) != 0 {
		t.Fatal("expected empty bucket")
	}
}
