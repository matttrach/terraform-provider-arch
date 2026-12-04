// Copyright matttrach 2026

// Command pdftext extracts plain text from a PDF using only the Go standard library.
//
// It exists because common extractors (pdftotext, python, mdls) are not available
// in the nix dev shell. It was written for technical_blueprint.pdf, which is
// rendered with Skia Type3 fonts using 1-byte character codes, and it decodes text
// through each font's ToUnicode CMap.
//
// Usage (from the tools directory):
//
//	go run ./pdftext ../technical_blueprint.pdf > blueprint.txt
//
// Limitations: it handles uncompressed or Flate (zlib) encoded objects only (no
// object streams or xref streams), assumes 1-byte character codes in Tj/TJ hex
// strings, and inserts a newline on text-positioning operators instead of doing
// real layout analysis. Whitespace-only lines are dropped. Each page is prefixed
// with "=== PAGE".
package main

import (
	"bytes"
	"compress/zlib"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
)

var (
	objRe        = regexp.MustCompile(`(?s)(\d+) 0 obj\s*(.*?)endobj`)
	streamRe     = regexp.MustCompile(`(?s)stream\r?\n(.*)\r?\nendstream`)
	bfcharRe     = regexp.MustCompile(`(?s)beginbfchar(.*?)endbfchar`)
	bfcharPairRe = regexp.MustCompile(`<([0-9A-Fa-f]+)>\s*<([0-9A-Fa-f]+)>`)
	bfrangeRe    = regexp.MustCompile(`(?s)beginbfrange(.*?)endbfrange`)
	bfrangeTriRe = regexp.MustCompile(`<([0-9A-Fa-f]+)>\s*<([0-9A-Fa-f]+)>\s*<([0-9A-Fa-f]+)>`)
	toUnicodeRe  = regexp.MustCompile(`/ToUnicode (\d+) 0 R`)
	pageRe       = regexp.MustCompile(`/Type /Page\b`)
	contentsRe   = regexp.MustCompile(`/Contents (\d+) 0 R`)
	resourcesRe  = regexp.MustCompile(`/Resources (\d+) 0 R`)
	fontEntryRe  = regexp.MustCompile(`/(F\d+) (\d+) 0 R`)
	textOpRe     = regexp.MustCompile(`/(F\d+) [\d.]+ Tf|<([0-9A-Fa-f]*)>\s*Tj|\[((?s:.*?))\]\s*TJ|(T\*|Td|TD|ET)`)
	hexStringRe  = regexp.MustCompile(`<([0-9A-Fa-f]*)>`)
)

// decode returns the zlib-inflated stream contents of a PDF object body, or nil.
func decode(body []byte) []byte {
	m := streamRe.FindSubmatch(body)
	if m == nil {
		return nil
	}
	r, err := zlib.NewReader(bytes.NewReader(m[1]))
	if err != nil {
		return nil
	}
	s, _ := io.ReadAll(r)
	return s
}

// utf16HexToString converts a hex-encoded UTF-16BE string to a Go string.
func utf16HexToString(h []byte) string {
	b, _ := hex.DecodeString(string(h))
	var rs []rune
	for i := 0; i+1 < len(b); i += 2 {
		rs = append(rs, rune(uint16(b[i])<<8|uint16(b[i+1])))
	}
	return string(rs)
}

// parseCMap builds a character-code to text map from a ToUnicode CMap.
func parseCMap(s []byte) map[uint32]string {
	cm := map[uint32]string{}
	for _, blk := range bfcharRe.FindAllSubmatch(s, -1) {
		for _, p := range bfcharPairRe.FindAllSubmatch(blk[1], -1) {
			k, _ := strconv.ParseUint(string(p[1]), 16, 32)
			cm[uint32(k)] = utf16HexToString(p[2])
		}
	}
	for _, blk := range bfrangeRe.FindAllSubmatch(s, -1) {
		for _, p := range bfrangeTriRe.FindAllSubmatch(blk[1], -1) {
			lo, _ := strconv.ParseUint(string(p[1]), 16, 32)
			hi, _ := strconv.ParseUint(string(p[2]), 16, 32)
			start := []rune(utf16HexToString(p[3]))
			for i := lo; i <= hi && len(start) > 0; i++ {
				r := append([]rune{}, start...)
				r[len(r)-1] += rune(i - lo)
				cm[uint32(i)] = string(r)
			}
		}
	}
	return cm
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: pdftext <file.pdf>")
		os.Exit(2)
	}
	data, err := os.ReadFile(os.Args[1])
	if err != nil {
		fmt.Fprintf(os.Stderr, "pdftext: %v\n", err)
		os.Exit(1)
	}

	// Index all objects, preserving document order.
	objs := map[string][]byte{}
	var order []string
	for _, m := range objRe.FindAllSubmatch(data, -1) {
		objs[string(m[1])] = m[2]
		order = append(order, string(m[1]))
	}

	// Font object id -> ToUnicode CMap.
	fontCMap := map[string]map[uint32]string{}
	for id, b := range objs {
		if t := toUnicodeRe.FindSubmatch(b); t != nil {
			fontCMap[id] = parseCMap(decode(objs[string(t[1])]))
		}
	}

	for _, id := range order {
		b := objs[id]
		if !pageRe.Match(b) {
			continue
		}
		res := b
		if r := resourcesRe.FindSubmatch(b); r != nil {
			res = objs[string(r[1])]
		}
		fonts := map[string]map[uint32]string{}
		for _, f := range fontEntryRe.FindAllSubmatch(res, -1) {
			fonts[string(f[1])] = fontCMap[string(f[2])]
		}
		c := contentsRe.FindSubmatch(b)
		if c == nil {
			continue
		}
		content := decode(objs[string(c[1])])

		var cur map[uint32]string
		var out bytes.Buffer
		emit := func(h []byte) {
			for i := 0; i+2 <= len(h); i += 2 {
				k, _ := strconv.ParseUint(string(h[i:i+2]), 16, 32)
				out.WriteString(cur[uint32(k)])
			}
		}
		for _, t := range textOpRe.FindAllSubmatch(content, -1) {
			switch {
			case t[1] != nil: // font selection
				cur = fonts[string(t[1])]
			case t[2] != nil: // <hex> Tj
				emit(t[2])
			case t[3] != nil: // [ ... ] TJ
				for _, h := range hexStringRe.FindAllSubmatch(t[3], -1) {
					emit(h[1])
				}
			default: // positioning / end text
				out.WriteByte('\n')
			}
		}
		fmt.Println("=== PAGE")
		for _, line := range strings.Split(out.String(), "\n") {
			if strings.TrimSpace(line) != "" {
				fmt.Println(line)
			}
		}
	}
}
