package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// loneImageRefusal is OpenCode Go's word for a tool result whose output is
// one image and no text beside it (#9361), in the envelope it answers
// with: 400 validation_error.
const loneImageRefusal = `{"error":{"message":"OpenCode Go: Validation failed: input/1/output: must be string; input/1/output: must be array; input/1/output: must match a schema in anyOf","type":"validation_error"}}`

// loneImageUpstream is OpenCode Go's Responses API: a tool result whose
// output is one image and no text to read with it is turned away in its
// own words; anything else is answered.
type loneImageUpstream struct {
	mu     sync.Mutex
	inputs [][]map[string]any
}

func (u *loneImageUpstream) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	var q struct {
		Input []map[string]any `json:"input"`
	}
	json.Unmarshal(body, &q)
	u.mu.Lock()
	u.inputs = append(u.inputs, q.Input)
	u.mu.Unlock()
	for _, it := range q.Input {
		kind, _ := it["type"].(string)
		if kind != "function_call_output" && kind != "custom_tool_call_output" {
			continue
		}
		if loneImageOnly(it["output"]) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			io.WriteString(w, loneImageRefusal)
			return
		}
	}
	w.Header().Set("Content-Type", "text/event-stream")
	io.WriteString(w, sse(
		`data: {"type":"response.created","response":{"id":"resp_ocgo","status":"in_progress"}}`,
		`data: {"type":"response.output_text.delta","item_id":"m1","output_index":0,"content_index":0,"delta":"done"}`,
		`data: {"type":"response.output_item.done","output_index":0,"item":{"type":"message","id":"m1","role":"assistant","content":[{"type":"output_text","text":"done"}]}}`,
		`data: {"type":"response.completed","response":{"id":"resp_ocgo","status":"completed","output":[],"usage":{"input_tokens":5,"output_tokens":2}}}`))
}

// loneImageOnly is the vendor's rule, written here rather than taken from
// the code under test: output is a list of one input_image, with only
// blank input_text beside it.
func loneImageOnly(output any) bool {
	parts, ok := output.([]any)
	if !ok {
		return false
	}
	images := 0
	for _, part := range parts {
		p, _ := part.(map[string]any)
		switch p["type"] {
		case "input_image":
			images++
		case "input_text":
			text, _ := p["text"].(string)
			if strings.TrimSpace(text) != "" {
				return false
			}
		default:
			return false
		}
	}
	return images == 1
}

func (u *loneImageUpstream) asked() (n int, last []map[string]any) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if len(u.inputs) == 0 {
		return 0, nil
	}
	return len(u.inputs), u.inputs[len(u.inputs)-1]
}

// toolOutputAt is the output of the first function_call_output in input,
// as the element at i, for a check of what went upstream.
func toolOutputAt(input []map[string]any, i int) map[string]any {
	for _, it := range input {
		if it["type"] == "function_call_output" || it["type"] == "custom_tool_call_output" {
			if parts, ok := it["output"].([]any); ok && i < len(parts) {
				out, _ := parts[i].(map[string]any)
				return out
			}
		}
	}
	return nil
}

