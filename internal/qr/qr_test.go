package qr

import (
	"errors"
	"os"
	"strings"
	"testing"
)

// The standard gives this block as its example: "01234567" in version 1-M.
func TestCorrectionMatchesTheStandard(t *testing.T) {
	data := []byte{0x10, 0x20, 0x0C, 0x56, 0x61, 0x80, 0xEC, 0x11, 0xEC, 0x11, 0xEC, 0x11, 0xEC, 0x11, 0xEC, 0x11}
	want := []byte{0xA5, 0x24, 0xD4, 0xC1, 0xED, 0x36, 0xC7, 0x87, 0x2C, 0x55}
	if got := remainder(data, 10); string(got) != string(want) {
		t.Fatalf("% X", got)
	}
}

// read takes the text back out of the picture: the format, the mask, the order of the modules and of the blocks.
func read(t *testing.T, m [][]bool) string {
	t.Helper()
	n := len(m)
	sp := specs[(n-17)/4-1]
	bits := 0
	for i := range 8 {
		if m[8][n-1-i] {
			bits |= 1 << i
		}
	}
	for i := 8; i < 15; i++ {
		if m[n-15+i][8] {
			bits |= 1 << i
		}
	}
	mask := (bits ^ 0x5412) >> 10
	if mask > 7 {
		t.Fatal("рівень корекції не M")
	}
	g := newGrid(n, sp.align)
	var raw []byte
	count := 0
	for right := n - 1; right > 0; right -= 2 {
		if right == 6 {
			right = 5
		}
		for step := range n {
			row := step
			if (right+1)&2 == 0 {
				row = n - 1 - step
			}
			for _, col := range []int{right, right - 1} {
				if g.fixed[row][col] {
					continue
				}
				if count%8 == 0 {
					raw = append(raw, 0)
				}
				if m[row][col] != masks[mask](row, col) {
					raw[count/8] |= 1 << (7 - count%8)
				}
				count++
			}
		}
	}
	var data []byte
	for b := range sp.blocks {
		block := make([]byte, 0, sp.data)
		for i := range sp.data {
			block = append(block, raw[i*sp.blocks+b])
		}
		for i, want := range remainder(block, sp.ecc) {
			if raw[sp.blocks*sp.data+i*sp.blocks+b] != want {
				t.Fatal("корекція не збігається")
			}
		}
		data = append(data, block...)
	}
	size := int(data[0]&15)<<4 | int(data[1]>>4)
	out := make([]byte, size)
	for i := range out {
		out[i] = data[1+i]<<4 | data[2+i]>>4
	}
	return string(out)
}

func TestTextComesBack(t *testing.T) {
	for n := 1; n <= 106; n++ {
		text := strings.Repeat("https://t.me/farm_bot?start=Ab-_9", 4)[:n]
		m, err := Encode(text)
		if err != nil || read(t, m) != text {
			t.Fatal(n, err)
		}
	}
	if _, err := Encode(strings.Repeat("a", 107)); !errors.Is(err, ErrTooLong) {
		t.Fatal(err)
	}
}

// QR_OUT=<file> writes the rows of QR_TEXT for a check with an independent reader.
func TestDump(t *testing.T) {
	out := os.Getenv("QR_OUT")
	if out == "" {
		t.Skip()
	}
	m, err := Encode(os.Getenv("QR_TEXT"))
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, row := range m {
		for _, dark := range row {
			b.WriteByte("01"[map[bool]int{true: 1}[dark]])
		}
		b.WriteByte('\n')
	}
	if err := os.WriteFile(out, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
}
