package main

// The peer timeout patch.
//
// Yggdrasil drops a peer link when the peer sends nothing for three seconds
// after receiving traffic (ironwood/network/peers.go). A phone that is asleep
// wakes up slower than that, so an exit node that pushes traffic to a sleeping
// client closes the link before the client can answer. The value is a constant
// compiled into the binary, and the released Yggdrasil 0.5.16 does not read it
// from the configuration file.
//
// The patch replaces the constant with a jump to a small trampoline written
// into the unused tail of the executable segment. The trampoline loads a
// 64-bit timeout from a fixed place and stores it into the configuration
// struct, so changing the timeout later rewrites eight bytes and does not
// rebuild the code.
//
// Only the architectures X-Node ships for are supported: amd64, arm64 and
// arm (armv7). The signature is checked byte for byte before anything is
// written; an unknown build is left untouched.

import (
	"bytes"
	"context"
	"debug/elf"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// yggPatchSupported lists the Yggdrasil releases whose binary layout is
	// known. A different version is reported and left alone. The signatures
	// below are byte for byte identical in 0.5.15 and 0.5.16.
	yggPatchSupported = "0.5.15, 0.5.16"
	// yggPatchDefault is what the installer and the web interface start with.
	// Half an hour covers the deepest Doze window of a real phone: a client that
	// slept through its alarm slots must find its link alive when it wakes.
	yggPatchDefault = 1800
	yggPatchMin     = 1
	// The upper bound is an hour: an exit node of a sleeping phone keeps the
	// link while the phone misses its alarm slots, and an hour covers the
	// deepest Doze window seen on a real device.
	yggPatchMax = 3600

	yggPatchBinary = "/usr/bin/yggdrasil"
	yggPatchBackup = "/var/backups/yggdrasil.upstream"

	// The trampoline area starts at the end of the executable segment, which
	// the linker pads with zeros up to the next page. The first bytes are a
	// marker so the patch can be recognised later, then the timeout value and
	// the code.
	yggPatchMagic       = "XNYGGPCH"
	yggPatchFormat      = 1
	yggPatchCaveValue   = 16
	yggPatchCaveCode    = 24
	yggPatchCaveReserve = 32
	yggPatchCaveSize    = yggPatchCaveCode + yggPatchCaveReserve
)

// yggPatchArch is one supported binary layout.
type yggPatchArch struct {
	name string
	// sig is the byte sequence the compiler emitted for the peerTimeout
	// default. It must occur exactly once in the executable segment.
	sig []byte
	// branch builds the bytes that replace sig.
	branch func(patchVaddr, trampVaddr uint64) []byte
	// tramp builds the code that stores the 64-bit timeout and jumps back.
	tramp func(trampVaddr, valueVaddr, backVaddr uint64) []byte
}

