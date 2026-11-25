package gateway

import (
	"errors"
	"io"
	"strings"
	"testing"
)

// A vendor packed two events' JSON onto one event's lines, with only a space
// between them (ZCode: "Unexpected non-whitespace character after JSON at
// position 83 (line 2 column 1)"). A client parsing a whole event's data as
// one JSON fails on the second object; a translated reply lost both.
const gluedBlocks = "event: content_block_start\n" +
	`data: {"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}} ` +
	`{"delta":{"text":"项目","type":"text_delta"},"index":1,"type":"content_block_delta"}` + "\n\n"

func TestSplitJSONData(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want []string
	}{
		{"one", `{"a":1}`, []string{`{"a":1}`}},
		{"a sentence", "Something went wrong. Try again.", []string{"Something went wrong. Try again."}},
		{"not closed", `{"a":1} {"b":`, []string{`{"a":1} {"b":`}},
		{"two, a space between", `{"a":1} {"b":2}`, []string{`{"a":1}`, `{"b":2}`}},
		{"two, a line between", "{\"a\":1}\n{\"b\":2}", []string{`{"a":1}`, `{"b":2}`}},
		{"two, nothing between", `{"a":1}{"b":2}`, []string{`{"a":1}`, `{"b":2}`}},
		{
			"three",
			`{"a":1}` + "\n" + `{"b":2}` + "\n" + `{"c":3}`,
			[]string{`{"a":1}`, `{"b":2}`, `{"c":3}`},
		},
		{
			"a brace in a string is no nesting",
			`{"text":"a }{ b","n":1} {"text":"}"}`,
			[]string{`{"text":"a }{ b","n":1}`, `{"text":"}"}`},
		},
		{
			"an escaped quote in a string",
			`{"text":"he said \"}\"","n":1} {"n":2}`,
			[]string{`{"text":"he said \"}\"","n":1}`, `{"n":2}`},
		},
		{"nested", `{"a":{"b":{}},"c":1} {"d":2}`, []string{`{"a":{"b":{}},"c":1}`, `{"d":2}`}},
		{"text after one object", `{"a":1} tail`, []string{`{"a":1} tail`}},
	}
	for _, c := range cases {
		got := splitJSONData(c.in)
		if len(got) != len(c.want) {
			t.Errorf("%s: %d pieces %q, want %d", c.name, len(got), got, len(c.want))
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("%s: piece %d %q, want %q", c.name, i, got[i], c.want[i])
			}
		}
	}
}

// readSSE hands each object of a glued event to fn on its own, under the
// event's name.
func TestReadSSESplitsGluedObjects(t *testing.T) {
	var events, data []string
	err := readSSE(strings.NewReader(gluedBlocks), func(event, d string) error {
		events = append(events, event)
		data = append(data, d)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(data) != 2 {
		t.Fatalf("%d events %q, want 2", len(data), data)
	}
	for i, d := range data {
		if events[i] != "content_block_start" {
			t.Errorf("event %d = %q, want the event's name on each", i, events[i])
		}
		if !strings.HasPrefix(strings.TrimSpace(d), "{") || !strings.HasSuffix(strings.TrimSpace(d), "}") {
			t.Errorf("piece %d %q is not one object", i, d)
		}
	}
	if !strings.Contains(data[1], "content_block_delta") {
		t.Errorf("second piece %q is not the delta", data[1])
	}
}

// The split keeps the order, and a failure in fn still stops the stream.
func TestReadSSESplitStopsOnError(t *testing.T) {
	var seen []string
	err := readSSE(strings.NewReader(`data: {"a":1} {"b":2}`+"\n\ndata: {\"c\":3}\n\n"), func(_, d string) error {
		seen = append(seen, d)
		if len(seen) == 2 {
			return io.ErrUnexpectedEOF
		}
		return nil
	})
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("err = %v, want io.ErrUnexpectedEOF", err)
	}
	if len(seen) != 2 || seen[0] != `{"a":1}` || seen[1] != `{"b":2}` {
		t.Fatalf("seen %q", seen)
	}
}

// gluedLines separates two events packed onto consecutive data lines, and
// leaves one alone, an event's own lines alone, and a blank line alone.
func TestGluedLinesSeparates(t *testing.T) {
	g := &gluedLines{}
	out := string(g.write([]byte("data: {\"a\":1}\ndata: {\"b\":2}\n\n")))
	if out != "data: {\"a\":1}\n\ndata: {\"b\":2}\n\n" {
		t.Errorf("%q", out)
	}
	g = &gluedLines{}
	one := "event: x\ndata: {\"a\":1}\n\n"
	if got := string(g.write([]byte(one))); got != one {
		t.Errorf("one event came out %q", got)
	}
	g = &gluedLines{}
	sentence := "data: something went wrong\ndata: {\"b\":2}\n\n"
	if got := string(g.write([]byte(sentence))); got != sentence {
		t.Errorf("a data line that isn't JSON: %q", got)
	}
}
