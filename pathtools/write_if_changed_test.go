// Copyright 2026 The Android Open Source Project
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package pathtools

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWriteFileIfChangedFromWriter(t *testing.T) {
	large := strings.Repeat("build target: phony dependency\n", 20000)
	tests := []struct {
		name, old, generated string
		exists               bool
	}{
		{name: "new", generated: large},
		{name: "new empty"},
		{name: "unchanged", exists: true, old: large, generated: large},
		{name: "unchanged empty", exists: true},
		{name: "changed last byte", exists: true, old: large, generated: large[:len(large)-1] + "!"},
		{name: "shorter", exists: true, old: large, generated: "short\n"},
		{name: "longer", exists: true, old: "short\n", generated: large},
		{name: "empty replacement", exists: true, old: large},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			filename := filepath.Join(t.TempDir(), "nested", "result.mk")
			stamp := time.Unix(1700000000, 0)
			if tt.exists {
				if err := WriteFileIfChanged(filename, []byte(tt.old), 0640); err != nil {
					t.Fatal(err)
				}
				if err := os.Chmod(filename, 0640); err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(filename, stamp, stamp); err != nil {
					t.Fatal(err)
				}
			}
			err := WriteFileIfChangedFromWriter(filename, 0600, func(w io.Writer) error {
				_, err := io.WriteString(w, tt.generated)
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(filename)
			if err != nil || string(data) != tt.generated {
				t.Fatalf("generated contents differ: %v", err)
			}
			info, err := os.Stat(filename)
			if err != nil {
				t.Fatal(err)
			}
			if tt.exists && tt.old == tt.generated && !info.ModTime().Equal(stamp) {
				t.Fatal("identical contents changed the timestamp")
			}
			if tt.exists && tt.old != tt.generated && info.ModTime().Equal(stamp) {
				t.Fatal("changed contents did not update the timestamp")
			}
			wantMode := os.FileMode(0600)
			if tt.exists {
				wantMode = 0640
			}
			if info.Mode().Perm() != wantMode {
				t.Fatalf("mode: got %o, want %o", info.Mode().Perm(), wantMode)
			}
			assertNoWriteTemps(t, filename)
		})
	}
}

func TestWriteFileIfChangedFromWriterError(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "result.mk")
	if err := os.WriteFile(filename, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	want := errors.New("generation failed")
	err := WriteFileIfChangedFromWriter(filename, 0600, func(w io.Writer) error {
		io.WriteString(w, strings.Repeat("partial", 100000))
		return want
	})
	if !errors.Is(err, want) {
		t.Fatalf("got %v, want generation error", err)
	}
	data, err := os.ReadFile(filename)
	if err != nil || string(data) != "original" {
		t.Fatal("generation failure replaced the original file")
	}
	assertNoWriteTemps(t, filename)
}

func TestWriteFileIfChangedFromWriterRejectsNonRegular(t *testing.T) {
	for _, kind := range []string{"directory", "symlink"} {
		t.Run(kind, func(t *testing.T) {
			filename := filepath.Join(t.TempDir(), "result.mk")
			if kind == "directory" {
				if err := os.Mkdir(filename, 0700); err != nil {
					t.Fatal(err)
				}
			} else {
				target := filepath.Join(filepath.Dir(filename), "target.mk")
				if err := os.WriteFile(target, []byte("original"), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, filename); err != nil {
					t.Fatal(err)
				}
			}
			err := WriteFileIfChangedFromWriter(filename, 0600, func(io.Writer) error {
				t.Fatal("generator called for non-regular destination")
				return nil
			})
			if err == nil {
				t.Fatal("non-regular destination accepted")
			}
			assertNoWriteTemps(t, filename)
		})
	}
}

func assertNoWriteTemps(t *testing.T, filename string) {
	t.Helper()
	entries, err := os.ReadDir(filepath.Dir(filename))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "."+filepath.Base(filename)+".tmp-") {
			t.Fatal("temporary output was not cleaned up")
		}
	}
}

func BenchmarkGeneratedFileMemory(b *testing.B) {
	chunk := strings.Repeat("a", 8*1024)
	generate := func(w io.Writer) error {
		for i := 0; i < 1024; i++ {
			if _, err := io.WriteString(w, chunk); err != nil {
				return err
			}
		}
		return nil
	}
	for _, streamed := range []bool{false, true} {
		name := "buffered_8MiB"
		if streamed {
			name = "streamed_8MiB"
		}
		b.Run(name, func(b *testing.B) {
			filename := filepath.Join(b.TempDir(), "result.mk")
			if err := WriteFileIfChangedFromWriter(filename, 0600, generate); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				var err error
				if streamed {
					err = WriteFileIfChangedFromWriter(filename, 0600, generate)
				} else {
					var buffer bytes.Buffer
					err = generate(&buffer)
					if err == nil {
						err = WriteFileIfChanged(filename, buffer.Bytes(), 0600)
					}
				}
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
