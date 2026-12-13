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

package contentlengthguardrail

import (
	"context"
	"strings"
	"testing"

	policy "github.com/wso2/api-platform/sdk/core/policy/v1alpha2"
)

// A stream that ends with data: [DONE] has finished, whether or not the engine marks that
// chunk as the end of the stream. The minimum used to be checked only on the marked chunk, so
// a short reply that closed itself with [DONE] passed. The integration suite carries this
// scenario, tagged @known-issue: it expects the guardrail to intervene.
func TestOnResponseBodyChunkValidatesAtDone(t *testing.T) {
	p := &ContentLengthGuardrailPolicy{hasResponseParams: true}
	p.responseParams = ContentLengthGuardrailPolicyParams{Enabled: true, Min: 50, Max: 100}

	streamCtx := &policy.ResponseStreamContext{SharedContext: &policy.SharedContext{Metadata: map[string]any{}}}
	ctx := context.Background()

	short := &policy.StreamBody{
		Chunk: []byte("data: {\"choices\":[{\"delta\":{\"content\":\"short reply\"}}]}\n\n"),
	}
	if action := p.OnResponseBodyChunk(ctx, streamCtx, short, nil); action == nil {
		t.Fatal("expected an action for the first chunk")
	} else if _, terminated := action.(policy.TerminateResponseChunk); terminated {
		t.Fatalf("the first chunk is below the minimum and not the end of the stream, so it must not terminate: %#v", action)
	}

	done := &policy.StreamBody{Chunk: []byte("data: [DONE]\n\n")}
	action := p.OnResponseBodyChunk(ctx, streamCtx, done, nil)
	terminated, ok := action.(policy.TerminateResponseChunk)
	if !ok {
		t.Fatalf("expected the [DONE] chunk to terminate the stream below the minimum, got %#v", action)
	}
	if !terminated.IsFault {
		t.Fatal("terminating a stream that violates the guardrail must be a fault")
	}
	if !strings.Contains(string(terminated.Body), "GUARDRAIL_INTERVENED") {
		t.Fatalf("expected the guardrail event in the terminating body, got %s", terminated.Body)
	}
}

// Only a data field whose value is exactly [DONE] ends the stream. A chunk that mentions the
// token without being that event has not finished, so the minimum cannot be judged yet.
func TestOnResponseBodyChunkIgnoresDoneOutsideADataField(t *testing.T) {
	p := &ContentLengthGuardrailPolicy{hasResponseParams: true}
	p.responseParams = ContentLengthGuardrailPolicyParams{Enabled: true, Min: 50, Max: 100}

	notDone := []struct {
		name  string
		chunk string
	}{
		{"the token inside the delta content", "data: {\"choices\":[{\"delta\":{\"content\":\"say [DONE] to stop\"}}]}\n\n"},
		{"a comment line", ": data: [DONE]\n\n"},
		{"another field", "event: [DONE]\n\n"},
		{"a value with trailing text", "data: [DONE] now\n\n"},
		{"an id field", "id: [DONE]\n\n"},
	}

	for _, tc := range notDone {
		t.Run(tc.name, func(t *testing.T) {
			streamCtx := &policy.ResponseStreamContext{SharedContext: &policy.SharedContext{Metadata: map[string]any{}}}
			action := p.OnResponseBodyChunk(context.Background(), streamCtx, &policy.StreamBody{Chunk: []byte(tc.chunk)}, nil)
			if _, terminated := action.(policy.TerminateResponseChunk); terminated {
				t.Fatalf("%q is not the end of the stream, so it must not terminate: %#v", tc.chunk, action)
			}
		})
	}
}

// The single space after the colon is optional in SSE, so both spellings name a data field
// whose value is [DONE].
func TestHasSSEDoneEventParsesTheDataField(t *testing.T) {
	done := []string{"data: [DONE]\n\n", "data:[DONE]\n\n", "data: [DONE]\r\r", "event: message\ndata: [DONE]\r\n\r\n"}
	for _, chunk := range done {
		if !hasSSEDoneEvent(chunk) {
			t.Fatalf("expected %q to end the stream", chunk)
		}
	}

	notDone := []string{"data:[DONE]", "data:[DONE]\n", "data:[DONE]\ndata: still going\n\n", "data:[DONE]\ndata\n\n", ": data: [DONE]", "event: [DONE]", "id: [DONE]", "data: [DONE] now", "data:[DONE] ", "data: [done]", "database: [DONE]"}
	for _, chunk := range notDone {
		if hasSSEDoneEvent(chunk) {
			t.Fatalf("expected %q not to end the stream", chunk)
		}
	}
}

// A stream that ends with a [DONE] event may still deliver a final chunk carrying EndOfStream.
// The validation must run once, or the guardrail event is appended to the stream twice.
func TestOnResponseBodyChunkValidatesOnce(t *testing.T) {
	p := &ContentLengthGuardrailPolicy{hasResponseParams: true}
	p.responseParams = ContentLengthGuardrailPolicyParams{Enabled: true, Min: 50, Max: 100}

	streamCtx := &policy.ResponseStreamContext{SharedContext: &policy.SharedContext{Metadata: map[string]any{}}}
	ctx := context.Background()

	if action := p.OnResponseBodyChunk(ctx, streamCtx, &policy.StreamBody{Chunk: []byte("data: [DONE]\n\n")}, nil); action == nil {
		t.Fatal("expected the [DONE] chunk to terminate a stream below the minimum")
	}
	second := p.OnResponseBodyChunk(ctx, streamCtx, &policy.StreamBody{Chunk: []byte("data: [DONE]\n\n"), EndOfStream: true}, nil)
	if _, terminated := second.(policy.TerminateResponseChunk); terminated {
		t.Fatalf("the second end-of-stream chunk must not emit the guardrail event again, got %#v", second)
	}
}

