package auth

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

func newBenchAuthService(b *testing.B, cost int) *Service {
	b.Helper()
	dir := b.TempDir()
	loginFile := filepath.Join(dir, "logins.json")
	hash, err := bcrypt.GenerateFromPassword([]byte("secret"), cost)
	if err != nil {
		b.Fatal(err)
	}
	data := fmt.Sprintf(`{"users":{"alice":"%s"}}`, hash)
	if err := os.WriteFile(loginFile, []byte(data), 0600); err != nil {
		b.Fatal(err)
	}
	svc, err := NewService(loginFile, filepath.Join(dir, "access_tokens"))
	if err != nil {
		b.Fatal(err)
	}
	return svc
}

func BenchmarkLogin(b *testing.B) {
	svc := newBenchAuthService(b, bcrypt.DefaultCost)
	if _, err := svc.Login("alice", "secret"); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := svc.Login("alice", "secret"); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkLoginInvalidCredentials(b *testing.B) {
	svc := newBenchAuthService(b, bcrypt.DefaultCost)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := svc.Login("alice", "wrong"); err != ErrInvalidCredentials {
			b.Fatalf("Login() error = %v, want ErrInvalidCredentials", err)
		}
	}
}

func BenchmarkWhoAmI(b *testing.B) {
	svc := newBenchAuthService(b, bcrypt.MinCost)
	token, err := svc.Login("alice", "secret")
	if err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := svc.WhoAmI(token); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkWhoAmIInvalid(b *testing.B) {
	svc := newBenchAuthService(b, bcrypt.MinCost)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := svc.WhoAmI("missing-token"); err != ErrInvalidToken {
			b.Fatalf("WhoAmI() error = %v, want ErrInvalidToken", err)
		}
	}
}

func BenchmarkAddUser(b *testing.B) {
	svc := newBenchAuthService(b, bcrypt.MinCost)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := svc.AddUser(fmt.Sprintf("user-%d", i), "secret"); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkBcryptCost(b *testing.B) {
	for _, cost := range []int{bcrypt.MinCost, bcrypt.DefaultCost} {
		b.Run(fmt.Sprintf("cost-%d", cost), func(b *testing.B) {
			hash, err := bcrypt.GenerateFromPassword([]byte("secret"), cost)
			if err != nil {
				b.Fatal(err)
			}
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if err := bcrypt.CompareHashAndPassword(hash, []byte("secret")); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