var yggPatchArches = []*yggPatchArch{
	{
		name: "amd64",
		// mov ecx, 0x3b9aca00; mov [rax+0x18], rcx
		sig: []byte{0xb9, 0x00, 0x5e, 0xd0, 0xb2, 0x48, 0x89, 0x48, 0x18},
		branch: func(patchVaddr, trampVaddr uint64) []byte {
			out := []byte{0xe9, 0, 0, 0, 0, 0x90, 0x90, 0x90, 0x90}
			rel := int32(int64(trampVaddr) - int64(patchVaddr+5))
			binary.LittleEndian.PutUint32(out[1:], uint32(rel))
			return out
		},
		tramp: func(trampVaddr, valueVaddr, backVaddr uint64) []byte {
			out := make([]byte, 0, 16)
			out = append(out, 0x48, 0x8b, 0x0d) // mov rcx, [rip+rel]
			rel := int32(int64(valueVaddr) - int64(trampVaddr+7))
			out = binary.LittleEndian.AppendUint32(out, uint32(rel))
			out = append(out, 0x48, 0x89, 0x48, 0x18) // mov [rax+0x18], rcx
			out = append(out, 0xe9)                   // jmp back
			back := int32(int64(backVaddr) - int64(trampVaddr+16))
			out = binary.LittleEndian.AppendUint32(out, uint32(back))
			return out
		},
	},
	{
		name: "arm64",
		// movz x2, #0x5e00; movk x2, #0xb2d0, lsl 16; stp x1, x2, [x0, #16]
		sig: []byte{
			0x02, 0xc0, 0x8b, 0xd2,
			0x02, 0x5a, 0xb6, 0xf2,
			0x01, 0x08, 0x01, 0xa9,
		},
		branch: func(patchVaddr, trampVaddr uint64) []byte {
			out := make([]byte, 12)
			imm := int64(trampVaddr) - int64(patchVaddr)
			binary.LittleEndian.PutUint32(out[0:], uint32(0x14000000)|(uint32(imm>>2)&0x03ffffff))
			binary.LittleEndian.PutUint32(out[4:], 0xd503201f) // nop
			binary.LittleEndian.PutUint32(out[8:], 0xd503201f) // nop
			return out
		},
		tramp: func(trampVaddr, valueVaddr, backVaddr uint64) []byte {
			out := make([]byte, 12)
			// ldr x2, <literal> loads the 64-bit value straight from the cave.
			imm := int64(valueVaddr) - int64(trampVaddr)
			ldr := uint32(0x58000000) | ((uint32(imm>>2) & 0x7ffff) << 5) | 2
			binary.LittleEndian.PutUint32(out[0:], ldr)
			binary.LittleEndian.PutUint32(out[4:], 0xa9010801) // stp x1, x2, [x0, #16]
			back := int64(backVaddr) - int64(trampVaddr+8)
			binary.LittleEndian.PutUint32(out[8:], uint32(0x14000000)|(uint32(back>>2)&0x03ffffff))
			return out
		},
	},
	{
		name: "arm",
		// ldr r3, [pc, #0x80]; str r3, [r1, #0x18]; str r2, [r1, #0x1c]
		sig: []byte{
			0x80, 0x30, 0x9f, 0xe5,
			0x18, 0x30, 0x81, 0xe5,
			0x1c, 0x20, 0x81, 0xe5,
		},
		branch: func(patchVaddr, trampVaddr uint64) []byte {
			out := make([]byte, 12)
			imm := int64(trampVaddr) - int64(patchVaddr+8)
			binary.LittleEndian.PutUint32(out[0:], uint32(0xea000000)|(uint32(imm>>2)&0x00ffffff))
			binary.LittleEndian.PutUint32(out[4:], 0xe1a00000) // nop
			binary.LittleEndian.PutUint32(out[8:], 0xe1a00000) // nop
			return out
		},
		tramp: func(trampVaddr, valueVaddr, backVaddr uint64) []byte {
			out := make([]byte, 16)
			off := int64(valueVaddr) - int64(trampVaddr+8)
			var ldr uint32
			if off >= 0 {
				ldr = 0xe59f3000 | uint32(off&0xfff)
			} else {
				ldr = 0xe51f3000 | uint32((-off)&0xfff)
			}
			binary.LittleEndian.PutUint32(out[0:], ldr)        // ldr r3, [pc, #off]
			binary.LittleEndian.PutUint32(out[4:], 0xe5813018) // str r3, [r1, #0x18]
			binary.LittleEndian.PutUint32(out[8:], 0xe581201c) // str r2, [r1, #0x1c]
			back := int64(backVaddr) - int64(trampVaddr+20)
			binary.LittleEndian.PutUint32(out[12:], uint32(0xea000000)|(uint32(back>>2)&0x00ffffff))
			return out
		},
	},
}

// yggPatchInfo is what "ygg-patch status", the helper and the dashboard need.
type yggPatchInfo struct {
	Path      string `json:"path"`
	BuildName string `json:"buildName"`
	Version   string `json:"version"`
	Arch      string `json:"arch"`
	Patched   bool   `json:"patched"`
	Timeout   int    `json:"timeout"`
	// CanPatch is true when the binary is a supported release that either
	// already carries the patch or matches a known signature.
	CanPatch bool `json:"canPatch"`
	// CanRevert is true when the patch is applied and the original binary is
	// kept in the backup directory.
	CanRevert   bool   `json:"canRevert"`
	Backup      string `json:"backup,omitempty"`
	BackupFound bool   `json:"backupFound"`
	Reason      string `json:"reason,omitempty"`
}

// yggPatchAnswerFor wraps the state in the "ok" envelope the helper socket
// uses for every action.
func yggPatchAnswerFor(info yggPatchInfo) map[string]any {
	return map[string]any{
		"ok":          true,
		"path":        info.Path,
		"buildName":   info.BuildName,
		"version":     info.Version,
		"arch":        info.Arch,
		"patched":     info.Patched,
		"timeout":     info.Timeout,
		"canPatch":    info.CanPatch,
		"canRevert":   info.CanRevert,
		"backup":      info.Backup,
		"backupFound": info.BackupFound,
		"reason":      info.Reason,
	}
}

