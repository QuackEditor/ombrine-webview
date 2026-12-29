package tab

// The tab's clipboard is the browser's (host/clipboard.go decides what
// it allows): reads are calls the page's goroutine waits for (bounded),
// writes are sent in parts and not answered.

import (
	"context"
	"errors"
	"io"
	"time"

	"browser/tabproc/proto"
)

// clipReadTimeout bounds a read: the browser answers at once, or after
// asking the system clipboard.
const clipReadTimeout = 5 * time.Second

type clipboard struct{ t *tab }

func (c clipboard) ReadClipboard() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), clipReadTimeout)
	defer cancel()
	_, body, err := c.t.mux.CallStream(ctx, proto.KClipRead, nil)
	if err != nil {
		return "", err
	}
	if body == nil {
		return "", errors.New("tab: no clipboard text")
	}
	defer body.Close()
	b, err := io.ReadAll(io.LimitReader(body, proto.MaxClipText+1))
	if err != nil {
		return "", err
	}
	if len(b) > proto.MaxClipText {
		return "", errors.New("tab: clipboard text too long")
	}
	return string(b), nil
}

func (c clipboard) WriteClipboard(text string) error {
	if len(text) > proto.MaxClipText {
		return errors.New("tab: text too long to copy")
	}
	for {
		n := min(len(text), proto.MaxClipChunk)
		if err := c.t.mux.Notify(proto.KClipWrite, proto.EncodeClipChunk(text[:n], n == len(text))); err != nil {
			return err
		}
		text = text[n:]
		if text == "" {
			return nil
		}
	}
}
