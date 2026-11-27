// Package secret wipes key material held in memory once it is no longer needed.
//
// Wiping shortens how long a secret stays readable in process memory; it is not
// a guarantee. The garbage collector may already have copied a buffer, strings
// cannot be wiped, and encoders keep their own buffers.
package secret

import (
	"crypto/ecdsa"
	"math/big"
)

// Int overwrites value's words in place, then sets it to zero. Zeroing alone is
// not enough: big.Int keeps the old words in its backing array.
func Int(value *big.Int) {
	if value == nil {
		return
	}
	clear(value.Bits())
	value.SetInt64(0)
}

// ECDSA wipes the private scalar D of key. For secp256k1 keys (go-ethereum)
// D is the only long-lived copy: go-ethereum copies it into a buffer it zeroes
// itself when signing. For NIST curves Go's crypto/ecdsa also caches its own
// copy of the key, which this cannot reach.
func ECDSA(key *ecdsa.PrivateKey) {
	if key == nil {
		return
	}
	//lint:ignore SA1019 the deprecated field is the only place the scalar lives; no API zeroes it.
	Int(key.D)
}
