package audioassets

import (
	"encoding/binary"
	"math"
	"math/rand"
	"os"
	"path/filepath"
)

// BuiltinSound is the transition sound the program makes by itself.
const BuiltinSound = "builtin-whoosh.wav"

// AddBuiltin writes the generated sound next to the other effects. Like any file it is not used until the
// owner confirms it, so no sound appears in a video by itself.
func AddBuiltin(root string) (string, error) {
	path := filepath.Join(root, "data", "assets", "sfx", BuiltinSound)
	if st, err := os.Stat(path); err == nil && st.Size() > 0 {
		return BuiltinSound, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(path+".part", whoosh(), 0o600); err != nil {
		return "", err
	}
	return BuiltinSound, os.Rename(path+".part", path)
}

// whoosh is a soft half-second sweep of filtered noise as a mono WAV. The bytes are always the same.
func whoosh() []byte {
	const rate, n = 48000, 24000
	noise := rand.New(rand.NewSource(7))
	out := make([]float64, n)
	low, band, top := 0.0, 0.0, 0.0
	for i := range out {
		shape := math.Pow(math.Sin(math.Pi*float64(i)/n), 2)
		cutoff := 2 * math.Sin(math.Pi*(300+3800*shape)/rate)
		low += cutoff * band
		band += cutoff * (noise.NormFloat64() - low - 0.7*band)
		out[i] = band * shape
		top = max(top, math.Abs(out[i]))
	}
	raw := make([]byte, 0, 44+2*n)
	raw = append(raw, "RIFF"...)
	raw = binary.LittleEndian.AppendUint32(raw, 36+2*n)
	raw = append(raw, "WAVEfmt "...)
	raw = binary.LittleEndian.AppendUint32(raw, 16)
	raw = binary.LittleEndian.AppendUint16(raw, 1)
	raw = binary.LittleEndian.AppendUint16(raw, 1)
	raw = binary.LittleEndian.AppendUint32(raw, rate)
	raw = binary.LittleEndian.AppendUint32(raw, 2*rate)
	raw = binary.LittleEndian.AppendUint16(raw, 2)
	raw = binary.LittleEndian.AppendUint16(raw, 16)
	raw = append(raw, "data"...)
	raw = binary.LittleEndian.AppendUint32(raw, 2*n)
	for _, v := range out {
		raw = binary.LittleEndian.AppendUint16(raw, uint16(int16(v*0.7/top*32767)))
	}
	return raw
}