// yggBinaryPath returns the binary the service runs. The installer puts the
// Debian package in /usr/bin; a source build may live elsewhere in PATH.
func yggBinaryPath() string {
	if path, err := exec.LookPath("yggdrasil"); err == nil {
		return path
	}
	return yggPatchBinary
}

// yggBuildVersion reads "yggdrasil -version". The build name and version are
// stamped by the linker, so they survive stripping.
func yggBuildVersion(bin string) (name, version string, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "-version").Output()
	if err != nil {
		return "", "", err
	}
	name, version = parseYggVersion(out)
	return name, version, nil
}

// parseYggVersion reads the "Build name" and "Build version" lines of
// "yggdrasil -version". The linker stamps them into the binary, so they
// survive stripping. A logger timestamp may precede the label.
func parseYggVersion(out []byte) (name, version string) {
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if index := strings.Index(line, "Build name:"); index >= 0 {
			name = strings.TrimSpace(line[index+len("Build name:"):])
		} else if index := strings.Index(line, "Build version:"); index >= 0 {
			version = strings.TrimSpace(line[index+len("Build version:"):])
		}
	}
	return name, version
}

// yggPatchExecSegment returns the loadable segment that is executed.
func yggPatchExecSegment(f *elf.File) (*elf.Prog, error) {
	for _, prog := range f.Progs {
		if prog.Type == elf.PT_LOAD && prog.Flags&elf.PF_X != 0 && prog.Filesz > 0 {
			return prog, nil
		}
	}
	return nil, errors.New("no executable segment in the binary")
}

// yggPatchArchFor maps the ELF machine to a known layout.
func yggPatchArchFor(f *elf.File) (*yggPatchArch, error) {
	switch {
	case f.Machine == elf.EM_X86_64 && f.Class == elf.ELFCLASS64:
		return yggPatchArches[0], nil
	case f.Machine == elf.EM_AARCH64 && f.Class == elf.ELFCLASS64:
		return yggPatchArches[1], nil
	case f.Machine == elf.EM_ARM && f.Class == elf.ELFCLASS32:
		return yggPatchArches[2], nil
	}
	return nil, fmt.Errorf("unsupported architecture %s", f.Machine)
}

// yggPatchCaveRange is where the trampoline goes: right after the executable
// segment, aligned, inside the page the loader maps for it. The loader rounds
// the segment up to a page, so this space is mapped and executable; the
// linker fills it with zeros.
func yggPatchCaveRange(raw []byte, prog *elf.Prog) (int, error) {
	end := int(prog.Off + prog.Filesz)
	cave := (end + 7) / 8 * 8
	page := (end + 0xfff) / 0x1000 * 0x1000
	if cave+yggPatchCaveSize > page {
		return 0, fmt.Errorf("the executable segment has only %d spare bytes, %d are needed", page-end, yggPatchCaveSize)
	}
	if cave+yggPatchCaveSize > len(raw) {
		return 0, errors.New("the binary ends before the trampoline area")
	}
	return cave, nil
}

// yggPatchCaveOffset is the range plus the check that nothing else lives
// there. An already patched binary fails this check, so it is only used before
// the first patch.
func yggPatchCaveOffset(raw []byte, prog *elf.Prog) (int, error) {
	cave, err := yggPatchCaveRange(raw, prog)
	if err != nil {
		return 0, err
	}
	for _, b := range raw[cave : cave+yggPatchCaveSize] {
		if b != 0 {
			return 0, errors.New("the space after the executable segment is not empty")
		}
	}
	return cave, nil
}

// yggPatchSupports reports whether the layout of this Yggdrasil release is
// known. The patch signatures of 0.5.15 and 0.5.16 are the same, so a node
// whose Yggdrasil package was not upgraded yet keeps its patch state.
func yggPatchSupports(version string) bool {
	for _, known := range strings.Split(yggPatchSupported, ",") {
		if strings.TrimSpace(known) == version {
			return true
		}
	}
	return false
}

