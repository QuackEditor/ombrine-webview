package assistant

import (
	"testing"

	"browser/internal/widgetid"
)

func TestAppChatBindings(t *testing.T) {
	dir := t.TempDir()
	cs := OpenChatStore(dir)
	id := widgetid.NewLocal()
	link := func(container string) SavedChat {
		t.Helper()
		c := SavedChat{ID: NewChatID(), Items: []SavedItem{{Kind: "user", Text: "Edit"}}}
		if err := cs.Put(c); err != nil {
			t.Fatal(err)
		}
		if err := cs.LinkApp(c.ID, id, container); err != nil {
			t.Fatal(err)
		}
		// The final answer may arrive after the preview has been saved.
		if err := cs.Put(c); err != nil {
			t.Fatal(err)
		}
		return c
	}
	old := link("")
	other := link("work")
	latest := link("")
	cs = OpenChatStore(dir)
	if c, ok := cs.Get(old.ID); !ok || c.AppID != "" {
		t.Fatal("old conversation still bound or lost")
	}
	for container, want := range map[string]string{"": latest.ID, "work": other.ID} {
		if c, ok := cs.AppChat(id, container); !ok || c.ID != want {
			t.Fatal("wrong session after restart", container)
		}
	}
}
