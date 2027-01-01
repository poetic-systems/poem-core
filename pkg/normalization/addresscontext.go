package normalization

import (
	"strings"

	"github.com/poetic-systems/poem-core/pkg/normalization/address/addresstypes"
)

// Demographics context keys read by the address normalization.
const (
	AddressCityKey   = "city"
	AddressRegionKey = "region"
	AddressPostalKey = "postal"
)

// AddressPartsContext returns the context for the value read from key. When key
// is numbered ("line.1"), the city, region and postal code are read with the same
// number ("city.1", "region.1", "postal.1"), so a second address is never read
// with the first address's parts. A numbered part that is missing stays missing;
// the unnumbered part is not used in its place. Other keys, and every key when
// key has no number, are read as written.
func AddressPartsContext(key string, cfn ContextFunc) ContextFunc {
	i := strings.LastIndexByte(key, '.')
	if i < 0 || !allDigits(key[i+1:]) {
		return cfn
	}
	suffix := key[i:]
	return func(k string) (string, bool) {
		switch k {
		case AddressCityKey, AddressRegionKey, AddressPostalKey:
			return cfn(k + suffix)
		}
		return cfn(k)
	}
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// contextualAddress adds WithContext to an address normalization so a bare
// street line can be normalized with the city, region and postal code from the
// demographics context, the same way placeholder checks read them.
type contextualAddress struct {
	addresstypes.AddressNormalization
}

// WithContext returns a Normalization for a street line. When the input has no
// last line of its own, the city, region and postal code are read from the context under
// AddressCityKey, AddressRegionKey and AddressPostalKey, the address is normalized
// as parts, and the normalized street line is returned. When the input already
// carries a last line it is normalized whole and the context is unused.
func (c *contextualAddress) WithContext(cfn ContextFunc) Normalization {
	return &Applicable{Fn: func(input string) (string, error) {
		parsed, err := c.ParseAddress(input)
		if err != nil {
			return "", err
		}
		if parsed.City != "" || parsed.Region != "" || parsed.Postal != "" {
			return c.Apply(input)
		}
		parsed.City, _ = cfn(AddressCityKey)
		parsed.Region, _ = cfn(AddressRegionKey)
		parsed.Postal, _ = cfn(AddressPostalKey)
		normalized, err := c.ApplyAddress(parsed)
		if err != nil {
			return "", err
		}
		return normalized.StreetLine(), nil
	}}
}
