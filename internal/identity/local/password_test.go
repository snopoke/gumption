package local

import (
	"bytes"
	"crypto/rand"
	"errors"
	"strings"
	"testing"
	"time"
)

// Known answers from an independent argon2id implementation (argon2-cffi
// 25.1, the reference C library), so a different KDF stored under an
// "$argon2id$" label fails:
//
//	hash_secret(b"correct horse battery", bytes(range(16)), time_cost=2,
//	    memory_cost=64, parallelism=1, hash_len=32, type=Type.ID)
const (
	knownHash     = "$argon2id$v=19$m=64,t=2,p=1$AAECAwQFBgcICQoLDA0ODw$i0MJLdYED1AUyMj9wE8eFagFfvBZX2zS1hGTybaRzIw"
	foreignHash   = "$argon2id$v=19$m=128,t=3,p=2$c2FsdHNhbHRzYWx0c2FsdA$Pp1KUKlQI11uma3kDcFUeaUGSABh5uN9r2qmbW/Ebek"
	knownPassword = "correct horse battery"
)

func TestArgon2idKnownAnswer(t *testing.T) {
	salt := make([]byte, saltLen)
	for i := range salt {
		salt[i] = byte(i)
	}
	got, err := hashPassword(knownPassword, Params{Memory: 64, Time: 2, Threads: 1}, bytes.NewReader(salt))
	if err != nil {
		t.Fatal(err)
	}
	if got != knownHash {
		t.Errorf("hash = %s\nwant   %s (argon2-cffi)", got, knownHash)
	}
	// A hash made elsewhere, with other parameters (m=128, t=3, p=2,
	// salt "saltsaltsaltsalt"), verifies with the parameters it names.
	if ok, err := verifyPassword(knownPassword, foreignHash); !ok || err != nil {
		t.Errorf("argon2-cffi hash does not verify: %v %v", ok, err)
	}
	if ok, err := verifyPassword(knownPassword+"!", foreignHash); ok || err != nil {
		t.Errorf("wrong password verified against the argon2-cffi hash: %v %v", ok, err)
	}
}

func TestDefaultParams(t *testing.T) {
	h, err := hashPassword(pw, DefaultParams, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Errorf("hash = %q, want OWASP's minimum argon2id parameters", h)
	}
	if ok, verr := verifyPassword(pw, h); !ok || verr != nil {
		t.Errorf("verify: %v %v", ok, verr)
	}
	if ok, verr := verifyPassword(pw+"x", h); ok || verr != nil {
		t.Errorf("wrong password verified: %v %v", ok, verr)
	}
	s := New(newMemStore())
	if s.params != DefaultParams || s.ttl != DefaultSessionTTL || DefaultSessionTTL != 14*24*time.Hour {
		t.Errorf("New defaults: %+v", s)
	}
	if ok, verr := verifyPassword("gumption dummy password", s.dummyHash); !ok || verr != nil {
		t.Errorf("the dummy hash is not a valid argon2id hash: %v %v", ok, verr)
	}
}

func TestParseHashRejectsMalformed(t *testing.T) {
	good, err := hashPassword(pw, cheap, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(good, "$")
	salt, key := parts[4], parts[5]
	for _, h := range []string{
		"",
		"plain",
		"$argon2i$v=19$m=64,t=1,p=1$" + salt + "$" + key,
		"$argon2id$v=16$m=64,t=1,p=1$" + salt + "$" + key,
		"$argon2id$v=x$m=64,t=1,p=1$" + salt + "$" + key,
		"$argon2id$v=19$m=64,t=1$" + salt + "$" + key,
		"$argon2id$v=19$m=0,t=1,p=1$" + salt + "$" + key,
		"$argon2id$v=19$m=2000000,t=1,p=1$" + salt + "$" + key,
		"$argon2id$v=19$m=64,t=0,p=1$" + salt + "$" + key,
		"$argon2id$v=19$m=64,t=99,p=1$" + salt + "$" + key,
		"$argon2id$v=19$m=64,t=1,p=0$" + salt + "$" + key,
		"$argon2id$v=19$m=64,t=1,p=1$!!$" + key,
		"$argon2id$v=19$m=64,t=1,p=1$AAAA$" + key,
		"$argon2id$v=19$m=64,t=1,p=1$" + salt + "$AAAA",
		"$argon2id$v=19$m=64,t=1,p=1$" + salt + "$" + key + "$extra",
		"x$argon2id$v=19$m=64,t=1,p=1$" + salt + "$" + key,
	} {
		if _, err := verifyPassword(pw, h); !errors.Is(err, errMalformedHash) {
			t.Errorf("verify(%q) = %v, want errMalformedHash", h, err)
		}
	}
}