// yggPatchInspect reports the state of a binary without changing it.
func yggPatchInspect(bin string) yggPatchInfo {
	info := yggPatchInfo{Path: bin}
	if _, err := os.Stat(bin); err != nil {
		info.Reason = fmt.Sprintf("yggdrasil was not found at %s", bin)
		return info
	}
	name, version, err := yggBuildVersion(bin)
	if err != nil {
		info.Reason = fmt.Sprintf("could not read the yggdrasil version: %v", err)
		return info
	}
	info.BuildName, info.Version = name, version

	if backup, err := os.Stat(yggPatchBackupPath); err == nil && backup.Mode().IsRegular() {
		info.Backup = yggPatchBackupPath
		info.BackupFound = true
	}

	raw, err := os.ReadFile(bin)
	if err != nil {
		info.Reason = err.Error()
		return info
	}
	file, err := elf.NewFile(bytes.NewReader(raw))
	if err != nil {
		info.Reason = fmt.Sprintf("the file is not an ELF binary: %v", err)
		return info
	}
	arch, err := yggPatchArchFor(file)
	if err != nil {
		info.Reason = err.Error()
		return info
	}
	info.Arch = arch.name
	prog, err := yggPatchExecSegment(file)
	if err != nil {
		info.Reason = err.Error()
		return info
	}
	cave, err := yggPatchCaveRange(raw, prog)
	if err != nil {
		info.Reason = err.Error()
		return info
	}
	if bytes.HasPrefix(raw[cave:cave+len(yggPatchMagic)], []byte(yggPatchMagic)) &&
		binary.LittleEndian.Uint32(raw[cave+8:]) == yggPatchFormat {
		info.Patched = true
		ns := binary.LittleEndian.Uint64(raw[cave+yggPatchCaveValue:])
		info.Timeout = int(ns / uint64(time.Second))
	} else {
		for _, b := range raw[cave : cave+yggPatchCaveSize] {
			if b != 0 {
				info.Reason = "the space after the executable segment is not empty"
				return info
			}
		}
	}
	if !yggPatchSupports(version) {
		info.Reason = fmt.Sprintf("this is yggdrasil %s; the patch is written for %s", version, yggPatchSupported)
		return info
	}
	if info.Patched {
		info.CanPatch = true
		info.CanRevert = info.BackupFound
		return info
	}
	segment := raw[prog.Off : prog.Off+prog.Filesz]
	if bytes.Count(segment, arch.sig) != 1 {
		info.Reason = fmt.Sprintf("the binary does not match the known %s build of yggdrasil %s", arch.name, yggPatchSupported)
		return info
	}
	info.CanPatch = true
	return info
}

// yggPatchStatusCached keeps the inspection result until the binary changes.
// The dashboard asks for it on every poll, and reading an 11 MB file each time
// would be wasteful.
var yggPatchStatusCached = func() func(string) yggPatchInfo {
	var mu sync.Mutex
	var cachedPath string
	var cachedSize int64
	var cachedMod time.Time
	var cached yggPatchInfo
	return func(bin string) yggPatchInfo {
		mu.Lock()
		defer mu.Unlock()
		info, err := os.Stat(bin)
		if err != nil {
			cachedPath = ""
			return yggPatchInspect(bin)
		}
		if cachedPath == bin && cachedSize == info.Size() && cachedMod.Equal(info.ModTime()) {
			return cached
		}
		cached = yggPatchInspect(bin)
		cachedPath, cachedSize, cachedMod = bin, info.Size(), info.ModTime()
		return cached
	}
}()

// yggPatchWriteFile replaces the binary atomically and keeps it executable.
func yggPatchWriteFile(bin string, raw []byte) error {
	info, err := os.Stat(bin)
	if err != nil {
		return err
	}
	return writeFileAs(bin, raw, info.Mode().Perm(), "")
}

// yggPatchKeepOriginal stores the untouched binary. It is called only for a
// binary that is not patched yet, so replacing an older copy is safe and keeps
// the backup the original of the binary that is about to be patched: after an
// upgrade from 0.5.15 to 0.5.16 the old backup would otherwise make "revert"
// put the previous release back. A second apply on an already patched binary
// does not reach this function.
func yggPatchKeepOriginal(bin string, raw []byte) error {
	if existing, err := os.ReadFile(yggPatchBackupPath); err == nil && bytes.Equal(existing, raw) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(yggPatchBackupPath), 0o755); err != nil {
		return err
	}
	if err := writeFileAs(yggPatchBackupPath, raw, 0o755, ""); err != nil {
		return fmt.Errorf("write %s: %w", yggPatchBackupPath, err)
	}
	return nil
}

