package subscription

import (
	"errors"
	"net/http"
	"regexp"
	"strings"

	"coreshift/engine/internal/linkkey"
)

// Open decrypts body when the panel sent it encrypted to CoreShift's key
// (an ASCII-armored age file: Remnawave's response encryption); sealed
// tells that it was. Any other body comes back as it is.
func Open(body []byte) (plain []byte, sealed bool, err error) {
	if !linkkey.IsArmored(body) {
		return body, false, nil
	}
	plain, err = linkkey.DecryptArmored(body, maxBodySize)
	if err != nil {
		switch {
		case errors.Is(err, linkkey.ErrNoKey), errors.Is(err, linkkey.ErrWrongKey), errors.Is(err, linkkey.ErrTooLarge):
			return nil, true, err
		}
		return nil, true, errors.New("the encrypted subscription could not be read: it is damaged")
	}
	return plain, true, nil
}

var hideLine = regexp.MustCompile(`(?im)^[ \t]*#[ \t]*hide-settings[ \t]*:[ \t]*(\S+)[ \t\r]*$`)

// HidesSettings reports a provider's request, as Happ has it, that the
// subscription's settings stay out of sight: a "hide-settings" header with
// 1 or true, or a "#hide-settings: 1" line in the body.
func HidesSettings(h http.Header, body []byte) bool {
	if truthy(h.Get("Hide-Settings")) {
		return true
	}
	if m := hideLine.FindSubmatch(body); m != nil && truthy(string(m[1])) {
		return true
	}
	// A list wrapped in base64 carries the line inside.
	if len(body) > 0 && body[0] != '#' && len(body) < maxBodySize {
		if dec, err := decodeBase64(strings.TrimSpace(string(body))); err == nil {
			if m := hideLine.FindSubmatch(dec); m != nil && truthy(string(m[1])) {
				return true
			}
		}
	}
	return false
}

func truthy(s string) bool {
	s = strings.ToLower(strings.TrimSpace(s))
	return s == "1" || s == "true"
}
