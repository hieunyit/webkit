package auth

import (
	"bufio"
	"crypto/sha256"
	_ "embed"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"strings"
)

// Bloom is a plain Bloom filter over lower-cased passwords (double hashing over SHA-256).
type Bloom struct {
	bits []uint64
	m, k uint64
	n    uint64
}

func NewBloom(n int, fp float64) *Bloom {
	if n < 1 {
		n = 1
	}
	m := uint64(math.Ceil(-float64(n) * math.Log(fp) / (math.Ln2 * math.Ln2)))
	k := uint64(math.Max(1, math.Round(float64(m)/float64(n)*math.Ln2)))
	return &Bloom{bits: make([]uint64, (m+63)/64), m: m, k: k}
}

func (b *Bloom) idx(s string) (h1, h2 uint64) {
	d := sha256.Sum256([]byte(strings.ToLower(s)))
	return binary.BigEndian.Uint64(d[:8]), binary.BigEndian.Uint64(d[8:16]) | 1
}

func (b *Bloom) Add(s string) {
	b.n++
	h1, h2 := b.idx(s)
	for i := uint64(0); i < b.k; i++ {
		p := (h1 + i*h2) % b.m
		b.bits[p/64] |= 1 << (p % 64)
	}
}

func (b *Bloom) Test(s string) bool {
	h1, h2 := b.idx(s)
	for i := uint64(0); i < b.k; i++ {
		p := (h1 + i*h2) % b.m
		if b.bits[p/64]&(1<<(p%64)) == 0 {
			return false
		}
	}
	return true
}

// LoadBloom builds a filter from a newline-separated password list (e.g. a ~1M list supplied by the deployment).
func LoadBloom(r io.Reader, expected int) (*Bloom, error) {
	b := NewBloom(expected, 1e-6)
	return b, FillBloom(b, r)
}

// FillBloom adds every non-empty line of r to b.
func FillBloom(b *Bloom, r io.Reader) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 1<<16), 1<<20)
	for sc.Scan() {
		if l := strings.TrimSpace(sc.Text()); l != "" {
			b.Add(l)
		}
	}
	return sc.Err()
}

// Binary format (little endian): magic "WKBLM1\n\x00", m (uint64 bits), k (uint64 hashes), n (uint64 entries), then
// ceil(m/64) uint64 words. Built at development time by `go generate` (see gen.go / internal/genbloom).
var bloomMagic = [8]byte{'W', 'K', 'B', 'L', 'M', '1', '\n', 0}

// N is the number of entries the filter was built from (0 when unknown).
func (b *Bloom) N() uint64 { return b.n }

// WriteTo serialises the filter.
func (b *Bloom) WriteTo(w io.Writer) (int64, error) {
	bw := bufio.NewWriter(w)
	var total int64
	put := func(p []byte) error { n, err := bw.Write(p); total += int64(n); return err }
	if err := put(bloomMagic[:]); err != nil {
		return total, err
	}
	var buf [8]byte
	for _, v := range []uint64{b.m, b.k, b.n} {
		binary.LittleEndian.PutUint64(buf[:], v)
		if err := put(buf[:]); err != nil {
			return total, err
		}
	}
	for _, v := range b.bits {
		binary.LittleEndian.PutUint64(buf[:], v)
		if err := put(buf[:]); err != nil {
			return total, err
		}
	}
	return total, bw.Flush()
}

// ReadBloom parses the binary format written by WriteTo.
func ReadBloom(data []byte) (*Bloom, error) {
	if len(data) < 32 || [8]byte(data[:8]) != bloomMagic {
		return nil, errors.New("bloom: bad header")
	}
	m := binary.LittleEndian.Uint64(data[8:])
	k := binary.LittleEndian.Uint64(data[16:])
	n := binary.LittleEndian.Uint64(data[24:])
	words := (m + 63) / 64
	if m == 0 || k == 0 || k > 64 || uint64(len(data)-32) != words*8 {
		return nil, errors.New("bloom: corrupt")
	}
	b := &Bloom{bits: make([]uint64, words), m: m, k: k, n: n}
	for i := range b.bits {
		b.bits[i] = binary.LittleEndian.Uint64(data[32+i*8:])
	}
	return b, nil
}

//go:embed common_passwords.bloom
var commonPasswordsBloom []byte

// DefaultBloom is the embedded filter of ~1M common passwords (AUTH-03, SecLists xato-net-10-million-passwords-1000000,
// see common_passwords.SOURCE). If the embedded file is missing/corrupt it falls back to an empty filter (never network).
func DefaultBloom() *Bloom {
	if b, err := ReadBloom(commonPasswordsBloom); err == nil {
		return b
	}
	return NewBloom(1, 1e-6)
}
