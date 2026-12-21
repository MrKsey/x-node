package main

// The Yggdrasil side of the in-place upgrade.
//
// X-Node runs on top of the Yggdrasil package: install.sh installs it from the
// upstream Debian package and patches its peer timeout. "x-node update
// upgrade" and the Update card replace only the X-Node binaries, so a release
// built and tested against a newer Yggdrasil left the node on the old package
// while the dashboard kept showing its version. This file closes that gap: the
// upgrade installs the Yggdrasil release the X-Node release expects,
// re-applies the peer timeout patch when the node was patched, and restarts
// the unit.

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// yggUpdateVersion is the Yggdrasil release this X-Node build is tested with.
// install.sh installs the same version by default; keep the two in sync.
const yggUpdateVersion = "0.5.16"

// yggAutoUpgradeWindow bounds how old the x-node binary may be for the
// start-up check to treat the node as freshly upgraded. The updater restarts
// the service right after replacing the binary, so the window covers that
// restart and a retry after a failed download; a manual restart hours later
// is not an upgrade.
const yggAutoUpgradeWindow = 10 * time.Minute

// yggIncompatiblePath remembers that the official Yggdrasil package of
// yggUpdateVersion cannot run on this CPU. The pre-flight probe writes it, so
// the dashboard explains the situation instead of offering an upgrade that
// would fail, and the start-up sync does not retry it on every start. It is a
// variable so a test can point it at a temporary file.
var yggIncompatiblePath = "/var/lib/x-node/ygg-incompatible.json"

// Kinds of a failed pre-flight probe. The record keeps the kind instead of
// only the raw error, so the dashboard can explain the situation in plain
// words and the text can change without probing the package again.
const (
	yggIncompatibleAVX     = "avx"
	yggIncompatibleArch    = "arch"
	yggIncompatibleTimeout = "timeout"
	yggIncompatibleOther   = "other"
)

// yggIncompatible is the on-disk record of a failed pre-flight probe.
type yggIncompatible struct {
	Version string `json:"version"`
	Kind    string `json:"kind,omitempty"`
	Detail  string `json:"detail,omitempty"`
	Reason  string `json:"reason,omitempty"`
	At      string `json:"at,omitempty"`
}

// yggClassifyProbeError maps the error of a failed probe to a kind. The raw
// message ("signal: illegal instruction (core dumped)") says nothing to an
// operator, so the common cases are named and the rest keeps the text.
func yggClassifyProbeError(err error) (kind, detail string) {
	text := strings.ToLower(err.Error())
	switch {
	case errors.Is(err, context.DeadlineExceeded) || strings.Contains(text, "deadline exceeded"):
		return yggIncompatibleTimeout, ""
	case strings.Contains(text, "illegal instruction"):
		return yggIncompatibleAVX, ""
	case strings.Contains(text, "exec format error"):
		return yggIncompatibleArch, ""
	default:
		return yggIncompatibleOther, err.Error()
	}
}

// yggIncompatibleReason turns a probe failure into a sentence an operator can
// act on.
func yggIncompatibleReason(state yggIncompatible) string {
	version := strings.TrimSpace(state.Version)
	if version == "" {
		version = yggUpdateVersion
	}
	kind := state.Kind
	detail := strings.TrimSpace(state.Detail)
	if kind == "" {
		// A record written before the kind was stored carries the raw error
		// (or the old sentence) in Reason/Detail: classify it the same way as
		// a fresh probe so the explanation improves without a new attempt.
		if detail == "" {
			detail = strings.TrimSpace(state.Reason)
		}
		if detail != "" {
			kind, _ = yggClassifyProbeError(errors.New(detail))
		}
	}
	switch kind {
	case yggIncompatibleAVX:
		return fmt.Sprintf("The official Yggdrasil %s package needs AVX instructions that this server's CPU does not have (common on virtual servers with the qemu64 CPU model), so it cannot start here", version)
	case yggIncompatibleArch:
		return fmt.Sprintf("The Yggdrasil %s package was built for a different CPU architecture and cannot run on this server", version)
	case yggIncompatibleTimeout:
		return fmt.Sprintf("The Yggdrasil %s binary did not respond when started on this server", version)
	default:
		if detail == "" {
			return fmt.Sprintf("The official Yggdrasil %s package cannot start on this server", version)
		}
		return fmt.Sprintf("The official Yggdrasil %s package cannot start on this server: %s", version, detail)
	}
}

