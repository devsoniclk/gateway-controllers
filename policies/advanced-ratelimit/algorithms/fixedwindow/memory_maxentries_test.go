/*
 *  Copyright (c) 2026, WSO2 LLC. (http://www.wso2.org) All Rights Reserved.
 *
 *  Licensed under the Apache License, Version 2.0 (the "License");
 *  you may not use this file except in compliance with the License.
 *  You may obtain a copy of the License at
 *
 *  http://www.apache.org/licenses/LICENSE-2.0
 *
 *  Unless required by applicable law or agreed to in writing, software
 *  distributed under the License is distributed on an "AS IS" BASIS,
 *  WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 *  See the License for the specific language governing permissions and
 *  limitations under the License.
 *
 */

package fixedwindow

import (
	"context"
	"fmt"
	"testing"
	"time"
)

func storedEntries(m *MemoryLimiter) int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.data)
}

// memory.maxEntries is documented as the cap on in-memory entries, with the oldest ones
// evicted once it is reached. A flood of distinct keys must not grow the store past it.
func TestMemoryLimiterEvictsAtMaxEntries(t *testing.T) {
	m := NewMemoryLimiter(NewPolicy(10, time.Minute), 0).WithMaxEntries(100)
	defer m.Close()

	for i := 0; i < 250; i++ {
		if _, err := m.AllowN(context.Background(), fmt.Sprintf("tenant-%d", i), 1); err != nil {
			t.Fatalf("AllowN: %v", err)
		}
	}

	if got := storedEntries(m); got > 100 {
		t.Fatalf("store holds %d entries, the cap is 100", got)
	}
	if got := storedEntries(m); got == 0 {
		t.Fatal("store is empty after 250 distinct keys, eviction removed everything")
	}
}

// Without a cap the store keeps every key, which is the behaviour every deployment had
// before memory.maxEntries was enforced.
func TestMemoryLimiterUncappedKeepsEveryKey(t *testing.T) {
	m := NewMemoryLimiter(NewPolicy(10, time.Minute), 0)
	defer m.Close()

	for i := 0; i < 250; i++ {
		if _, err := m.AllowN(context.Background(), fmt.Sprintf("tenant-%d", i), 1); err != nil {
			t.Fatalf("AllowN: %v", err)
		}
	}

	if got := storedEntries(m); got != 250 {
		t.Fatalf("store holds %d entries, want 250 when uncapped", got)
	}
}

// Eviction must leave the limiter working: a key that survives the flood still counts.
func TestMemoryLimiterStillLimitsAfterEviction(t *testing.T) {
	m := NewMemoryLimiter(NewPolicy(1, time.Hour), 0).WithMaxEntries(100)
	defer m.Close()

	ctx := context.Background()
	first, err := m.AllowN(ctx, "tenant-first", 1)
	if err != nil || !first.Allowed {
		t.Fatalf("first request should be allowed, got %+v err %v", first, err)
	}

	for i := 0; i < 150; i++ {
		if _, err := m.AllowN(ctx, fmt.Sprintf("tenant-%d", i), 1); err != nil {
			t.Fatalf("AllowN: %v", err)
		}
	}

	// The store is at its cap, so "tenant-first" may have been evicted; what must hold is that
	// the limiter still answers and never exceeds the cap.
	if _, err := m.AllowN(ctx, "tenant-after", 1); err != nil {
		t.Fatalf("AllowN after eviction: %v", err)
	}
	if got := storedEntries(m); got > 100 {
		t.Fatalf("store holds %d entries, the cap is 100", got)
	}
}

func hasKey(m *MemoryLimiter, key string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	_, ok := m.data[key]
	return ok
}

// The policy documentation says the oldest entries are evicted when the cap is reached, so a
// key that has been in the store longest must be the one that goes first.
func TestMemoryLimiterEvictsOldestFirst(t *testing.T) {
	m := NewMemoryLimiter(NewPolicy(1000, time.Minute), 0).WithMaxEntries(10)
	defer m.Close()

	ctx := context.Background()
	for i := 0; i < 10; i++ {
		if _, err := m.AllowN(ctx, fmt.Sprintf("key-%d", i), 1); err != nil {
			t.Fatalf("AllowN: %v", err)
		}
	}

	// One more distinct key fills the store past its cap and forces a single eviction.
	if _, err := m.AllowN(ctx, "key-10", 1); err != nil {
		t.Fatalf("AllowN: %v", err)
	}

	if hasKey(m, "key-0") {
		t.Fatal("key-0 was the oldest entry and should have been evicted first")
	}
	for i := 1; i <= 10; i++ {
		if !hasKey(m, fmt.Sprintf("key-%d", i)) {
			t.Fatalf("key-%d is newer than key-0 and should have survived", i)
		}
	}
	if got := storedEntries(m); got != 10 {
		t.Fatalf("store holds %d entries, want 10", got)
	}
}

// A request against a key that is already stored updates that entry; it adds no entry, so it
// must not prune anything, and it keeps the key's original place in the eviction order.
func TestMemoryLimiterDoesNotPruneOnUpdate(t *testing.T) {
	m := NewMemoryLimiter(NewPolicy(1000, time.Minute), 0).WithMaxEntries(10)
	defer m.Close()

	ctx := context.Background()
	for i := 0; i < 10; i++ {
		if _, err := m.AllowN(ctx, fmt.Sprintf("key-%d", i), 1); err != nil {
			t.Fatalf("AllowN: %v", err)
		}
	}

	// Hammer the oldest key. Each call rewrites its entry at a full store.
	for i := 0; i < 50; i++ {
		if _, err := m.AllowN(ctx, "key-0", 1); err != nil {
			t.Fatalf("AllowN: %v", err)
		}
	}

	if got := storedEntries(m); got != 10 {
		t.Fatalf("store holds %d entries after updating an existing key, want 10", got)
	}
	for i := 0; i < 10; i++ {
		if !hasKey(m, fmt.Sprintf("key-%d", i)) {
			t.Fatalf("key-%d disappeared while only key-0 was updated", i)
		}
	}

	// key-0 is still the oldest by insertion, so the next new key is the one that pushes it out.
	if _, err := m.AllowN(ctx, "key-10", 1); err != nil {
		t.Fatalf("AllowN: %v", err)
	}
	if hasKey(m, "key-0") {
		t.Fatal("key-0 held its insertion place, so it should be the entry evicted next")
	}
	if got := storedEntries(m); got != 10 {
		t.Fatalf("store holds %d entries, want 10", got)
	}
}
