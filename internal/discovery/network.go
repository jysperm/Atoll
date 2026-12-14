package discovery

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math"
	"net"
	"slices"
	"strings"

	"golang.org/x/net/publicsuffix"
)

// Network is what instances have to agree on to find each other's posts: an
// embedding model, the division of its space into cells, and how many cells a
// post goes into. Changing any of it makes another network, so an instance can
// be in several at once while one replaces another.
type Network struct {
	// ID is a hash of the model's name, Copies and Cells.
	ID     string
	Model  string
	Copies int
	// Cells holds the unit vector at the centre of each cell.
	Cells [][]float32
	// Trained is the month the cells are from, for people to tell networks
	// apart by.
	Trained string
}

func NewNetwork(model string, copies int, cells [][]float32) *Network {
	h := sha256.New()
	h.Write([]byte(model))
	binary.Write(h, binary.LittleEndian, uint32(copies))
	for _, c := range cells {
		for _, x := range c {
			h.Write([]byte{byte(int8(math.Round(float64(x) * 127)))})
		}
	}
	return &Network{ID: hex.EncodeToString(h.Sum(nil))[:16], Model: model, Copies: copies, Cells: cells}
}

// String describes the network, for logs.
func (n *Network) String() string {
	return fmt.Sprintf("%s (%s, %d cells, %s)", n.ID, n.Model, len(n.Cells), n.Trained)
}

// nearest returns the n cells closest to a vector, closest first.
func (n *Network) nearest(v Vector, count int) []int {
	scores := make([]float32, len(n.Cells))
	order := make([]int, len(n.Cells))
	for i, c := range n.Cells {
		order[i] = i
		for j, x := range c {
			scores[i] += x * float32(v[j])
		}
	}
	slices.SortStableFunc(order, func(a, b int) int {
		switch {
		case scores[a] > scores[b]:
			return -1
		case scores[a] < scores[b]:
			return 1
		}
		return 0
	})
	return order[:min(count, len(order))]
}

// Vector is a unit vector with each component scaled to an int8. The loss does
// not change which posts are found, and it is a quarter of the size.
type Vector []int8

func Quantize(v []float32) Vector {
	var sum float64
	for _, x := range v {
		sum += float64(x) * float64(x)
	}
	out := make(Vector, len(v))
	if sum == 0 {
		return out
	}
	scale := 127 / math.Sqrt(sum)
	for i, x := range v {
		out[i] = int8(math.Round(float64(x) * scale))
	}
	return out
}

func (v Vector) bytes() []byte {
	b := make([]byte, len(v))
	for i, x := range v {
		b[i] = byte(x)
	}
	return b
}

func vectorFrom(b []byte) Vector {
	v := make(Vector, len(b))
	for i, x := range b {
		v[i] = int8(x)
	}
	return v
}

// similarity is the cosine of the angle between two vectors.
func similarity(a, b Vector) float64 {
	if len(a) != len(b) {
		return -1
	}
	var dot, na, nb int
	for i := range a {
		x, y := int(a[i]), int(b[i])
		dot += x * y
		na += x * x
		nb += y * y
	}
	if na == 0 || nb == 0 {
		return -1
	}
	return float64(dot) / math.Sqrt(float64(na)*float64(nb))
}

// Key is a position in the space that domains and cells share. A cell is kept
// by the domains closest to it.
type Key [sha256.Size]byte

func (k Key) String() string { return hex.EncodeToString(k[:]) }

func parseKey(s string) (k Key, ok bool) {
	b, err := hex.DecodeString(s)
	if err != nil || len(b) != len(k) {
		return k, false
	}
	return Key(b), true
}

func domainKey(domain string) Key { return sha256.Sum256([]byte("node:" + domain)) }

// cellKey leaves the network out, so that a cell keeps its keepers, and they
// the vectors they computed, when a retrained network takes over its number.
func cellKey(cell int) Key {
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], uint32(cell))
	return sha256.Sum256(append([]byte("cell:"), b[:]...))
}

// closer compares two keys by their XOR distance to k.
func (k Key) closer(a, b Key) int {
	for i := range k {
		x, y := a[i]^k[i], b[i]^k[i]
		if x != y {
			return int(x) - int(y)
		}
	}
	return 0
}

// sharedBits is the length of the common prefix of two keys.
func (k Key) sharedBits(other Key) int {
	for i := range k {
		if x := k[i] ^ other[i]; x != 0 {
			n := i * 8
			for x&0x80 == 0 {
				x <<= 1
				n++
			}
			return n
		}
	}
	return len(k) * 8
}

// site is the part of a domain that has to be registered. Subdomains cost
// nothing, so whatever is limited per author is limited per site.
func site(domain string) string {
	host := domain
	if h, _, err := net.SplitHostPort(domain); err == nil {
		host = h
	}
	s, err := publicsuffix.EffectiveTLDPlusOne(strings.TrimSuffix(host, "."))
	if err != nil {
		return domain
	}
	return s
}
