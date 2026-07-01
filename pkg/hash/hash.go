// Package hash wraps bcrypt for password hashing and verification. bcrypt is a
// deliberately slow, salted adaptive hash: it defends against offline brute
// force because the cost factor can be raised as hardware improves, and each
// hash embeds its own random salt so identical passwords never collide.
package hash

import "golang.org/x/crypto/bcrypt"

// DefaultCost balances security and login latency. bcrypt.DefaultCost is 10,
// meaning 2^10 key-expansion rounds per hash.
const DefaultCost = bcrypt.DefaultCost

// Password returns the bcrypt hash of the plaintext password.
func Password(plain string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(plain), DefaultCost)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// Verify reports whether plain matches the stored bcrypt hash. It runs in time
// proportional to the hash cost, which also mitigates timing attacks.
func Verify(hashed, plain string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hashed), []byte(plain)) == nil
}
