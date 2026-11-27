package secret

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"math/big"
	"testing"
)

func requireWiped(t *testing.T, value *big.Int, words []big.Word) {
	t.Helper()
	if value.Sign() != 0 {
		t.Fatal("value still non-zero")
	}
	for index, word := range words[:cap(words)] {
		if word != 0 {
			t.Fatalf("backing word %d survived the wipe", index)
		}
	}
}

func TestIntClearsBackingWords(t *testing.T) {
	value, _ := new(big.Int).SetString("fedcba9876543210fedcba9876543210fedcba9876543210", 16)
	words := value.Bits()
	Int(value)
	requireWiped(t, value, words)
	Int(nil)
}

func TestECDSAClearsScalar(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	//lint:ignore SA1019 the test inspects the scalar the wipe must clear.
	scalar := key.D
	words := scalar.Bits()
	ECDSA(key)
	requireWiped(t, scalar, words)
	ECDSA(nil)
}
