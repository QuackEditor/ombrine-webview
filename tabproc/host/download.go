package host

import (
	"browser/netload"
	"browser/tabproc/broker"
	"browser/tabproc/proto"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net/url"
	"sync"
	"time"
)

func (t *Tab) receiveDownload(d Download) {
	t.life.mu.Lock()
	if t.life.downloads >= 4 {
		t.life.mu.Unlock()
		return
	}
	t.life.downloads++
	t.life.mu.Unlock()
	go func() {
		ctx, cancel := context.WithCancel(context.Background())
		headTimer := time.AfterFunc(30*time.Second, cancel)
		defer headTimer.Stop()
		release := func() { cancel(); t.life.mu.Lock(); t.life.downloads--; t.life.mu.Unlock() }
		_, body, err := t.mux.CallStream(ctx, proto.KDownloadBody, binary.LittleEndian.AppendUint64(nil, d.Transfer))
		if err != nil || body == nil {
			release()
			return
		}
		drop := func() { body.Close(); release() }
		var b [4]byte
		if _, err = io.ReadFull(body, b[:]); err != nil {
			drop()
			return
		}
		n := binary.LittleEndian.Uint32(b[:])
		if n > proto.MaxHeadBytes {
			drop()
			return
		}
		h := make([]byte, n)
		if _, err = io.ReadFull(body, h); err != nil {
			drop()
			return
		}
		resp, _, err := proto.DecodeHead(h)
		if err != nil {
			drop()
			return
		}
		// Response URLs are also claims. Keep the validated request URL, never
		// the child's invented redirect list or security context.
		resp.URL, _ = netload.ParseURL(d.URL)
		resp.URLList = nil
		prefix := make([]byte, 1445) // netload's MIME sniffing prefix
		count, readErr := io.ReadFull(body, prefix)
		if readErr != nil && !errors.Is(readErr, io.EOF) && !errors.Is(readErr, io.ErrUnexpectedEOF) {
			drop()
			return
		}
		resp.Body = prefix[:count]
		resp.RecomputeType()
		if !headTimer.Stop() {
			drop()
			return
		}
		d.Response = resp
		d.Stream = netload.NewRemoteStream(&downloadReader{body, int64(1<<44) - int64(count)}, 1<<44, cancel)
		var once sync.Once
		d.Abort = func() { once.Do(drop) }
		t.deliverDownload(d)
	}()
}

// networkDownload owns the original response and request cancellation. Only the
// browser sees these bytes, including cross-origin attachments and POST results.
func (t *Tab) networkDownload(q broker.NetRequest, from broker.Doc, known bool, resp *netload.Response, st *netload.Stream, cancel context.CancelFunc) {
	t.life.mu.Lock()
	if t.life.downloads >= 4 {
		t.life.mu.Unlock()
		if st != nil {
			st.Close()
		}
		cancel()
		return
	}
	t.life.downloads++
	t.life.mu.Unlock()
	var once sync.Once
	abort := func() {
		once.Do(func() {
			if st != nil {
				st.Close()
			}
			cancel()
			t.life.mu.Lock()
			t.life.downloads--
			t.life.mu.Unlock()
		})
	}
	if t.o.OnDownload == nil || t.net.Popup.BlocksDownloads() || known && from.DownloadsBlocked {
		abort()
		return
	}
	d := Download{Download: proto.Download{URL: resp.URL.String(), Method: q.Method, Body: q.Body, ContentType: q.Header.Get("Content-Type")}, Response: resp, Stream: st, Abort: abort, Activation: t.lastActivation(), UserInitiated: q.NavToken != 0}
	if known {
		c := t.withContext(from).FetchContext()
		d.Initiator, d.TopLevel, d.Origin, d.NoReferrer, d.CrossSiteAncestor, d.Frame = c.Initiator, c.TopLevel, c.Origin, c.NoReferrer, c.CrossSiteAncestor, c.Frame
	} else {
		d.Origin = "null"
		d.Initiator = &url.URL{Scheme: "about", Opaque: "blank"}
		d.NoReferrer = true
	}
	go t.deliverDownload(d)
}

// Keep the total byte cap even when the download manager promotes its stream.
type downloadReader struct {
	io.ReadCloser
	left int64
}

func (r *downloadReader) Read(p []byte) (int, error) {
	if r.left < 0 {
		return 0, netload.ErrTooLarge
	}
	if int64(len(p)) > r.left+1 {
		p = p[:r.left+1]
	}
	n, err := r.ReadCloser.Read(p)
	r.left -= int64(n)
	if r.left < 0 {
		return 0, netload.ErrTooLarge
	}
	return n, err
}

// Register callbacks before Close starts waiting, without holding the mux's
// state lock across browser UI work.
func (t *Tab) deliverDownload(d Download) {
	t.life.mu.Lock()
	if t.life.downloadClosing {
		t.life.mu.Unlock()
		if d.Stream != nil {
			d.Stream.Close()
		}
		if d.Abort != nil {
			d.Abort()
		}
		return
	}
	t.life.callbacks.Add(1)
	t.life.mu.Unlock()
	defer t.life.callbacks.Done()
	t.o.OnDownload(d)
}
