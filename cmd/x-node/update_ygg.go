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
// what is installed, what the build expects and whether the installed one is
// older. The web card and the update check show it.
func yggUpdateState() (installed, target string, outdated bool) {
	installed, outdated = yggUpgradeNeeded()
	return installed, yggUpdateVersion, outdated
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
	logf("Installing Yggdrasil %s", yggUpdateVersion)
	if err := yggInstallDeb(ctx, deb); err != nil {
		return result, err
	}
	after := yggPatchInspect(bin)
	if after.Version != yggUpdateVersion {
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