// yggReadIncompatible returns why the official package of target cannot run on
// this CPU, or an empty string when there is no matching record. A record of
// another release is stale: the next Yggdrasil version is probed again.
func yggReadIncompatible(target string) string {
	raw, err := os.ReadFile(yggIncompatiblePath)
	if err != nil {
		return ""
	}
	var state yggIncompatible
	if json.Unmarshal(raw, &state) != nil || state.Version != target {
		return ""
	}
	return yggIncompatibleReason(state)
}

// yggRecordIncompatible stores the pre-flight failure for the dashboard.
func yggRecordIncompatible(version, kind, detail string) {
	raw, err := json.Marshal(yggIncompatible{
		Version: version,
		Kind:    kind,
		Detail:  detail,
		At:      time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(yggIncompatiblePath), 0o755); err != nil {
		return
	}
	// The daemon runs as the service user while the helper runs as root, so
	// the record has to be world-readable inside the private state directory.
	_ = writeFileAs(yggIncompatiblePath, raw, 0o644, "")
}

// yggClearIncompatible drops an old pre-flight failure after a successful run.
func yggClearIncompatible() {
	_ = os.Remove(yggIncompatiblePath)
}

// yggUpgradeResult is what "x-node update ygg" and the helper action report.
type yggUpgradeResult struct {
	From    string `json:"from"`
	To      string `json:"to"`
	Updated bool   `json:"updated"`
	Patched bool   `json:"patched"`
	Timeout int    `json:"timeout,omitempty"`
	Warning string `json:"warning,omitempty"`
}

// yggUpgradeMu serialises the Yggdrasil upgrade in the helper: two concurrent
// requests would fight for the dpkg lock. A second request waits and then
// finds the node already up to date.
var yggUpgradeMu sync.Mutex

// yggDebArch maps the Go architecture to the name the Yggdrasil Debian
// packages use. The 32-bit hard-float build is called "armhf" upstream.
func yggDebArch() string {
	switch runtime.GOARCH {
	case "amd64", "arm64":
		return runtime.GOARCH
	case "arm":
		return "armhf"
	default:
		return ""
	}
}

// yggDebURL is the upstream Debian package of the given release.
func yggDebURL(version, arch string) string {
	return fmt.Sprintf("https://github.com/yggdrasil-network/yggdrasil-go/releases/download/v%s/yggdrasil-%s-%s.deb", version, version, arch)
}

// yggVersionOlder reports whether the installed Yggdrasil is older than the
// release this X-Node build expects. A missing or unparsable version is not
// "older": the upgrade never guesses.
func yggVersionOlder(current, target string) bool {
	now, ok := parseVersion(current)
	if !ok {
		return false
	}
	want, ok := parseVersion(target)
	if !ok {
		return false
	}
	return compareVersions(now, want) < 0
}

// yggUpgradeNeeded inspects the installed binary and says whether the
// Yggdrasil release expected by this build has to be installed. The first
// result is the installed version.
func yggUpgradeNeeded() (installed string, needed bool) {
	info := yggPatchStatusCached(yggBinaryPath())
	if info.Version == "" {
		return "", false
	}
	return info.Version, yggVersionOlder(info.Version, yggUpdateVersion)
}

// yggUpdateState describes the Yggdrasil package next to this X-Node build:
// what is installed, what the build expects, whether the installed one is
// older and, when the official package was already probed and failed, why it
// cannot run here. The web card and the update check show it.
func yggUpdateState() (installed, target string, outdated bool, blocked string) {
	installed, outdated = yggUpgradeNeeded()
	target = yggUpdateVersion
	if outdated {
		blocked = yggReadIncompatible(target)
	}
	return installed, target, outdated, blocked
}

// yggProbeDeb runs the yggdrasil binary from the package in a temporary
// directory, without installing anything. A package whose binary dies on this
// CPU is rejected before dpkg can replace the working one: the postinst of the
// official package truncates yggdrasil.conf before running the binary, so an
// incompatible build would leave the node without a configuration and without
// a service.
func yggProbeDeb(ctx context.Context, deb string) (string, error) {
	dir, err := os.MkdirTemp("", "x-node-ygg-probe-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	out, err := exec.CommandContext(ctx, "dpkg-deb", "-x", deb, dir).CombinedOutput()
	if err != nil {
		message := strings.TrimSpace(string(out))
		if message == "" {
			message = err.Error()
		}
		return "", fmt.Errorf("dpkg-deb -x: %s", message)
	}
	runCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err = exec.CommandContext(runCtx, filepath.Join(dir, "usr", "bin", "yggdrasil"), "-version").Output()
	if err != nil {
		// A killed process reports "signal: killed"; the caller needs to know
		// that the binary hung instead of crashing.
		if runCtx.Err() == context.DeadlineExceeded {
			return "", context.DeadlineExceeded
		}
		return "", err
	}
	_, version := parseYggVersion(out)
	if version == "" {
		return "", errors.New("the package binary did not report its version")
	}
	return version, nil
}

// restoreYggConfig puts the configuration back after a package install that
// did not end with a working Yggdrasil. The postinst truncates the file before
// running "yggdrasil -useconf -normaliseconf", so a failure there leaves it
// empty; the backup read before dpkg is the only copy that still has the key.
func restoreYggConfig(path string, raw []byte, readErr error) {
	if readErr != nil || len(raw) == 0 {
		return
	}
	_ = writeFileAs(path, raw, 0o640, "yggdrasil")
}

// yggInstallDeb installs a downloaded Debian package the way install.sh does:
// dpkg -i, and apt-get -f install when the package has an unmet dependency.
// --force-confold keeps the operator's yggdrasil.conf if the package ships a
// new conffile.
func yggInstallDeb(ctx context.Context, deb string) error {
	run := func(name string, args ...string) error {
		cmd := exec.CommandContext(ctx, name, args...)
		cmd.Env = append(os.Environ(), "DEBIAN_FRONTEND=noninteractive")
		out, err := cmd.CombinedOutput()
		if err != nil {
			message := strings.TrimSpace(string(out))
			if message == "" {
				message = err.Error()
			}
			return fmt.Errorf("%s %s: %s", name, strings.Join(args, " "), message)
		}
		return nil
	}
	if err := run("dpkg", "--force-confold", "-i", deb); err != nil {
		// dpkg leaves a package half-configured when a dependency is missing;
		// apt-get -f install pulls it in and finishes the job.
		if fixErr := run("apt-get", "-f", "install", "-y"); fixErr != nil {
			return fmt.Errorf("%v; apt-get -f install: %v", err, fixErr)
		}
	}
	return nil
}

// upgradeYggdrasil installs the Yggdrasil release expected by this build when
// the installed one is older, re-applies the peer timeout patch when the node
// was patched before, and restarts the unit. It is safe to call when the node
// is already up to date: nothing is downloaded or changed then. A node whose
// patch was reverted stays unpatched, like a rerun of install.sh.
func upgradeYggdrasil(ctx context.Context, logf func(string, ...any), restart bool) (yggUpgradeResult, error) {
	bin := yggBinaryPath()
	before := yggPatchInspect(bin)
	result := yggUpgradeResult{
		From:    before.Version,
		To:      before.Version,
		Patched: before.Patched,
		Timeout: before.Timeout,
	}
	if before.Version == "" {
		// yggdrasil was not found: X-Node is installed next to it, so this is
		// not something the updater can fix on its own.
		result.Warning = before.Reason
		return result, nil
	}
	if !yggVersionOlder(before.Version, yggUpdateVersion) {
		logf("Yggdrasil %s is already up to date", before.Version)
		return result, nil
	}
	arch := yggDebArch()
	if arch == "" {
		return result, fmt.Errorf("no Yggdrasil package for %s", runtime.GOARCH)
	}
	url := yggDebURL(yggUpdateVersion, arch)
	logf("Downloading %s", url)
	deb, err := downloadUpdateFile(ctx, url)
	if err != nil {
		return result, err
	}
	defer os.Remove(deb)
	logf("Checking whether Yggdrasil %s runs on this CPU", yggUpdateVersion)
	probed, probeErr := yggProbeDeb(ctx, deb)
	if probeErr != nil {
		kind, detail := yggClassifyProbeError(probeErr)
		yggRecordIncompatible(yggUpdateVersion, kind, detail)
		reason := yggIncompatibleReason(yggIncompatible{Version: yggUpdateVersion, Kind: kind, Detail: detail})
		return result, fmt.Errorf("%s; keeping Yggdrasil %s", reason, before.Version)
	}
	if probed != yggUpdateVersion {
		return result, fmt.Errorf("the downloaded Yggdrasil package reports %s, expected %s", fallback(probed, "nothing"), yggUpdateVersion)
	}
	yggClearIncompatible()
	cfgPath := yggConfigPath()
	cfgBefore, cfgErr := os.ReadFile(cfgPath)
	logf("Installing Yggdrasil %s", yggUpdateVersion)
	if err := yggInstallDeb(ctx, deb); err != nil {
		restoreYggConfig(cfgPath, cfgBefore, cfgErr)
		return result, err
	}
	after := yggPatchInspect(bin)
	if after.Version != yggUpdateVersion {
		// The postinst may have truncated the configuration before its own
		// normalise step failed; put the content read before dpkg back.
		restoreYggConfig(cfgPath, cfgBefore, cfgErr)
		return result, fmt.Errorf("the installed Yggdrasil reports %s, expected %s", fallback(after.Version, "nothing"), yggUpdateVersion)
	}
	result.To = after.Version
	result.Updated = true
	result.Patched = after.Patched
	result.Timeout = after.Timeout
	if before.Patched && !after.Patched {
		// The Debian package replaced the patched binary with the original.
		// The patch is re-applied with the timeout the node already uses.
		info, patchErr := yggPatchApplyAction(yggConfigPath(), 0, false, true)
		if patchErr != nil {
			// The node works unpatched; the dashboard shows the state and the
			// operator can apply the patch by hand.
			result.Warning = fmt.Sprintf("the binary was installed but the peer timeout patch was not re-applied: %v", patchErr)
			logf("Warning: %s", result.Warning)
		} else {
			result.Patched = info.Patched
			result.Timeout = info.Timeout
		}
	}
	if restart {
		if err := yggRestart(); err != nil {
			return result, err
		}
	}
	return result, nil
}

// upgradeYggWithNewBinary runs the Yggdrasil step through the freshly
// installed x-node binary: the expected Yggdrasil version and the patch
// signatures must come from the release being installed, not from the process
// that is replacing it (an upgrade from an older release runs the old code,
// whose patch table does not know the new Yggdrasil build). The new binary
// decides whether anything has to be installed and says so in its JSON answer;
// the caller only restarts yggdrasil when it actually changed the package.
func upgradeYggWithNewBinary(ctx context.Context, binary string, logf func(string, ...any), restart bool) error {
	cmd := exec.CommandContext(ctx, binary, "update", "ygg", "-no-restart", "-json")
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		message := strings.TrimSpace(stderr.String())
		if message == "" {
			message = strings.TrimSpace(stdout.String())
		}
		if message == "" {
			message = err.Error()
		}
		return errors.New(message)
	}
	var result yggUpgradeResult
	if err := json.Unmarshal([]byte(strings.TrimSpace(stdout.String())), &result); err != nil {
		return fmt.Errorf("unexpected answer from %s update ygg: %w", binary, err)
	}
	switch {
	case result.Updated:
		logf("Yggdrasil %s installed (was %s)", result.To, result.From)
	case result.From != "":
		logf("Yggdrasil %s is already up to date", result.From)
	}
	if result.Warning != "" {
		logf("Yggdrasil: %s", result.Warning)
	}
	if result.Updated && restart {
		if err := yggRestart(); err != nil {
			return fmt.Errorf("restart yggdrasil: %w", err)
		}
	}
	return nil
}

// syncInstalledYggdrasil runs once at start, right after an in-place upgrade
// replaced the x-node binary. The updater of an older release replaced only
// the X-Node binaries, so a node that was just upgraded from such a release
// still runs the old Yggdrasil package while the new daemon already expects
// the new one. When the binary is fresh and Yggdrasil is older than this build
// expects, the root helper installs it in the background. A node that is
// already up to date, or an installation without the helper, is left alone.
func syncInstalledYggdrasil(web *webServer, log *logger) {
	if runtime.GOOS != "linux" {
		return
	}
	executable, err := os.Executable()
	if err != nil {
		return
	}
	if resolved, err := filepath.EvalSymlinks(executable); err == nil {
		executable = resolved
	}
	info, err := os.Stat(executable)
	if err != nil || time.Since(info.ModTime()) > yggAutoUpgradeWindow {
		return
	}
	installed, needed := yggUpgradeNeeded()
	if !needed {
		return
	}
	if blocked := yggReadIncompatible(yggUpdateVersion); blocked != "" {
		// The official package was already probed on this CPU: do not
		// download and fail it again on every start.
		log.info("yggdrasil %s stays on %s: %s", yggUpdateVersion, installed, blocked)
		return
	}
	if web != nil {
		web.updateMu.Lock()
		if web.yggRunning || web.updateRunning {
			web.updateMu.Unlock()
			return
		}
		web.yggRunning = true
		web.yggError = ""
		web.updateMu.Unlock()
		defer func() {
			web.updateMu.Lock()
			web.yggRunning = false
			web.updateMu.Unlock()
		}()
	}
	log.info("yggdrasil %s is older than the %s this release expects, upgrading it", installed, yggUpdateVersion)
	var lastErr error
	// The helper may still be the previous release for a moment: the upgrade
	// restarts both units, and the old helper does not know the ygg-upgrade
	// action yet. A short retry covers that window.
	for attempt := 0; attempt < 4; attempt++ {
		if attempt > 0 {
			time.Sleep(5 * time.Second)
		}
		if !requestHelperInstalled() {
			lastErr = errors.New("the root helper is not running")
			continue
		}
		out, err := runHelper(helperRequest{Action: "ygg-upgrade"})
		if err == nil {
			log.info("yggdrasil upgraded: %s", out)
			return
		}
		if yggReadIncompatible(yggUpdateVersion) != "" {
			// The helper recorded the reason for the Update card; the node
			// keeps the working release and there is nothing to report red.
			log.warn("yggdrasil %s is not upgraded: %v", yggUpdateVersion, err)
			return
		}
		lastErr = err
		if !strings.Contains(err.Error(), "unknown helper action") && !strings.Contains(err.Error(), "not running") {
			break
		}
	}
	if web != nil {
		web.updateMu.Lock()
		web.yggError = lastErr.Error()
		web.updateMu.Unlock()
	}
	log.warn("yggdrasil upgrade failed: %v", lastErr)
}

// cmdUpdateYgg is "x-node update ygg": the Yggdrasil step on its own, for a
// node whose X-Node is already the latest release but whose Yggdrasil package
// is still the old one (for example after an upgrade from a release whose
// updater did not know about Yggdrasil).
func cmdUpdateYgg(args []string) error {
	fs := flag.NewFlagSet("update ygg", flag.ContinueOnError)
	noRestart := fs.Bool("no-restart", false, "do not restart yggdrasil after the upgrade")
	jsonOut := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if runtime.GOOS != "linux" {
		return errors.New("the Yggdrasil package is only upgraded on Linux")
	}
	if os.Geteuid() != 0 {
		return errors.New("the Yggdrasil upgrade installs a package: run it as root")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	logf := func(format string, values ...any) {
		if !*jsonOut {
			fmt.Printf(format+"\n", values...)
		}
	}
	result, err := upgradeYggdrasil(ctx, logf, !*noRestart)
	if err != nil {
		return err
	}
	if *jsonOut {
		return printJSON(result)
	}
	switch {
	case result.Updated:
		fmt.Printf("Yggdrasil %s installed (was %s)\n", result.To, result.From)
	case result.From != "":
		fmt.Printf("Yggdrasil %s is already up to date\n", result.From)
	}
	if result.Warning != "" {
		fmt.Printf("warning: %s\n", result.Warning)
	}
	return nil
}

// helperYggUpgrade is the root helper side of the Yggdrasil upgrade. The
// helper runs the installed binary, so its expected version and patch table
// match the release it installs.
func helperYggUpgrade() (any, error) {
	yggUpgradeMu.Lock()
	defer yggUpgradeMu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	result, err := upgradeYggdrasil(ctx, func(format string, values ...any) {
		fmt.Fprintf(os.Stderr, format+"\n", values...)
	}, true)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"ok":      true,
		"from":    result.From,
		"to":      result.To,
		"updated": result.Updated,
		"patched": result.Patched,
		"timeout": result.Timeout,
		"warning": result.Warning,
	}, nil
}
