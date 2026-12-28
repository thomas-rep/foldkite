// SPDX-License-Identifier: GPL-3.0-only

package store

import (
	"context"
	"errors"
	"math/rand"
	"sync"
	"testing"
	"time"
)

func TestChunksInAnyOrder(t *testing.T) {
	s := open(t, t.TempDir())
	b := data(64_000, 1)
	it := photo("one", "IMG_1.MOV", b)
	begin(t, s, it)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	var all sync.WaitGroup
	for _, i := range rand.Perm(64) {
		all.Go(func() {
			if _, err := s.AppendInTurn(ctx, it.Key, int64(i*1000), b[i*1000:(i+1)*1000]); err != nil {
				t.Error(i, err)
			}
		})
	}
	all.Wait()
	finish(t, s, it, b)
}

func TestEarlyChunkGivesUp(t *testing.T) {
	s := open(t, t.TempDir())
	b := data(3000, 1)
	it := photo("one", "IMG_1.MOV", b)
	begin(t, s, it)
	appendChunk(t, s, it, 0, b[:1000])
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if length, err := s.AppendInTurn(ctx, it.Key, 2000, b[2000:]); !errors.Is(err, ErrOffset) || length != 1000 {
		t.Fatal(length, err)
	}
	// One that is late is refused at once.
	if length, err := s.AppendInTurn(t.Context(), it.Key, 0, b[:1000]); !errors.Is(err, ErrOffset) || length != 1000 {
		t.Fatal(length, err)
	}
	appendChunk(t, s, it, 1000, b[1000:])
	finish(t, s, it, b)
}
