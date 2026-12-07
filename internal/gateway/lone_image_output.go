package gateway

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/yetone/magpie/internal/lazyre"
)

// loneImageOutputRefusal is an upstream's Responses API turning away a
// tool result whose output is one image and no text beside it, which it
// reads as neither a string nor a list of text: OpenCode Go's
// "Validation failed: input/N/output: must be string; input/N/output: must
// be array; input/N/output: must match a schema in anyOf" (#9361). Its
// own /v1/responses and the one magpie translates Claude Code's messages
// to both answer it with 400 validation_error.
var loneImageOutputRefusalHead = lazyre.New(`(?i)input(?:\[\d+\]\.|[/.]\d+[/.])output`)

// loneImageOutputRefusalWords are what that validation says of the output
// it names, read within a short window after it.
var loneImageOutputRefusalWords = [][]byte{
	[]byte("must be string"),
	[]byte("must be array"),
	[]byte("anyof"),
}

// refusedLoneImageOutput is a 400 or 422 refusing a tool result's output
// for its one image and no text with it (loneImageOutputRefusalHead).
func refusedLoneImageOutput(status int, b []byte) bool {
	if !badRequest(status) {
		return false
	}
	w := bytes.ToLower(wordsOf(b))
	for _, at := range loneImageOutputRefusalHead.FindAllIndex(w, -1) {
		rest := w[at[1]:min(len(w), at[1]+200)]
		for _, words := range loneImageOutputRefusalWords {
			if bytes.Contains(rest, words) {
				return true
			}
		}
	}
	return false
}

// loneImageOutputRefused is how unfit remembers a provider turning away,
// for model, a tool result whose output is one image and nothing to read
// with it (withLoneImageOutputNote).
func loneImageOutputRefused(model string) string { return "lone image tool output\x00" + model }

// loneImageOutputNote leads an image that a tool result carries alone: an
// upstream that turns such a result away takes it once it has a line of
// text to read (OpenCode Go, #9361). It names neither magpie nor anything
// of the vendor's.
var loneImageOutputNote = json.RawMessage(`{"type":"input_text","text":"Image attached."}`)

// withLoneImageOutputNote is a Responses body whose function_call_output
// and custom_tool_call_output items lead an output of one image and no
// text with a line of text, for an upstream that turned such a result
// away (refusedLoneImageOutput). A body with none comes back as it is.
func withLoneImageOutputNote(body []byte) []byte {
	if !bodyHas(body, `"input_image"`) {
		return body
	}
	var q map[string]json.RawMessage
	if decodeJSONView(body, &q) != nil {
		return body
	}
	items, isList := inputList(q["input"])
	if !isList {
		return body
	}
	changed := false
	for i, raw := range items {
		var it map[string]json.RawMessage
		if decodeJSONView(raw, &it) != nil {
			continue
		}
		var kind string
		if decodeJSONView(it["type"], &kind) != nil || kind != "function_call_output" && kind != "custom_tool_call_output" {
			continue
		}
		out := trimJSON(it["output"])
		if len(out) == 0 || out[0] != '[' {
			continue
		}
		nb, ok := withLoneImageText(out)
		if !ok {
			continue
		}
		it["output"] = nb
		b, err := marshalJSON(it)
		if err != nil {
			continue
		}
		items[i] = b
		changed = true
	}
	if !changed {
		return body
	}
	q["input"], _ = marshalJSON(items)
	nb, err := marshalJSON(q)
	if err != nil {
		return body
	}
	return nb
}

// withLoneImageText is out, a valid JSON list, led by a line of text when
// it is one input_image and nothing else but blank input_text parts: the
// shape refusedLoneImageOutput refuses (#9361). ok is false for any other
// list, which goes as it came.
func withLoneImageText(out []byte) (json.RawMessage, bool) {
	parts := elementsOf(out)
	images := 0
	for _, part := range parts {
		var p struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		if decodeJSONView(part, &p) != nil {
			return nil, false
		}
		switch p.Type {
		case "input_image":
			images++
		case "input_text":
			if strings.TrimSpace(p.Text) != "" {
				return nil, false
			}
		default:
			return nil, false
		}
	}
	if images != 1 {
		return nil, false
	}
	kept := make([]json.RawMessage, 0, len(parts)+1)
	kept = append(kept, loneImageOutputNote)
	kept = append(kept, parts...)
	b, err := marshalJSON(kept)
	if err != nil {
		return nil, false
	}
	return b, true
}
