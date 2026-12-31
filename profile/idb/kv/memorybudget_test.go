package kv

import (
	"errors"
	"sync/atomic"
	"testing"
)

func TestSharedTransactionMemoryBudget(t *testing.T) {
	s := OpenMemory(Options{})
	defer s.Close()
	var budget atomic.Int64
	const baseline = (32 << 20) - 4096
	budget.Store(baseline)
	a, b := s.Begin(), s.Begin()
	a.SetMemoryBudget(&budget)
	b.SetMemoryBudget(&budget)
	if e := a.Put([]byte("a"), make([]byte, 3000)); e != nil {
		t.Fatal(e)
	}
	if e := b.Put([]byte("b"), make([]byte, 3000)); !errors.Is(e, ErrTxnTooLarge) {
		t.Fatal("shared limit", e)
	}
	a.Rollback()
	if e := b.Commit(false); !errors.Is(e, ErrTxnTooLarge) {
		t.Fatal("failed reservation committed", e)
	}
	if budget.Load() != baseline {
		t.Fatal("leaked charges", budget.Load())
	}
	if s.Has([]byte("a")) || s.Has([]byte("b")) {
		t.Fatal("uncommitted value survived")
	}
	seed := s.Begin()
	if e := seed.Put([]byte("key"), make([]byte, 1000)); e != nil {
		t.Fatal(e)
	}
	if e := seed.Commit(false); e != nil {
		t.Fatal(e)
	}
	budget.Store((32 << 20) - 10)
	d := s.Begin()
	d.SetMemoryBudget(&budget)
	d.DeleteRange(nil, nil)
	if e := d.Commit(false); !errors.Is(e, ErrTxnTooLarge) {
		t.Fatal("range undo exceeded budget", e)
	}
	if !s.Has([]byte("key")) {
		t.Fatal("failed range delete changed data")
	}
}

func TestSavepointRestoresMemoryBudget(t *testing.T) {
	s := OpenMemory(Options{})
	defer s.Close()
	var budget atomic.Int64
	tx := s.Begin()
	tx.SetMemoryBudget(&budget)
	if e := tx.Put([]byte("before"), []byte("v")); e != nil {
		t.Fatal(e)
	}
	before := budget.Load()
	sp := tx.Savepoint()
	if e := tx.Put([]byte("after"), []byte("v")); e != nil {
		t.Fatal(e)
	}
	// Exhaust the shared budget without a large allocation.
	external := int64(32<<20) - budget.Load()
	budget.Add(external)
	if e := tx.Put([]byte("fail"), []byte("v")); e != ErrTxnTooLarge {
		t.Fatal(e)
	}
	budget.Add(-external)
	tx.Restore(sp)
	if budget.Load() != before {
		t.Fatal("rollback leaked charge", budget.Load(), before)
	}
	if e := tx.Put([]byte("retry"), []byte("v")); e != nil {
		t.Fatal("sticky budget error", e)
	}
	if e := tx.Commit(false); e != nil {
		t.Fatal(e)
	}
	if budget.Load() != 0 {
		t.Fatal("commit leaked charge", budget.Load())
	}
}
