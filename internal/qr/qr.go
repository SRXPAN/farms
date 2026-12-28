// Package qr draws a short text as a QR code: byte mode, versions 1–6, error correction level M (ISO/IEC 18004).
package qr

import "errors"

// ErrTooLong is returned for a text longer than 106 bytes.
var ErrTooLong = errors.New("текст задовгий для QR-коду")

// spec describes one version: the blocks, the data and correction bytes of a block, the middle of the alignment mark.
type spec struct{ blocks, data, ecc, align int }

var specs = []spec{{1, 16, 10, 0}, {1, 28, 16, 18}, {1, 44, 26, 22}, {2, 32, 18, 26}, {2, 43, 24, 30}, {4, 27, 16, 34}}

// Encode returns the rows of the code, true for a dark module. The quiet zone around it is up to the drawing.
func Encode(text string) ([][]bool, error) {
	for i, sp := range specs {
		if len(text)+2 <= sp.blocks*sp.data { // the mode, the length and the end take one and a half bytes
			g := newGrid(17+4*(i+1), sp.align)
			g.fill(interleave(pack(text, sp.blocks*sp.data), sp))
			return g.masked(), nil
		}
	}
	return nil, ErrTooLong
}

// pack writes the mode (4 bits), the length (8 bits), the text and the padding.
func pack(text string, size int) []byte {
	out := make([]byte, 0, size)
	out = append(out, 0x40|byte(len(text)>>4), byte(len(text)<<4))
	for i := range len(text) {
		out[len(out)-1] |= text[i] >> 4
		out = append(out, text[i]<<4)
	}
	for pad := byte(0xEC); len(out) < size; pad ^= 0xEC ^ 0x11 {
		out = append(out, pad)
	}
	return out
}

func interleave(data []byte, sp spec) []byte {
	var out []byte
	ecc := make([][]byte, sp.blocks)
	for b := range ecc {
		ecc[b] = remainder(data[b*sp.data:(b+1)*sp.data], sp.ecc)
	}
	for i := range sp.data {
		for b := range sp.blocks {
			out = append(out, data[b*sp.data+i])
		}
	}
	for i := range sp.ecc {
		for b := range sp.blocks {
			out = append(out, ecc[b][i])
		}
	}
	return out
}

// times multiplies in GF(256) with the polynomial 0x11D.
func times(a, b byte) byte {
	var out byte
	for ; b > 0; b >>= 1 {
		if b&1 == 1 {
			out ^= a
		}
		high := a & 0x80
		a <<= 1
		if high != 0 {
			a ^= 0x1D
		}
	}
	return out
}

// remainder is the Reed–Solomon correction of one block.
func remainder(data []byte, n int) []byte {
	gen := make([]byte, n) // without the leading 1
	gen[n-1] = 1
	root := byte(1)
	for range n {
		for j := range n {
			gen[j] = times(gen[j], root)
			if j+1 < n {
				gen[j] ^= gen[j+1]
			}
		}
		root = times(root, 2)
	}
	out := make([]byte, n)
	for _, b := range data {
		lead := b ^ out[0]
		copy(out, out[1:])
		out[n-1] = 0
		for j := range n {
			out[j] ^= times(gen[j], lead)
		}
	}
	return out
}

type grid struct {
	size        int
	dark, fixed [][]bool // fixed modules belong to the marks and are never masked
}

func square(n int) [][]bool {
	out := make([][]bool, n)
	for i := range out {
		out[i] = make([]bool, n)
	}
	return out
}

func newGrid(size, align int) *grid {
	g := &grid{size: size, dark: square(size), fixed: square(size)}
	for i := range size { // the timing lines
		g.set(6, i, i%2 == 0)
		g.set(i, 6, i%2 == 0)
	}
	for _, at := range [][2]int{{3, 3}, {3, size - 4}, {size - 4, 3}} { // the three corners with their light edge
		g.mark(at[0], at[1], 4)
	}
	if align > 0 {
		g.mark(align, align, 2)
	}
	g.format(0)
	return g
}

func (g *grid) set(row, col int, dark bool) {
	g.dark[row][col], g.fixed[row][col] = dark, true
}

