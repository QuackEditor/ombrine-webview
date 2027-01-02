package webapi_test

import (
	"browser/webapi"
	"browser/webapi/webapitest"
	"testing"
	"time"
)

func TestBrowserCoordinationWithOrdinaryWindows(t *testing.T) {
	a := nsEnv(t, "https://coord.test/", "coord")
	b := webapitest.New(t, "<body>", webapitest.Options{URL: "https://coord.test/", Window: webapi.Options{StorageNamespace: "child", Coordination: webapi.SharedCoordination("coord", "https://coord.test", "https://coord.test")}})
	defer b.W.Close()
	for _, e := range []*webapitest.Env{a, b} {
		e.Run(`var received='';var bc=new BroadcastChannel('c');bc.onmessage=e=>received=e.data.text;`)
	}
	a.Run(`bc.postMessage({text:'ordinary'})`)
	b.RunTasks()
	if got := b.String("received"); got != "ordinary" {
		t.Fatal(got)
	}
	b.Run(`bc.postMessage({text:'child'})`)
	a.RunTasks()
	if got := a.String("received"); got != "child" {
		t.Fatal(got)
	}
	a.Run(`navigator.locks.request('held',()=>new Promise(()=>{}));`)
	a.RunTasks()
	b.Run(`var state='pending';navigator.locks.request('held',{ifAvailable:true},l=>state=l?'granted':'blocked');`)
	b.RunTasks()
	if got := b.String("state"); got != "blocked" {
		t.Fatal(got)
	}
	b.Run(`navigator.locks.request('held',()=>state='acquired')`)
	b.RunTasks()
	if got := b.String("state"); got != "blocked" {
		t.Fatal(got)
	}
	a.W.Close()
	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); {
		b.RunTasks()
		if b.String("state") == "acquired" {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if got := b.String("state"); got != "acquired" {
		t.Fatal(got)
	}
	b.Run(`bc.close()`)
}
