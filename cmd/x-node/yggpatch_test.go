package main

import (
	"bytes"
	"debug/elf"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestYggPeerTimeoutValue(t *testing.T) {
	cases := []struct {
		name    string
		content string
		want    int
		ok      bool
	}{
		{"json", `{"Peers": [], "PeerTimeout": 25}`, 25, true},
		{"json spaces", `{"PeerTimeout" : 7}`, 7, true},
		{"hjson", "PeerTimeout: 12\nPeers: []\n", 12, true},
		{"half an hour", `{"PeerTimeout": 1800}`, 1800, true},
		{"missing", `{"Peers": []}`, 0, false},
		{"out of range", `{"PeerTimeout": 3601}`, 0, false},
	}
	for _, test := range cases {
		value, ok := yggPeerTimeoutValue([]byte(test.content))
		if ok != test.ok || value != test.want {
			t.Errorf("%s: got (%d, %v), want (%d, %v)", test.name, value, ok, test.want, test.ok)
		}
	}
}

func TestSetYggPeerTimeoutReplaces(t *testing.T) {
	content := []byte("{\n  \"Peers\": [],\n  \"PeerTimeout\": 3,\n  \"Listen\": []\n}\n")
	next := setYggPeerTimeout(content, 30)
	want := "{\n  \"Peers\": [],\n  \"PeerTimeout\": 30,\n  \"Listen\": []\n}\n"
	if string(next) != want {
		t.Fatalf("got:\n%s\nwant:\n%s", next, want)
	}
}

func TestSetYggPeerTimeoutInserts(t *testing.T) {
	content := []byte("{\n  \"Peers\": []\n}\n")
	next := setYggPeerTimeout(content, 10)
	want := "{\n  \"Peers\": [],\n  \"PeerTimeout\": 10\n}\n"
	if string(next) != want {
		t.Fatalf("got:\n%s\nwant:\n%s", next, want)
	}
	if value, ok := yggPeerTimeoutValue(next); !ok || value != 10 {
		t.Fatalf("the inserted key does not read back: (%d, %v)", value, ok)
	}
}

func TestYggPatchSupportsKnownReleases(t *testing.T) {
	for _, version := range []string{"0.5.15", "0.5.16"} {
		if !yggPatchSupports(version) {
			t.Errorf("yggdrasil %s is not accepted", version)
		}
	}
	for _, version := range []string{"", "0.5.14", "0.6.0", "0.5.150"} {
		if yggPatchSupports(version) {
			t.Errorf("yggdrasil %q is accepted", version)
		}
	}
}

// TestYggPatchKeepOriginalReplacesOlderBackup covers the upgrade from one
// supported release to another: the backup has to become the original of the
// binary that is about to be patched, otherwise "revert" restores the old one.
func TestYggPatchKeepOriginalReplacesOlderBackup(t *testing.T) {
	dir := t.TempDir()
	yggPatchBackupPath = filepath.Join(dir, "yggdrasil.upstream")
	t.Cleanup(func() { yggPatchBackupPath = yggPatchBackup })

	old := []byte("original of 0.5.15")
	if err := os.WriteFile(yggPatchBackupPath, old, 0o755); err != nil {
		t.Fatal(err)
	}
	fresh := []byte("original of 0.5.16")
	if err := yggPatchKeepOriginal("/usr/bin/yggdrasil", fresh); err != nil {
		t.Fatalf("keep: %v", err)
	}
	got, err := os.ReadFile(yggPatchBackupPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, fresh) {
		t.Fatalf("backup was not refreshed: %q", got)
	}
	if err := yggPatchKeepOriginal("/usr/bin/yggdrasil", fresh); err != nil {
		t.Fatalf("keep again: %v", err)
	}
	got, err = os.ReadFile(yggPatchBackupPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, fresh) {
		t.Fatalf("backup changed: %q", got)
	}
}

// yggPatchCaveState reads the marker and the timeout straight from a file, so
// the test does not depend on the binary being runnable on this machine.
func yggPatchCaveState(t *testing.T, path string) (patched bool, seconds int) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	file, err := elf.NewFile(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	prog, err := yggPatchExecSegment(file)
	if err != nil {
		t.Fatalf("segment: %v", err)
	}
	cave, err := yggPatchCaveRange(raw, prog)
	if err != nil {
		t.Fatalf("cave: %v", err)
	}
	if !bytes.HasPrefix(raw[cave:cave+len(yggPatchMagic)], []byte(yggPatchMagic)) {
		return false, 0
	}
	ns := binary.LittleEndian.Uint64(raw[cave+yggPatchCaveValue:])
	return true, int(ns / uint64(time.Second))
}

// TestYggPatchRealBinary patches the official release binaries. The archives
// are not part of the repository, so the test reads them from the environment:
//
//	YGG_TEST_BINARY_AMD64=... YGG_TEST_BINARY_ARM64=... YGG_TEST_BINARY_ARM=... go test
func TestYggPatchRealBinary(t *testing.T) {
	cases := []struct {
		env  string
		arch string
	}{
		{"YGG_TEST_BINARY_AMD64", "amd64"},
		{"YGG_TEST_BINARY_ARM64", "arm64"},
		{"YGG_TEST_BINARY_ARM", "arm"},
	}
	for _, test := range cases {
		source := os.Getenv(test.env)
		if source == "" {
			t.Logf("%s is not set, skipping %s", test.env, test.arch)
			continue
		}
		t.Run(test.arch, func(t *testing.T) {
			dir := t.TempDir()
			bin := filepath.Join(dir, "yggdrasil")
			original, err := os.ReadFile(source)
			if err != nil {
				t.Fatalf("read %s: %v", source, err)
			}
			if err := os.WriteFile(bin, original, 0o755); err != nil {
				t.Fatalf("write %s: %v", bin, err)
			}
			yggPatchBackupPath = filepath.Join(dir, "yggdrasil.upstream")
			t.Cleanup(func() { yggPatchBackupPath = yggPatchBackup })

			if err := yggPatchApplyFile(bin, 25); err != nil {
				t.Fatalf("apply: %v", err)
			}
			if keep := os.Getenv("YGG_TEST_KEEP_DIR"); keep != "" {
				patched, err := os.ReadFile(bin)
				if err != nil {
					t.Fatalf("read the patched binary: %v", err)
				}
				if err := os.WriteFile(filepath.Join(keep, "yggdrasil-"+test.arch+".patched"), patched, 0o644); err != nil {
					t.Fatalf("keep the patched binary: %v", err)
				}
			}
			if patched, seconds := yggPatchCaveState(t, bin); !patched || seconds != 25 {
				t.Fatalf("after apply: patched=%v seconds=%d", patched, seconds)
			}
			// The original is kept untouched.
			kept, err := os.ReadFile(yggPatchBackupPath)
			if err != nil {
				t.Fatalf("read the backup: %v", err)
			}
			if !bytes.Equal(kept, original) {
				t.Fatal("the backup differs from the original binary")
			}
			// A second apply only rewrites the value.
			if err := yggPatchApplyFile(bin, 40); err != nil {
				t.Fatalf("apply again: %v", err)
			}
			if patched, seconds := yggPatchCaveState(t, bin); !patched || seconds != 40 {
				t.Fatalf("after the second apply: patched=%v seconds=%d", patched, seconds)
			}
			// Revert puts the exact original back.
			if err := yggPatchRevertFile(bin); err != nil {
				t.Fatalf("revert: %v", err)
			}
			restored, err := os.ReadFile(bin)
			if err != nil {
				t.Fatalf("read the restored binary: %v", err)
			}
			if !bytes.Equal(restored, original) {
				t.Fatal("the restored binary differs from the original")
			}
		})
	}
}
