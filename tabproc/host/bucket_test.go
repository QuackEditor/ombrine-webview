package host

import (
	"browser/internal/storageipc"
	"browser/profile"
	"browser/profile/idb"
	"browser/tabproc/broker"
	"browser/tabproc/proto"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBucketRefusals(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) }))
	defer srv.Close()
	p := profile.OpenInMemory()
	defer p.Close()
	tab, client := sessionTestTab(t, p, new(SessionStorage), srv.URL)
	call := func(doc uint64, method string, handle uint64, args ...any) ([]json.RawMessage, error) {
		q := storageipc.Request{Method: method, Handle: handle}
		for _, a := range args {
			b, _ := json.Marshal(a)
			q.Args = append(q.Args, b)
		}
		data, _ := json.Marshal(q)
		data, e := tab.storageOperation(proto.StorageRequest{Client: doc, Op: proto.BucketCall, Token: 1, Data: data})
		if e != nil {
			return nil, e
		}
		var out storageipc.Reply
		if e = storageipc.Decode(data, &out); e != nil {
			return nil, e
		}
		if out.Name != "" {
			return nil, &idb.Error{Name: out.Name, Message: out.Message}
		}
		return out.Values, nil
	}
	if _, e := call(client+123, "idb.Open", 0, "x", 1, false); e == nil {
		t.Fatal("foreign doc accepted")
	}
	if _, e := call(client, "idb.Close", 9999); e == nil {
		t.Fatal("foreign handle accepted")
	}
	if _, e := call(client, "idb.DeleteAll", 0); e == nil {
		t.Fatal("unlisted method accepted")
	}
	if _, e := call(client, "cache.Retain", 0, [2]uint64{1, 1}); e == nil {
		t.Fatal("foreign cache accepted")
	}
	if _, e := call(client, "idb.Open", 0, strings.Repeat("x", 16385), 1, false); e == nil {
		t.Fatal("huge name accepted")
	}
	tab.net.Docs.Remove(broker.DocID(client))
	if _, e := call(client, "idb.Databases", 0); e == nil {
		t.Fatal("revoked doc accepted")
	}
	tab.webStorage.docs[client].bucket.close()
}