func loneImageProvider(t *testing.T, u *loneImageUpstream) *Server {
	t.Helper()
	fresh(t)
	srv := httptest.NewServer(u)
	t.Cleanup(srv.Close)
	if err := provider.Save(provider.Provider{ID: "opencode-go", Name: "OpenCode Go", Key: "k", Models: []string{"subq-savant-1.4-free"}, Responses: srv.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	return New()
}

// loneImageTurn is a conversation Codex sends back on a later turn: a
// call and its result, the result one screenshot and nothing else.
const loneImageTurn = `{"type":"message","role":"user","content":[{"type":"input_text","text":"take a screenshot"}]},
  {"type":"function_call","call_id":"c1","name":"screenshot","arguments":"{}"},
  {"type":"function_call_output","call_id":"c1","output":[{"type":"input_image","detail":"auto","image_url":"data:image/png;base64,iVBORw0KGgo="}]}`

// TestLoneImageOutputRetriedOnResponses (#9361, OpenCode Go): a tool result
// whose output is one image and no text is turned away as neither a string
// nor a list of text. It is asked once more with a line of text before the
// image, the image kept, and from then on sent that way at once.
func TestLoneImageOutputRetriedOnResponses(t *testing.T) {
	up := &loneImageUpstream{}
	s := loneImageProvider(t, up)
	req := `{"model":"opencode-go/subq-savant-1.4-free","stream":true,"store":false,"tools":[{"type":"function","name":"screenshot","parameters":{"type":"object"}}],"input":[` + loneImageTurn + `]}`
	code, b := postTo(t, s, "/v1/responses", req)
	if code != 200 || !strings.Contains(b, "done") {
		t.Fatalf("%d %s", code, b)
	}
	n, last := up.asked()
	if n != 2 {
		t.Fatalf("asked %d times, want the refusal and once more", n)
	}
	if lead := toolOutputAt(last, 0); lead["type"] != "input_text" || strings.TrimSpace(lead["text"].(string)) == "" {
		t.Fatalf("output led by %v, want a line of text", lead)
	}
	image := toolOutputAt(last, 1)
	if image["type"] != "input_image" || image["image_url"] != "data:image/png;base64,iVBORw0KGgo=" {
		t.Fatalf("image sent as %v", image)
	}
	if code, b := postTo(t, s, "/v1/responses", req); code != 200 {
		t.Fatalf("again: %d %s", code, b)
	}
	if n, _ := up.asked(); n != 3 {
		t.Fatalf("asked %d times in all, want the second request taken at once", n)
	}
	if lead := toolOutputAt(lastOutput(t, up), 0); lead["type"] != "input_text" {
		t.Fatalf("second request led by %v, want a line of text", lead)
	}
}

func lastOutput(t *testing.T, u *loneImageUpstream) []map[string]any {
	t.Helper()
	_, last := u.asked()
	return last
}

// TestLoneImageOutputRetriedOnTranslatedResponses (#9361): the same tool
// result translated from Claude Code's messages, magpie building the
// function_call_output with the image alone, on OpenCode Go's Responses
// API.
func TestLoneImageOutputRetriedOnTranslatedResponses(t *testing.T) {
	up := &loneImageUpstream{}
	s := loneImageProvider(t, up)
	req := `{"model":"opencode-go/subq-savant-1.4-free","max_tokens":100,"stream":true,"messages":[
	  {"role":"user","content":"take a screenshot"},
	  {"role":"assistant","content":[{"type":"tool_use","id":"toolu_1","name":"screenshot","input":{}}]},
	  {"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_1","content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"iVBORw0KGgo="}}]}]}]}`
	code, b := postTo(t, s, "/v1/messages", req)
	if code != 200 || !strings.Contains(b, "done") {
		t.Fatalf("%d %s", code, b)
	}
	n, last := up.asked()
	if n != 2 {
		t.Fatalf("asked %d times, want the refusal and once more", n)
	}
	if lead := toolOutputAt(last, 0); lead["type"] != "input_text" || strings.TrimSpace(lead["text"].(string)) == "" {
		t.Fatalf("output led by %v, want a line of text", lead)
	}
	if image := toolOutputAt(last, 1); image["type"] != "input_image" {
		t.Fatalf("image sent as %v", image)
	}
	if code, b := postTo(t, s, "/v1/messages", req); code != 200 {
		t.Fatalf("again: %d %s", code, b)
	}
	if n, _ := up.asked(); n != 3 {
		t.Fatalf("asked %d times in all, want the second request taken at once", n)
	}
}

func TestRefusedLoneImageOutput(t *testing.T) {
	for _, c := range []struct {
		status int
		body   string
		want   bool
	}{
		{400, loneImageRefusal, true},
		{422, `{"error":{"message":"input[3].output: must be array"}}`, true},
		{400, `{"error":{"message":"Validation failed: input/12/output: must match a schema in anyOf"}}`, true},
		{400, `{"detail":[{"loc":["body","input",3,"output"],"msg":"MUST BE STRING"}]}`, false},
		{500, loneImageRefusal, false},
		{400, `{"error":{"message":"input/3/output: unknown field"}}`, false},
		{400, `{"error":{"message":"max_output_tokens must be a positive integer"}}`, false},
		{400, `{"error":{"message":"input/3/output:` + strings.Repeat("x", 300) + ` must be string"}}`, false},
	} {
		if got := refusedLoneImageOutput(c.status, []byte(c.body)); got != c.want {
			t.Errorf("%d %s: %v, want %v", c.status, c.body, got, c.want)
		}
	}
}

func TestWithLoneImageOutputNote(t *testing.T) {
	image := `{"type":"input_image","detail":"auto","image_url":"data:image/png;base64,iVBORw0KGgo="}`
	blank := `{"type":"input_text","text":" "}`
	for _, c := range []struct {
		name, output string
		leads        bool
	}{
		{"one image", `[` + image + `]`, true},
		{"blank text and one image", `[{"type":"input_text","text":""},` + image + `]`, true},
		{"whitespace text and one image", `[` + blank + `,` + image + `]`, true},
		{"two images", `[` + image + `,` + image + `]`, false},
		{"text and one image", `[{"type":"input_text","text":"here"},` + image + `]`, false},
		{"image and text", `[` + image + `,{"type":"input_text","text":"here"}]`, false},
		{"blank text and two images", `[` + blank + `,` + image + `,` + image + `]`, false},
		{"a file", `[{"type":"input_file","file_id":"f1"},` + image + `]`, false},
		{"no image", `[{"type":"input_text","text":""}]`, false},
		{"a string", `"main.go"`, false},
	} {
		body := `{"model":"m","input":[{"type":"message","role":"user","content":"hi"},{"type":"function_call","call_id":"c1","name":"shot","arguments":"{}"},{"type":"function_call_output","call_id":"c1","output":` + c.output + `}]}`
		got := string(withLoneImageOutputNote([]byte(body)))
		var q struct {
			Input []struct {
				Type   string          `json:"type"`
				CallID string          `json:"call_id"`
				Output json.RawMessage `json:"output"`
			} `json:"input"`
		}
		if err := json.Unmarshal([]byte(got), &q); err != nil {
			t.Fatalf("%s: %s", c.name, got)
		}
		output := string(q.Input[2].Output)
		led := strings.HasPrefix(output, `[{"type":"input_text","text":"Image attached."},`)
		if led != c.leads {
			t.Errorf("%s: output %s, want led %v", c.name, output, c.leads)
		}
		if !c.leads && got != body {
			t.Errorf("%s: unchanged body became %s", c.name, got)
		}
		if c.leads && q.Input[2].CallID != "c1" {
			t.Errorf("%s: call_id lost: %s", c.name, got)
		}
	}
}

func TestWithLoneImageOutputNoteCustomTool(t *testing.T) {
	body := `{"model":"m","input":[{"type":"custom_tool_call_output","call_id":"c9","output":[{"type":"input_image","image_url":"data:image/png;base64,iVBORw0KGgo="}]}]}`
	got := string(withLoneImageOutputNote([]byte(body)))
	if !strings.Contains(got, `{"type":"input_text","text":"Image attached."}`) || !strings.Contains(got, `"call_id":"c9"`) {
		t.Fatalf("got %s", got)
	}
}

// Everything else goes byte for byte: images a message carries, no image
// at all, input that isn't a list, and a body that isn't JSON.
func TestWithLoneImageOutputNoteLeavesOthers(t *testing.T) {
	for _, b := range []string{
		`{"model":"m","input":[{"type":"message","role":"user","content":[{"type":"input_image","image_url":"data:image/png;base64,iVBORw0KGgo="}]}]}`,
		`{"model":"m","input":[{"type":"function_call_output","call_id":"c1","output":"main.go"}]}`,
		`{"model":"m","input":"hi"}`,
		`{not json`,
	} {
		if got := string(withLoneImageOutputNote([]byte(b))); got != b {
			t.Errorf("%s\nbecame %s", b, got)
		}
	}
}
