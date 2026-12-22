// Package linkkey is CoreShift's own key for links and subscription bodies
// that a provider encrypts so that only CoreShift opens them: the
// coreshift://crypt/… link and an age-encrypted body such as Remnawave's
// responseModifications.encryption makes.
//
// The secret identities (age X25519, AGE-SECRET-KEY-1…, and hybrid
// post-quantum, AGE-SECRET-KEY-PQ-1…) are never in the repository: the
// release scripts put them into the build with
//
//	-ldflags "-X coreshift/engine/internal/linkkey.identities=KEY1,KEY2"
//
// from the owner's file (packaging/linkkey.ps1). A build without them still
// works; it says plainly that it cannot open such links.
//
// This is not strong protection: whoever has the program can take the key
// out of it. It keeps a link from being read or passed on by chance; what
// really stops a shared subscription is the panel's device limit (HWID).
package linkkey

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
	"sync"

	"filippo.io/age"
	"filippo.io/age/armor"
)

// identities is set at build time (see above): the secret identities, one
// or more, separated by commas.
var identities string

const (
	// LinkPrefix starts a coreshift://crypt/<data> link; data is the
	// base64url, without padding, of the age ciphertext (binary) of the
	// subscription URL.
	LinkPrefix = "coreshift://crypt/"
	// ArmorHeader starts an ASCII-armored age file.
	ArmorHeader = "-----BEGIN AGE ENCRYPTED FILE-----"
)

var (
	// ErrNoKey: the build carries no key.
	ErrNoKey = errors.New("this build of CoreShift cannot open encrypted links and subscriptions: it has no key for them")
	// ErrWrongKey: the data is age-encrypted, to someone else.
	ErrWrongKey = errors.New("the subscription is encrypted with a key that this build of CoreShift does not have")
	// ErrDamaged: not what it should be.
	ErrDamaged = errors.New("the encrypted data is damaged or is not made for CoreShift")
	// ErrTooLarge: the plain text is larger than the limit.
	ErrTooLarge = errors.New("the decrypted data is larger than allowed")
)

var (
	mu     sync.Mutex
	cached struct {
		raw string
		ids []age.Identity
		err error
	}
)

// Identities returns the identities of the build. With none it returns
// ErrNoKey.
func Identities() ([]age.Identity, error) {
	mu.Lock()
	defer mu.Unlock()
	if cached.raw != identities || (cached.ids == nil && cached.err == nil) {
		cached.raw = identities
		cached.ids, cached.err = parse(identities)
	}
	return cached.ids, cached.err
}

func parse(raw string) ([]age.Identity, error) {
	var ids []age.Identity
	for _, f := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ';' || r == ' ' || r == '\n' || r == '\r' || r == '\t' }) {
		var id age.Identity
		var err error
		switch {
		case strings.HasPrefix(f, "AGE-SECRET-KEY-PQ-1"):
			id, err = age.ParseHybridIdentity(f)
		case strings.HasPrefix(f, "AGE-SECRET-KEY-1"):
			id, err = age.ParseX25519Identity(f)
		default:
			err = errors.New("unknown kind of key")
		}
		if err != nil {
			// Nothing of the key itself in the message.
			return nil, errors.New("the key built into CoreShift is damaged")
		}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return nil, ErrNoKey
	}
	return ids, nil
}

// Available reports whether this build has a key.
func Available() bool {
	ids, _ := Identities()
	return len(ids) > 0
}

// Testing is what SetForTest needs of *testing.T, so that this package
// does not import "testing" into the program.
type Testing interface {
	Helper()
	Cleanup(func())
}

// SetForTest puts raw (identities separated by commas) in place of the
// build's key until the test ends. Tests use a key made in the test.
func SetForTest(t Testing, raw string) {
	t.Helper()
	mu.Lock()
	old := identities
	identities = raw
	mu.Unlock()
	t.Cleanup(func() {
		mu.Lock()
		identities = old
		mu.Unlock()
	})
}

// IsLink reports a coreshift://crypt/ link.
func IsLink(s string) bool {
	s = strings.TrimSpace(s)
	return len(s) >= len(LinkPrefix) && strings.EqualFold(s[:len(LinkPrefix)], LinkPrefix)
}

