package room

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	"io"
	"strings"
)

// PR is the managed CLI vocabulary. Translate only schema fields, never
// operation IDs, authored text, saved requests or platform identity values.
func writeManagedCodeJSON(out io.Writer, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	// Keep receipt and guidance first, including on large status responses.
	var buf bytes.Buffer
	d := jsontext.NewDecoder(bytes.NewReader(data))
	enc := jsontext.NewEncoder(&buf)
	for {
		kind, index := d.StackIndex(d.StackDepth())
		tok, err := d.ReadToken()
		if err == io.EOF {
			return writeOutput(out, buf.Bytes())
		}
		if err != nil {
			return err
		}
		if kind == jsontext.KindBeginObject && tok.Kind() == jsontext.KindString {
			if index%2 == 0 {
				switch key := tok.String(); key {
				case "review_request_id", "review_snapshot", "review_id", "code_reviews", "code_review_observation", "reviews", "review_links", "review_binding", "review":
					// Keys inside the receipt map are opaque operation IDs.
					if d.StackPointer().Parent().LastToken() != "finish_receipts" {
						tok = jsontext.String(strings.Replace(key, "review", "pr", 1))
					}
				}
			} else {
				switch tok.String() {
				case "enter_review":
					if d.StackPointer().LastToken() == "action" {
						tok = jsontext.String("handoff")
					}
				case "awaiting_review":
					if field := d.StackPointer().LastToken(); field == "phase" || field == "stage" {
						tok = jsontext.String("pr_handed_off")
					}
				}
			}
		}
		if err := enc.WriteToken(tok); err != nil {
			return err
		}
	}
}

// Accept prior CLI inputs on replay. Convert before strict decoding so both
// spellings resolve to the same durable intent, never two competing values.
func normalizePRField(data json.RawMessage, alias, original string) (json.RawMessage, error) {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(data, &obj); err != nil {
		return nil, err
	}
	value, ok := obj[alias]
	if !ok {
		return data, nil
	}
	for k := range obj {
		if strings.EqualFold(k, original) {
			return nil, invalidField(alias, "Use only "+alias+" for this field.")
		}
	}
	obj[original] = value
	delete(obj, alias)
	return json.Marshal(obj)
}
