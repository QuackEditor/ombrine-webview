package kv

import "encoding/binary"

// Batch serializes this transaction's pending operations in the log
// format, without a file header or checksum. The caller budgets Size().
func (t *Txn) Batch() []byte {
	t.s.mu.Lock()
	defer t.s.mu.Unlock()
	b := []byte{recBatch}
	for _, o := range t.ops {
		b = append(b, o.kind)
		b = appendField(b, o.key)
		switch o.kind {
		case opPut:
			b = appendField(b, o.val)
		case opDelRange:
			b = appendField(b, o.hi)
		}
	}
	return b
}

func appendField(b, field []byte) []byte {
	return append(binary.AppendUvarint(b, uint64(len(field))), field...)
}

// SnapshotBatch returns the current contents as one insert batch.
// The owner must exclude concurrent writers.
func (s *Store) SnapshotBatch(limit int) ([]byte, error) {
	b := []byte{recBatch}
	var err error
	s.Ascend(nil, nil, func(k []byte) bool {
		v, ok, e := s.Get(k)
		if e != nil || !ok {
			err = ErrClosed
			return false
		}
		b = appendField(appendField(append(b, opPut), k), v)
		if len(b) > limit {
			err = ErrTxnTooLarge
			return false
		}
		return true
	})
	return b, err
}

// ApplyBatch stages a bounded batch through normal transaction methods.
// On failure the caller must roll back. Never install a peer's log file.
func (t *Txn) ApplyBatch(b []byte, limit int) bool {
	if len(b) > limit || len(b) > t.s.opts.MaxRecordSize {
		return false
	}
	good := true
	remaining := limit / 16
	valid := walkOps(&sliceSrc{b: b}, 0, int64(len(b)), func(o *replayOp) {
		if !good {
			return
		}
		remaining--
		if remaining < 0 {
			good = false
			return
		}
		switch o.kind {
		case opPut:
			good = t.Put(o.key, b[o.voff:o.voff+int64(o.vlen)]) == nil
		case opDelete:
			t.Delete(o.key)
		case opDelRange:
			t.DeleteRange(o.key, o.hi)
		case opDelRangeOpen:
			t.DeleteRange(o.key, nil)
		}
	})
	return valid && good
}
