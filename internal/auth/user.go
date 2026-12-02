package auth

import (
	"sync"

	"arupa/internal/conf"
	"arupa/internal/errs"

	"golang.org/x/crypto/bcrypt"
)

// NewUser creates a new user with hashed password and saves it to the config file
func NewUser(name string, password string) error {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return errs.Wrap(errs.KindInternal, "auth.hash_failed", err, "failed to hash password")
	}

	return conf.Update(conf.Set(
		conf.JoinPath(string(conf.ConfigFieldUsers), name),
		string(hash),
	))
}

// VerifyPassword verifies a user's password against the stored hash
func VerifyPassword(name string, password string) bool {
	hashedPassword, exists := conf.GetUserPasswordHash(name)
	if !exists {
		// Spend the same bcrypt time as a real check so response time does
		// not reveal whether the user exists.
		_ = bcrypt.CompareHashAndPassword(dummyHash(), []byte(password))
		return false
	}

	err := bcrypt.CompareHashAndPassword([]byte(hashedPassword), []byte(password))
	return err == nil
}

var (
	dummyHashOnce  sync.Once
	dummyHashValue []byte
)

// dummyHash returns a bcrypt hash at the default cost, generated once.
func dummyHash() []byte {
	dummyHashOnce.Do(func() {
		dummyHashValue, _ = bcrypt.GenerateFromPassword([]byte("arupa-dummy-password"), bcrypt.DefaultCost)
	})
	return dummyHashValue
}
