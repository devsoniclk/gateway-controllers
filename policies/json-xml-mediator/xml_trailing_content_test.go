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

package jsonxmlmediation

import (
	"strings"
	"testing"
)

// xml.Decoder stops at the end of the first element, so a document carrying a second root
// element used to be converted from the first one alone and the rest silently dropped. The
// integration suite carries the scenario for this, tagged @known-issue.
func TestConvertXMLToJSONRejectsContentAfterTheRootElement(t *testing.T) {
	p := newConfiguredPolicy(t, configuredParams("json", "xml"))

	malformed := []struct {
		name string
		body string
	}{
		{"a second root element", `<order><sku>W-1</sku></order><order><sku>G-2</sku></order>`},
		{"text after the root element", `<order><sku>W-1</sku></order>trailing`},
		{"an unclosed element after the root", `<order><sku>W-1</sku></order><order>`},
		{"a DOCTYPE after the root", `<order><sku>W-1</sku></order><!DOCTYPE order SYSTEM "order.dtd">`},
		{"a whitespace-only CDATA section", `<order><sku>W-1</sku></order><![CDATA[   ]]>`},
		{"a space character reference", `<order><sku>W-1</sku></order>&#32;`},
		{"a tab character reference", `<order><sku>W-1</sku></order>&#x9;`},
		{"a non-XML whitespace rune", "<order><sku>W-1</sku></order>\u00a0"},
		{"a processing instruction that claims the reserved xml target", `<order><sku>W-1</sku></order><?xml version="1.0"?>`},
		{"a comment ending in a single hyphen", `<order><sku>W-1</sku></order><!-- done --->`},
	}

	for _, tc := range malformed {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := p.convertBetweenFormats([]byte(tc.body), upstreamPayloadFormatXML, upstreamPayloadFormatJSON)
			if err == nil {
				t.Fatalf("expected an error for %q, got none", tc.body)
			}
			if !strings.Contains(err.Error(), "failed to convert XML to JSON format") {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

// The check must not reject the whitespace and comments a well-formed document may carry
// around its root element.
func TestConvertXMLToJSONAcceptsWhitespaceAndCommentsAfterTheRoot(t *testing.T) {
	p := newConfiguredPolicy(t, configuredParams("json", "xml"))

	wellFormed := []struct {
		name string
		body string
	}{
		{"a trailing newline", "<order><sku>W-1</sku></order>\n"},
		{"indentation", "  <order><sku>W-1</sku></order>  \n\t"},
		{"a trailing comment", "<order><sku>W-1</sku></order><!-- done -->"},
		{"an XML declaration", "<?xml version=\"1.0\"?><order><sku>W-1</sku></order>"},
		{"a trailing processing instruction", "<order><sku>W-1</sku></order><?done processing?>"},
		{"a carriage return and a tab", "<order><sku>W-1</sku></order>\r\n\t"},
	}

	for _, tc := range wellFormed {
		t.Run(tc.name, func(t *testing.T) {
			out, _, err := p.convertBetweenFormats([]byte(tc.body), upstreamPayloadFormatXML, upstreamPayloadFormatJSON)
			if err != nil {
				t.Fatalf("expected %q to convert, got error: %v", tc.body, err)
			}
			if !strings.Contains(string(out), `"W-1"`) {
				t.Fatalf("expected the converted body to carry the sku, got %s", out)
			}
		})
	}
}
