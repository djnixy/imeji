package media

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestCleanExifUserComment(t *testing.T) {
	// UTF-16BE UNICODE header (AUTOMATIC1111 style)
	prompt := "masterpiece, best quality"
	buf := bytes.NewBufferString("UNICODE\x00")
	for _, r := range prompt {
		_ = binary.Write(buf, binary.BigEndian, uint16(r))
	}
	if got := CleanExifUserComment(buf.Bytes()); got != prompt {
		t.Fatalf("got %q, want %q", got, prompt)
	}

	// ASCII header
	ascii := append([]byte("ASCII\x00\x00\x00"), []byte("1girl, solo")...)
	if got := CleanExifUserComment(ascii); got != "1girl, solo" {
		t.Fatalf("got %q, want %q", got, "1girl, solo")
	}
}

func TestParsePNGTextChunk(t *testing.T) {
	data := append([]byte("parameters\x00"), []byte("a cute cat\nSteps: 20")...)
	got, ok := parsePNGTextChunk("tEXt", data)
	if !ok || got != "a cute cat\nSteps: 20" {
		t.Fatalf("got (%q, %v), want (%q, true)", got, ok, "a cute cat\nSteps: 20")
	}
}
