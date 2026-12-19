package media

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestCleanExifUserComment(t *testing.T) {
	// 1. UTF-16BE UNICODE header (AUTOMATIC1111 style)
	prompt := "masterpiece, best quality"
	buf := bytes.NewBufferString("UNICODE\x00")
	for _, r := range prompt {
		_ = binary.Write(buf, binary.BigEndian, uint16(r))
	}
	if got := CleanExifUserComment(buf.Bytes()); got != prompt {
		t.Fatalf("UTF-16BE got %q, want %q", got, prompt)
	}

	// 2. UTF-16LE with BOM
	bufLE := bytes.NewBufferString("UNICODE\x00\xFF\xFE")
	for _, r := range prompt {
		_ = binary.Write(bufLE, binary.LittleEndian, uint16(r))
	}
	if got := CleanExifUserComment(bufLE.Bytes()); got != prompt {
		t.Fatalf("UTF-16LE BOM got %q, want %q", got, prompt)
	}

	// 3. ASCII header
	ascii := append([]byte("ASCII\x00\x00\x00"), []byte("1girl, solo")...)
	if got := CleanExifUserComment(ascii); got != "1girl, solo" {
		t.Fatalf("ASCII got %q, want %q", got, "1girl, solo")
	}

	// 4. Undefined 8-zero header with trailing null bytes (previously wiped to empty!)
	undef := append([]byte{0, 0, 0, 0, 0, 0, 0, 0}, []byte("a cute cat\x00\x00")...)
	if got := CleanExifUserComment(undef); got != "a cute cat" {
		t.Fatalf("Undefined header got %q, want %q", got, "a cute cat")
	}
}

func TestParsePNGTextChunkAny(t *testing.T) {
	data := append([]byte("parameters\x00"), []byte("a cute cat\nSteps: 20")...)
	kw, got, ok := parsePNGTextChunkAny("tEXt", data)
	if !ok || kw != "parameters" || got != "a cute cat\nSteps: 20" {
		t.Fatalf("got (%q, %q, %v)", kw, got, ok)
	}
}
