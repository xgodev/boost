package password

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/xgodev/boost/model/errors"
	"golang.org/x/crypto/scrypt"
)

// scrypt cost of a new hash: N=2^15, r=8, p=1, as RFC 7914 suggests for
// interactive logins.
const (
	costN  = 1 << 15
	costR  = 8
	costP  = 1
	keyLen = 32
	salt   = 16
)

// Hash returns the hash of password as the users config takes it:
// scrypt$<N>$<r>$<p>$<salt>$<key>, salt and key in base64.
func Hash(password string) string {
	s := make([]byte, salt)
	_, _ = rand.Read(s) // intentional: crypto/rand does not fail
	return hash(password, s, costN, costR, costP)
}

func hash(password string, s []byte, n, r, p int) string {
	k, _ := scrypt.Key([]byte(password), s, n, r, p, keyLen) // intentional: the parameters were checked by parse or are the constants above
	b64 := base64.RawStdEncoding.EncodeToString
	return fmt.Sprintf("scrypt$%d$%d$%d$%s$%s", n, r, p, b64(s), b64(k))
}

// digest is a parsed hash.
type digest struct {
	n, r, p int
	salt    []byte
	key     []byte
}

func parse(h string) (*digest, error) {
	parts := strings.Split(h, "$")
	if len(parts) != 6 || parts[0] != "scrypt" {
		return nil, errors.NotValidf("not a scrypt$N$r$p$salt$key hash")
	}
	var d digest
	var err error
	ints := []*int{&d.n, &d.r, &d.p}
	for i, p := range ints {
		if *p, err = strconv.Atoi(parts[i+1]); err != nil {
			return nil, errors.NotValidf("bad scrypt cost %q", parts[i+1])
		}
	}
	if d.n <= 1 || d.n&(d.n-1) != 0 || d.r <= 0 || d.p <= 0 || d.r*d.p >= 1<<30 {
		return nil, errors.NotValidf("bad scrypt cost N=%d r=%d p=%d", d.n, d.r, d.p)
	}
	if d.salt, err = base64.RawStdEncoding.DecodeString(parts[4]); err != nil || len(d.salt) == 0 {
		return nil, errors.NotValidf("bad scrypt salt")
	}
	if d.key, err = base64.RawStdEncoding.DecodeString(parts[5]); err != nil || len(d.key) == 0 {
		return nil, errors.NotValidf("bad scrypt key")
	}
	return &d, nil
}

// matches reports whether password is the one d was made from, in constant time.
func (d *digest) matches(password string) bool {
	k, _ := scrypt.Key([]byte(password), d.salt, d.n, d.r, d.p, len(d.key)) // intentional: parse checked the parameters
	return subtle.ConstantTimeCompare(k, d.key) == 1
}

var (
	dummyOnce sync.Once
	dummy     *digest
)

// decoy is checked for an unknown email, so it takes as long as a known one.
func decoy() *digest {
	dummyOnce.Do(func() {
		dummy, _ = parse(Hash("decoy")) // intentional: Hash makes a valid hash
	})
	return dummy
}