// The space after the colon is optional, so a no-space data line is still SSE: it must reach the
// streaming path rather than the whole-body path, and it must count towards the minimum.
func TestOnResponseBodyChunkHandlesDataWithoutTheOptionalSpace(t *testing.T) {
	p := &ContentLengthGuardrailPolicy{hasResponseParams: true}
	p.responseParams = ContentLengthGuardrailPolicyParams{Enabled: true, Min: 5, Max: 100}

	streamCtx := &policy.ResponseStreamContext{SharedContext: &policy.SharedContext{Metadata: map[string]any{}}}
	ctx := context.Background()

	body := &policy.StreamBody{Chunk: []byte("data:{\"choices\":[{\"delta\":{\"content\":\"a reply long enough\"}}]}\n\n")}
	if action := p.OnResponseBodyChunk(ctx, streamCtx, body, nil); action != nil {
		if _, terminated := action.(policy.TerminateResponseChunk); terminated {
			t.Fatalf("a reply above the minimum must not terminate: %#v", action)
		}
	}

	done := &policy.StreamBody{Chunk: []byte("data:[DONE]\n\n")}
	action := p.OnResponseBodyChunk(ctx, streamCtx, done, nil)
	if _, terminated := action.(policy.TerminateResponseChunk); terminated {
		t.Fatalf("the no-space data line carried the reply, so the minimum is met: %#v", action)
	}

	// The same spelling below the minimum must be caught.
	short := &ContentLengthGuardrailPolicy{hasResponseParams: true}
	short.responseParams = ContentLengthGuardrailPolicyParams{Enabled: true, Min: 50, Max: 100}
	shortCtx := &policy.ResponseStreamContext{SharedContext: &policy.SharedContext{Metadata: map[string]any{}}}
	if action := short.OnResponseBodyChunk(ctx, shortCtx, &policy.StreamBody{Chunk: []byte("data:{\"choices\":[{\"delta\":{\"content\":\"short\"}}]}\n\n")}, nil); action != nil {
		if _, terminated := action.(policy.TerminateResponseChunk); terminated {
			t.Fatalf("a chunk below the minimum that is not the end must not terminate: %#v", action)
		}
	}
	last := short.OnResponseBodyChunk(ctx, shortCtx, &policy.StreamBody{Chunk: []byte("data:[DONE]\n\n")}, nil)
	if _, terminated := last.(policy.TerminateResponseChunk); !terminated {
		t.Fatalf("expected the no-space [DONE] to terminate a stream below the minimum, got %#v", last)
	}
}

// A stream that reaches the minimum before [DONE] must still finish cleanly.
func TestOnResponseBodyChunkForwardsWhenMinimumIsReached(t *testing.T) {
	p := &ContentLengthGuardrailPolicy{hasResponseParams: true}
	p.responseParams = ContentLengthGuardrailPolicyParams{Enabled: true, Min: 5, Max: 100}

	streamCtx := &policy.ResponseStreamContext{SharedContext: &policy.SharedContext{Metadata: map[string]any{}}}
	ctx := context.Background()

	long := &policy.StreamBody{
		Chunk: []byte("data: {\"choices\":[{\"delta\":{\"content\":\"a reply long enough\"}}]}\n\n"),
	}
	if action := p.OnResponseBodyChunk(ctx, streamCtx, long, nil); action != nil {
		if _, terminated := action.(policy.TerminateResponseChunk); terminated {
			t.Fatalf("a reply above the minimum must not terminate: %#v", action)
		}
	}

	done := &policy.StreamBody{Chunk: []byte("data: [DONE]\n\n")}
	action := p.OnResponseBodyChunk(ctx, streamCtx, done, nil)
	if _, terminated := action.(policy.TerminateResponseChunk); terminated {
		t.Fatalf("expected the [DONE] chunk to pass when the minimum is met, got %#v", action)
	}
}

func TestOnResponseBodyChunkDispatchesCompleteEventsAcrossBoundaries(t *testing.T) {
	for _, chunks := range [][]string{
		{"da", "ta: [DO", "NE]\r", "\r"},
		{"data: [DONE]\r", "\n\r"},
		{"data: [DONE]\n", "\n"},
	} {
		p := &ContentLengthGuardrailPolicy{hasResponseParams: true}
		p.responseParams = ContentLengthGuardrailPolicyParams{Enabled: true, Min: 50, Max: 100}
		stream := &policy.ResponseStreamContext{SharedContext: &policy.SharedContext{Metadata: map[string]any{}}}
		for i, part := range chunks {
			action := p.OnResponseBodyChunk(context.Background(), stream, &policy.StreamBody{Chunk: []byte(part)}, nil)
			_, stopped := action.(policy.TerminateResponseChunk)
			if stopped != (i == len(chunks)-1) {
				t.Fatalf("split %q, chunk %d: unexpected action %#v", chunks, i, action)
			}
		}
	}
}