// yggPatchBackupPath is a variable so a test can point it at a temporary
// directory.
var yggPatchBackupPath = yggPatchBackup

// yggPatchApplyFile patches the binary in place. An already patched binary only
// gets the new timeout written into the cave. The caller checks the version:
// this function only looks at the bytes.
func yggPatchApplyFile(bin string, seconds int) error {
	if seconds < yggPatchMin || seconds > yggPatchMax {
		return fmt.Errorf("the peer timeout must be between %d and %d seconds", yggPatchMin, yggPatchMax)
	}
	raw, err := os.ReadFile(bin)
	if err != nil {
		return err
	}
	file, err := elf.NewFile(bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("%s is not an ELF binary: %w", bin, err)
	}
	arch, err := yggPatchArchFor(file)
	if err != nil {
		return err
	}
	prog, err := yggPatchExecSegment(file)
	if err != nil {
		return err
	}
	cave, err := yggPatchCaveRange(raw, prog)
	if err != nil {
		return err
	}
	if bytes.HasPrefix(raw[cave:cave+len(yggPatchMagic)], []byte(yggPatchMagic)) &&
		binary.LittleEndian.Uint32(raw[cave+8:]) == yggPatchFormat {
		return yggPatchSetValue(bin, seconds)
	}
	if _, err := yggPatchCaveOffset(raw, prog); err != nil {
		return err
	}
	segment := raw[prog.Off : prog.Off+prog.Filesz]
	sigAt := bytes.Index(segment, arch.sig)
	if sigAt < 0 || bytes.Count(segment, arch.sig) != 1 {
		return fmt.Errorf("the binary does not match the known %s build", arch.name)
	}
	patchVaddr := prog.Vaddr + uint64(sigAt) - prog.Off
	caveVaddr := prog.Vaddr + uint64(cave) - prog.Off
	trampVaddr := caveVaddr + yggPatchCaveCode
	valueVaddr := caveVaddr + yggPatchCaveValue
	backVaddr := patchVaddr + uint64(len(arch.sig))

	patched := make([]byte, len(raw))
	copy(patched, raw)
	copy(patched[cave:], yggPatchMagic)
	binary.LittleEndian.PutUint32(patched[cave+8:], yggPatchFormat)
	binary.LittleEndian.PutUint64(patched[cave+yggPatchCaveValue:], uint64(seconds)*uint64(time.Second))
	copy(patched[cave+yggPatchCaveCode:], arch.tramp(trampVaddr, valueVaddr, backVaddr))
	copy(patched[prog.Off+uint64(sigAt):], arch.branch(patchVaddr, trampVaddr))

	if err := yggPatchKeepOriginal(bin, raw); err != nil {
		return err
	}
	return yggPatchWriteFile(bin, patched)
}

// yggPatchSetValue rewrites the eight bytes the trampoline reads.
func yggPatchSetValue(bin string, seconds int) error {
	if seconds < yggPatchMin || seconds > yggPatchMax {
		return fmt.Errorf("the peer timeout must be between %d and %d seconds", yggPatchMin, yggPatchMax)
	}
	raw, err := os.ReadFile(bin)
	if err != nil {
		return err
	}
	file, err := elf.NewFile(bytes.NewReader(raw))
	if err != nil {
		return err
	}
	prog, err := yggPatchExecSegment(file)
	if err != nil {
		return err
	}
	cave, err := yggPatchCaveRange(raw, prog)
	if err != nil {
		return err
	}
	if !bytes.HasPrefix(raw[cave:cave+len(yggPatchMagic)], []byte(yggPatchMagic)) {
		return errors.New("the binary does not carry the peer timeout patch")
	}
	next := make([]byte, len(raw))
	copy(next, raw)
	binary.LittleEndian.PutUint64(next[cave+yggPatchCaveValue:], uint64(seconds)*uint64(time.Second))
	return yggPatchWriteFile(bin, next)
}

// yggPatchRevertFile puts the original binary back.
func yggPatchRevertFile(bin string) error {
	if _, err := os.Stat(yggPatchBackupPath); err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("the original binary is not in %s", yggPatchBackupPath)
		}
		return err
	}
	raw, err := os.ReadFile(yggPatchBackupPath)
	if err != nil {
		return err
	}
	file, err := elf.NewFile(bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("%s is not an ELF binary: %w", yggPatchBackupPath, err)
	}
	if _, err := yggPatchArchFor(file); err != nil {
		return fmt.Errorf("%s: %w", yggPatchBackupPath, err)
	}
	return yggPatchWriteFile(bin, raw)
}

