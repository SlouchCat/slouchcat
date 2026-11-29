package main

import (
	"errors"
	"io/fs"
	"testing"
)

// The memory limit of the Go runtime (review of stage 1a, S4): half of the container's limit when
// the operator set no GOMEMLIMIT; nothing without a container limit or below the floor.
func TestGoMemoryLimit(t *testing.T) {
	files := func(m map[string]string) func(string) ([]byte, error) {
		return func(name string) ([]byte, error) {
			if v, ok := m[name]; ok {
				return []byte(v), nil
			}
			return nil, fs.ErrNotExist
		}
	}
	noEnv := func(string) string { return "" }
	v2, v1 := cgroupMemoryFiles[0], cgroupMemoryFiles[1]
	for name, c := range map[string]struct {
		env   func(string) string
		files map[string]string
		want  int64
		from  string
	}{
		"cgroup v2":          {noEnv, map[string]string{v2: "4294967296\n"}, 2 << 30, v2},
		"cgroup v1":          {noEnv, map[string]string{v1: "2147483648\n"}, 1 << 30, v1},
		"v2 without a limit": {noEnv, map[string]string{v2: "max\n", v1: "2147483648\n"}, 0, ""},
		"v1 without a limit": {noEnv, map[string]string{v1: "9223372036854771712\n"}, 0, ""},
		"no cgroup":          {noEnv, nil, 0, ""},
		"below the floor":    {noEnv, map[string]string{v2: "268435456"}, 0, ""},
		"garbage":            {noEnv, map[string]string{v2: "lots"}, 0, ""},
		"operator's GOMEMLIMIT": {func(k string) string {
			if k == "GOMEMLIMIT" {
				return "1GiB"
			}
			return ""
		}, map[string]string{v2: "4294967296"}, 0, ""},
	} {
		got, from := goMemoryLimit(c.env, files(c.files))
		if got != c.want || from != c.from {
			t.Errorf("%s: %d from %q, want %d from %q", name, got, from, c.want, c.from)
		}
	}
	if _, err := files(nil)("x"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("the fake file system")
	}
}
