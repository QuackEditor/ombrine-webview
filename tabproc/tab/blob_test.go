package tab

import "testing"

func TestBlobDocumentRefusesZeroParent(t *testing.T) {
	// A missing child identity must never inherit the local top's authority.
	// No mux is needed: the invalid parent must be rejected before IPC.
	tab := &tab{topLocal: true, top: 17}
	if id := tab.blobDocument(0); id != 0 {
		t.Fatalf("unidentified document got blob owner %d", id)
	}
}