// yggAptHold keeps a package upgrade from overwriting the patched binary. A
// missing apt-mark is not an error: the node may run on a distribution without
// apt, and the patch itself does not depend on it.
func yggAptHold(hold bool) error {
	action := "hold"
	if !hold {
		action = "unhold"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "apt-mark", action, "yggdrasil").CombinedOutput()
	if err != nil {
		message := strings.TrimSpace(string(out))
		if message == "" {
			message = err.Error()
		}
		return fmt.Errorf("apt-mark %s yggdrasil: %s", action, message)
	}
	return nil
}

// yggRestart restarts the Yggdrasil unit so the patched binary is loaded.
func yggRestart() error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "systemctl", "restart", "--no-block", "yggdrasil").CombinedOutput()
	if err != nil {
		message := strings.TrimSpace(string(out))
		if message == "" {
			message = err.Error()
		}
		return fmt.Errorf("systemctl restart yggdrasil: %s", message)
	}
	return nil
}

// The timeout lives in yggdrasil.conf so the setting survives an X-Node
// reinstall and stays where the operator expects it. Yggdrasil itself ignores
// the key; the value is read back by X-Node and written into the binary.
var (
	yggPeerTimeoutJSON  = regexp.MustCompile(`"PeerTimeout"\s*:\s*([0-9]+)`)
	yggPeerTimeoutHJSON = regexp.MustCompile(`(?m)^\s*PeerTimeout\s*:\s*([0-9]+)\s*$`)
)

// yggPeerTimeoutValue reads the configured timeout. A missing key means the
// default.
func yggPeerTimeoutValue(content []byte) (int, bool) {
	for _, re := range []*regexp.Regexp{yggPeerTimeoutJSON, yggPeerTimeoutHJSON} {
		if match := re.FindSubmatch(content); match != nil {
			value, err := strconv.Atoi(string(match[1]))
			if err == nil && value >= yggPatchMin && value <= yggPatchMax {
				return value, true
			}
		}
	}
	return 0, false
}

// setYggPeerTimeout inserts or replaces the key in a normalised JSON config.
// The document is edited as text: re-encoding it would reorder every key and
// turn a one-line change into a whole-file diff.
func setYggPeerTimeout(content []byte, seconds int) []byte {
	value := []byte(strconv.Itoa(seconds))
	if loc := yggPeerTimeoutJSON.FindSubmatchIndex(content); loc != nil {
		out := make([]byte, 0, len(content)+4)
		out = append(out, content[:loc[2]]...)
		out = append(out, value...)
		return append(out, content[loc[3]:]...)
	}
	if loc := yggPeerTimeoutHJSON.FindSubmatchIndex(content); loc != nil {
		out := make([]byte, 0, len(content)+4)
		out = append(out, content[:loc[2]]...)
		out = append(out, value...)
		return append(out, content[loc[3]:]...)
	}
	closing := bytes.LastIndexByte(content, '}')
	if closing < 0 {
		return content
	}
	before := bytes.TrimRight(content[:closing], " \t\r\n")
	var out []byte
	out = append(out, before...)
	if len(before) > 0 && before[len(before)-1] != '{' {
		out = append(out, ',')
	}
	out = append(out, '\n')
	out = append(out, []byte("  \"PeerTimeout\": "+strconv.Itoa(seconds))...)
	out = append(out, '\n')
	out = append(out, content[closing:]...)
	return out
}

// yggConfigTimeout reads the timeout from the configuration file.
func yggConfigTimeout(path string) (int, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	return yggPeerTimeoutValue(raw)
}

// yggConfigSetTimeout rewrites the key, keeping the owner and mode the unit
// expects.
func yggConfigSetTimeout(path string, seconds int) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	next := setYggPeerTimeout(raw, seconds)
	if bytes.Equal(raw, next) {
		return nil
	}
	return writeFileAs(path, next, 0o640, "yggdrasil")
}

// yggPatchEffectiveTimeout is the value an apply should use: the explicit
// argument, then the configuration file, then the default.
func yggPatchEffectiveTimeout(configPath string, explicit int) int {
	if explicit >= yggPatchMin && explicit <= yggPatchMax {
		return explicit
	}
	if value, ok := yggConfigTimeout(configPath); ok {
		return value
	}
	return yggPatchDefault
}
