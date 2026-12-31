package webapi

import (
	"bytes"
	"fmt"
	"testing"

	"browser/profile/idb"
)

// An index whose keys exceed the extraction budget is refused, never
// created without the record's entries. (From a review reproduction by
// Sol 6.1.)
func TestIDBCreateIndexBudgetRefused(t *testing.T) {
	f := idb.NewFactory(idb.Options{})
	defer f.Close()
	buf := &sval{kind: svBuffer, bytes: bytes.Repeat([]byte{1}, 64<<10)}
	a := &sval{kind: svArray, length: 600}
	for i := 0; i < 600; i++ {
		a.keys = append(a.keys, fmt.Sprint(i))
		a.vals = append(a.vals, &sval{kind: svView, s: "Uint8Array", buf: buf, off: i, length: (64 << 10) - i})
	}
	v, err := encodeSval(&sval{kind: svObject, keys: []string{"a"}, vals: []*sval{a}})
	if err != nil {
		t.Fatal(err)
	}
	ran := false
	f.Open("db", 1, idbCodec{}, idb.RequestCallbacks{Upgrade: func(c *idb.Conn, tx *idb.Txn, old uint64) {
		ran = true
		st, err := tx.CreateStore("s", idb.KeyPath{}, false)
		if err != nil {
			t.Fatal(err)
		}
		k := idb.NumberKey(1)
		if _, err = tx.Put(st.ID, v, &k, false); err != nil {
			t.Fatal(err)
		}
		ix, err := tx.CreateIndex(st.ID, "i", idb.StringPath("a"), false, true)
		if err != nil {
			return // refused: the upgrade aborts, as for a constraint error
		}
		n, err := tx.Count(idb.Source{Store: st.ID, Index: ix.ID}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if n != 600 {
			t.Fatalf("index created with %d of 600 entries", n)
		}
	}}, idb.ConnCallbacks{})
	if !ran {
		t.Fatal("no upgrade")
	}
}
