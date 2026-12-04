package datastore

import (
	"fmt"
	"sync/atomic"
	"testing"
)

func newBenchService(b *testing.B) *Service {
	b.Helper()
	s, err := NewService(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = s.Flush() })
	return s
}

func populateBenchDatastore(b *testing.B, s *Service, name string, n int) {
	b.Helper()
	for i := 0; i < n; i++ {
		if _, err := s.AddKey(name, "bench", fmt.Sprintf("key-%d", i), fmt.Sprintf("value-%d", i), ""); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkAddKey(b *testing.B) {
	s := newBenchService(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := s.AddKey("app", "bench", fmt.Sprintf("key-%d", i), fmt.Sprintf("value-%d", i), ""); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkAddKeyParallel(b *testing.B) {
	s := newBenchService(b)
	var ctr int64
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			n := atomic.AddInt64(&ctr, 1)
			if _, err := s.AddKey("app", "bench", fmt.Sprintf("key-%d", n), fmt.Sprintf("value-%d", n), ""); err != nil {
				b.Error(err)
				return
			}
		}
	})
}

func BenchmarkAddKeyWithID(b *testing.B) {
	s := newBenchService(b)
	if _, err := s.AddKey("app", "bench", "key-0", "value-0", "fixed-id"); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := s.AddKey("app", "bench", "key-0", fmt.Sprintf("value-%d", i), "fixed-id"); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkGetKey(b *testing.B) {
	for _, n := range []int{10, 100, 1000} {
		b.Run(fmt.Sprintf("records-%d", n), func(b *testing.B) {
			s := newBenchService(b)
			populateBenchDatastore(b, s, "app", n)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := s.GetKey("app", "bench", "key-0"); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkGetDatastore(b *testing.B) {
	for _, n := range []int{10, 100, 1000} {
		b.Run(fmt.Sprintf("records-%d", n), func(b *testing.B) {
			s := newBenchService(b)
			populateBenchDatastore(b, s, "app", n)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := s.GetDatastore("app", "bench"); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkGetKeys(b *testing.B) {
	for _, n := range []int{10, 100, 1000} {
		b.Run(fmt.Sprintf("records-%d", n), func(b *testing.B) {
			s := newBenchService(b)
			populateBenchDatastore(b, s, "app", n)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := s.GetKeys("app", "bench"); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkGetKeysParallel(b *testing.B) {
	s := newBenchService(b)
	populateBenchDatastore(b, s, "app", 100)
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			if _, err := s.GetKeys("app", "bench"); err != nil {
				b.Error(err)
				return
			}
		}
	})
}

func BenchmarkGetRules(b *testing.B) {
	s := newBenchService(b)
	populateBenchDatastore(b, s, "app", 100)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := s.GetRules("app", "bench"); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkDeleteKey(b *testing.B) {
	for _, n := range []int{10, 100, 1000} {
		b.Run(fmt.Sprintf("records-%d", n), func(b *testing.B) {
			s := newBenchService(b)
			populateBenchDatastore(b, s, "app", n)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := s.DeleteKey("app", "bench", "missing"); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkUpdateKey(b *testing.B) {
	for _, n := range []int{10, 100, 1000} {
		b.Run(fmt.Sprintf("records-%d", n), func(b *testing.B) {
			s := newBenchService(b)
			populateBenchDatastore(b, s, "app", n)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := s.UpdateKey("app", "bench", "key-0", fmt.Sprintf("value-%d", i)); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkSetupDatastore(b *testing.B) {
	s := newBenchService(b)
	rules := Rules{KeyUnique: true, ValueUnique: true, KeyValueUnique: true}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := s.SetupDatastore("app", "bench", rules); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkFlush(b *testing.B) {
	for _, n := range []int{10, 100, 1000} {
		b.Run(fmt.Sprintf("records-%d", n), func(b *testing.B) {
			s := newBenchService(b)
			populateBenchDatastore(b, s, "app", n)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := s.UpdateKey("app", "bench", "key-0", fmt.Sprintf("value-%d", i)); err != nil {
					b.Fatal(err)
				}
				if err := s.Flush(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
