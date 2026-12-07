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
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// WriteFileIfChangedFromWriter generates a regular file with bounded memory.
// Identical contents preserve the destination's timestamp. Changed contents are
// renamed into place atomically, and generation errors leave the old file intact.
func WriteFileIfChangedFromWriter(filename string, perm os.FileMode, write func(io.Writer) error) error {
	dir := filepath.Dir(filename)
	if err := os.MkdirAll(dir, 0777); err != nil {
		return err
	}
	if info, err := os.Lstat(filename); err == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("cannot replace non-regular output %q", filename)
		}
	} else if !os.IsNotExist(err) {
		return err
	}

	// A private directory permits creating the output with the caller's mode
	// and normal umask, on the same filesystem as the atomic rename target.
	tmpDir, err := os.MkdirTemp(dir, "."+filepath.Base(filename)+".tmp-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)
	tmpName := filepath.Join(tmpDir, "output")
	file, err := os.OpenFile(tmpName, os.O_CREATE|os.O_EXCL|os.O_WRONLY, perm)
	if err != nil {
		return err
	}
	defer file.Close()
	w := bufio.NewWriterSize(file, 256*1024)
	if err := write(w); err != nil {
		return err
	}
	if err := w.Flush(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}

	if old, err := os.Stat(filename); err == nil {
		generated, err := os.Stat(tmpName)
		if err != nil {
			return err
		}
		if old.Size() == generated.Size() {
			same, err := sameFileContents(filename, tmpName)
			if err != nil {
				return err
			}
			if same {
				return nil
			}
		}
		if err := os.Chmod(tmpName, old.Mode().Perm()); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	return os.Rename(tmpName, filename)
}

func sameFileContents(first, second string) (bool, error) {
	a, err := os.Open(first)
	if err != nil {
		return false, err
	}
	defer a.Close()
	b, err := os.Open(second)
	if err != nil {
		return false, err
	}
	defer b.Close()
	left, right := make([]byte, 64*1024), make([]byte, 64*1024)
	for {
		n, ae := io.ReadFull(a, left)
		m, be := io.ReadFull(b, right)
		if ae != nil && ae != io.EOF && ae != io.ErrUnexpectedEOF {
			return false, ae
		}
		if be != nil && be != io.EOF && be != io.ErrUnexpectedEOF {
			return false, be
		}
		if n != m || !bytes.Equal(left[:n], right[:m]) {
			return false, nil
		}
		if ae != nil || be != nil {
			return ae == be, nil
		}
	}
}