// IsArmored reports an ASCII-armored age body.
func IsArmored(body []byte) bool {
	b := bytes.TrimPrefix(body, []byte("\xef\xbb\xbf"))
	b = bytes.TrimLeft(b, " \t\r\n")
	return bytes.HasPrefix(b, []byte(ArmorHeader))
}

// maxLink bounds a link: a hybrid ciphertext of a long URL is under 3 KB.
const maxLink = 16 << 10

// DecryptLink returns the subscription URL a coreshift://crypt/ link holds.
// Errors never carry the link or the URL.
func DecryptLink(link string) (string, error) {
	link = strings.TrimSpace(link)
	if !IsLink(link) {
		return "", ErrDamaged
	}
	data := strings.TrimRight(strings.TrimSpace(link[len(LinkPrefix):]), "=")
	// A link pasted from a message may come with a "#name" or a line break.
	if i := strings.IndexAny(data, "#?\r\n \t"); i >= 0 {
		data = data[:i]
	}
	if data == "" || len(data) > maxLink {
		return "", ErrDamaged
	}
	raw, err := base64.RawURLEncoding.DecodeString(data)
	if err != nil {
		return "", ErrDamaged
	}
	ids, err := Identities()
	if err != nil {
		return "", err
	}
	plain, err := decrypt(bytes.NewReader(raw), ids, 4<<10)
	if err != nil {
		return "", err
	}
	u := strings.TrimSpace(string(plain))
	if !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://") || strings.ContainsAny(u, " \r\n\t") {
		return "", ErrDamaged
	}
	if p, err := url.Parse(u); err != nil || p.Host == "" {
		return "", ErrDamaged
	}
	return u, nil
}

// DecryptArmored decrypts an ASCII-armored age body; the plain text may be
// up to limit bytes.
func DecryptArmored(body []byte, limit int) ([]byte, error) {
	ids, err := Identities()
	if err != nil {
		return nil, err
	}
	b := bytes.TrimPrefix(body, []byte("\xef\xbb\xbf"))
	return decrypt(armor.NewReader(bytes.NewReader(bytes.TrimSpace(b))), ids, limit)
}

func decrypt(src io.Reader, ids []age.Identity, limit int) ([]byte, error) {
	r, err := age.Decrypt(src, ids...)
	if err != nil {
		var nm *age.NoIdentityMatchError
		if errors.As(err, &nm) {
			return nil, ErrWrongKey
		}
		return nil, ErrDamaged
	}
	plain, err := io.ReadAll(io.LimitReader(r, int64(limit)+1))
	if err != nil {
		return nil, ErrDamaged
	}
	if len(plain) > limit {
		return nil, ErrTooLarge
	}
	return plain, nil
}

// ParseRecipient reads a public key, age1… or age1pq1….
func ParseRecipient(s string) (age.Recipient, error) {
	s = strings.TrimSpace(s)
	switch {
	case strings.HasPrefix(s, "age1pq1"):
		return age.ParseHybridRecipient(s)
	case strings.HasPrefix(s, "age1"):
		return age.ParseX25519Recipient(s)
	}
	return nil, fmt.Errorf("not a public key of age: %q", s)
}

// Encrypt encrypts plain to the recipient (one: age does not mix classic
// and post-quantum keys in one file).
func Encrypt(plain []byte, recipient string, armored bool) ([]byte, error) {
	rc, err := ParseRecipient(recipient)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	var dst io.Writer = &out
	var aw io.WriteCloser
	if armored {
		aw = armor.NewWriter(&out)
		dst = aw
	}
	w, err := age.Encrypt(dst, rc)
	if err != nil {
		return nil, err
	}
	if _, err := w.Write(plain); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	if aw != nil {
		if err := aw.Close(); err != nil {
			return nil, err
		}
	}
	return out.Bytes(), nil
}

// MakeLink makes the coreshift://crypt/ link of subscription URL rawURL.
func MakeLink(rawURL, recipient string) (string, error) {
	rawURL = strings.TrimSpace(rawURL)
	if !strings.HasPrefix(rawURL, "https://") && !strings.HasPrefix(rawURL, "http://") || strings.ContainsAny(rawURL, " \r\n\t") {
		return "", errors.New("a subscription URL starts with https:// or http:// and has no spaces")
	}
	ct, err := Encrypt([]byte(rawURL), recipient, false)
	if err != nil {
		return "", err
	}
	return LinkPrefix + base64.RawURLEncoding.EncodeToString(ct), nil
}