func (g *grid) mark(row, col, reach int) {
	for y := -reach; y <= reach; y++ {
		for x := -reach; x <= reach; x++ {
			if r, c := row+y, col+x; r >= 0 && c >= 0 && r < g.size && c < g.size {
				ring := max(y, -y, x, -x)
				g.set(r, c, ring != 4 && (reach == 4 && ring != 2 || reach == 2 && ring != 1))
			}
		}
	}
}

// format writes the level M and the mask twice.
func (g *grid) format(mask int) {
	rest := mask // the bits of level M are 00
	for range 10 {
		rest = rest<<1 ^ rest>>9*0x537
	}
	bits := (mask<<10 | rest) ^ 0x5412
	bit := func(i int) bool { return bits>>i&1 == 1 }
	n := g.size
	for i := range 6 {
		g.set(i, 8, bit(i))
		g.set(8, 5-i, bit(9+i))
	}
	g.set(7, 8, bit(6))
	g.set(8, 8, bit(7))
	g.set(8, 7, bit(8))
	for i := range 8 {
		g.set(8, n-1-i, bit(i))
	}
	for i := 8; i < 15; i++ {
		g.set(n-15+i, 8, bit(i))
	}
	g.set(n-8, 8, true)
}

// fill lays the bits in two-column stripes from the right, up and down in turn.
func (g *grid) fill(data []byte) {
	i := 0
	for right := g.size - 1; right > 0; right -= 2 {
		if right == 6 {
			right = 5
		}
		for step := range g.size {
			row := step
			if (right+1)&2 == 0 {
				row = g.size - 1 - step
			}
			for _, col := range []int{right, right - 1} {
				if !g.fixed[row][col] && i < len(data)*8 {
					g.dark[row][col] = data[i/8]>>(7-i%8)&1 == 1
					i++
				}
			}
		}
	}
}

var masks = []func(r, c int) bool{
	func(r, c int) bool { return (r+c)%2 == 0 }, func(r, c int) bool { return r%2 == 0 },
	func(r, c int) bool { return c%3 == 0 }, func(r, c int) bool { return (r+c)%3 == 0 },
	func(r, c int) bool { return (r/2+c/3)%2 == 0 }, func(r, c int) bool { return r*c%2+r*c%3 == 0 },
	func(r, c int) bool { return (r*c%2+r*c%3)%2 == 0 }, func(r, c int) bool { return ((r+c)%2+r*c%3)%2 == 0 },
}

// masked picks the pattern that is the easiest to read.
func (g *grid) masked() [][]bool {
	var best [][]bool
	low := -1
	for mask, flip := range masks {
		g.format(mask)
		out := square(g.size)
		for r := range out {
			for c := range out[r] {
				out[r][c] = g.dark[r][c] != (!g.fixed[r][c] && flip(r, c))
			}
		}
		if p := penalty(out); low < 0 || p < low {
			best, low = out, p
		}
	}
	return best
}

// penalty follows the four rules of the standard: long lines, solid squares, false corners and an uneven balance.
func penalty(m [][]bool) int {
	n, total, dark := len(m), 0, 0
	at := func(r, c int, turned bool) bool {
		if turned {
			return m[c][r]
		}
		return m[r][c]
	}
	for _, turned := range []bool{false, true} {
		for r := range n {
			run, last := 0, 0
			for c := range n {
				if v := at(r, c, turned); c > 0 && v == at(r, c-1, turned) {
					run++
				} else {
					run = 1
				}
				if run == 5 {
					total += 3
				} else if run > 5 {
					total++
				}
				last = last<<1&0x7FF | map[bool]int{true: 1}[at(r, c, turned)]
				if c >= 10 && (last == 0b10111010000 || last == 0b00001011101) {
					total += 40
				}
			}
		}
	}
	for r := range n {
		for c := range n {
			if m[r][c] {
				dark++
			}
			if r > 0 && c > 0 && m[r][c] == m[r-1][c] && m[r][c] == m[r][c-1] && m[r][c] == m[r-1][c-1] {
				total += 3
			}
		}
	}
	away := dark*20 - n*n*10
	return total + max(away, -away)/(n*n)*10
}
