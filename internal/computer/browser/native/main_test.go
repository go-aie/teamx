package main

import (
	"bytes"
	"encoding/binary"
	"strings"
	"testing"
)

func TestBrowserFrames(t *testing.T) {
	const stream = "{\"text\":\"输入\\n\"}\n{\"op\":\"read\"}\n"
	var wire, output bytes.Buffer
	if err := toChrome(strings.NewReader(stream), &wire); err != nil {
		t.Fatal(err)
	}
	if binary.NativeEndian.Uint32(wire.Bytes()) != uint32(strings.IndexByte(stream, '\n')) {
		t.Fatal("length must be in bytes")
	}
	if err := fromChrome(&wire, &output); err != nil || output.String() != stream {
		t.Fatalf("round trip %q, %v", output.String(), err)
	}
}

func TestBrowserRejectInvalidFrames(t *testing.T) {
	for _, data := range []string{"", "{", strings.Repeat(" ", maxFrame) + "{}"} {
		var out bytes.Buffer
		if err := toChrome(strings.NewReader(data+"\n"), &out); err == nil || out.Len() != 0 {
			t.Fatal("accepted invalid service frame")
		}
	}
	for _, n := range []uint32{0, 1, 2, maxFrame + 1} {
		var in, out bytes.Buffer
		binary.Write(&in, binary.NativeEndian, n)
		in.WriteByte('{')
		if err := fromChrome(&in, &out); err == nil || out.Len() != 0 {
			t.Fatalf("accepted invalid native frame of length %d", n)
		}
	}
}
