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

	"github.com/wso2/gateway-controllers/policies/advanced-ratelimit/limiter"
)

// The other rate-limit policies hand memory.maxEntries to advanced-ratelimit as a
// limiter.Config, so the cap has to survive that hand-off and reach the store. Without the
// wiring this asserts, the parameter would be read and then dropped.
func TestNewLimiterAppliesMaxEntriesToTheMemoryStore(t *testing.T) {
	l, err := NewLimiter(limiter.Config{
		Limits:     []limiter.LimitConfig{{Limit: 1000, Duration: time.Minute}},
		Backend:    "memory",
		MaxEntries: 5,
	})
	if err != nil {
		t.Fatalf("NewLimiter: %v", err)
	}

	ctx := context.Background()
	for i := 0; i < 40; i++ {
		if _, err := l.AllowN(ctx, fmt.Sprintf("key-%d", i), 1); err != nil {
			t.Fatalf("AllowN: %v", err)
		}
	}

	m, ok := l.(*MemoryLimiter)
	if !ok {
		t.Fatalf("expected a memory limiter, got %T", l)
	}
	if got := storedEntries(m); got > 5 {
		t.Fatalf("store holds %d entries, the configured cap is 5", got)
	}
}
