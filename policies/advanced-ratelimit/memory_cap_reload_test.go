/*
 * Copyright (c) 2026, WSO2 LLC. (http://www.wso2.org) All Rights Reserved.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 * http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package ratelimit

import (
	"context"
	"fmt"
	"testing"

	policy "github.com/wso2/api-platform/sdk/core/policy/v1alpha2"
	"github.com/wso2/gateway-controllers/policies/advanced-ratelimit/limiter"
)

func TestMemoryMaxEntriesChangesOnReload(t *testing.T) {
	for _, keyType := range []string{"routename", "apiname"} {
		t.Run(keyType, func(t *testing.T) {
			clearCaches()
			t.Cleanup(clearCaches)
			md := policy.PolicyMetadata{RouteName: "route-a", APIName: "api-a", APIVersion: "v1"}
			makeLimiter := func(md policy.PolicyMetadata, cap int) limiter.Limiter {
				t.Helper()
				params := apiScopedParams()
				params["keyExtraction"] = []interface{}{map[string]interface{}{"type": keyType}}
				params["memory"] = map[string]interface{}{"maxEntries": cap, "cleanupInterval": "0"}
				p, err := GetPolicy(md, params)
				if err != nil {
					t.Fatalf("GetPolicy with maxEntries=%d: %v", cap, err)
				}
				return p.(*RateLimitPolicy).quotas[0].Limiter
			}
			old := makeLimiter(md, 200)
			reloaded := makeLimiter(md, 100)
			if old == reloaded || len(globalLimiterCache.byQuotaKey) != 1 {
				t.Fatal("reload must replace the old limiter when only the cap changes")
			}
			if keyType == "apiname" {
				other := md
				other.RouteName = "route-b"
				if makeLimiter(other, 100) != reloaded {
					t.Fatal("routes in the same API must still share the limiter for the same cap")
				}
			}
			ctx := context.Background()
			for i := 0; i <= 100; i++ {
				if _, err := reloaded.Allow(ctx, fmt.Sprintf("entry-%d", i)); err != nil {
					t.Fatal(err)
				}
			}
			for _, check := range []struct {
				key  string
				want int64
			}{{"entry-0", 5}, {"entry-100", 4}} {
				got, err := reloaded.GetAvailable(ctx, check.key)
				if err != nil || got != check.want {
					t.Fatalf("after reload, GetAvailable(%q)=%d, %v; want %d", check.key, got, err, check.want)
				}
			}
		})
	}
}
