package main

// ygg-patch is the command-line side of the peer timeout patch. It is what the
// installer calls after the Debian package is in place, what an operator runs
// on a node that is already deployed, and what the root helper calls for the
// web interface.

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
)

func cmdYggPatch(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: x-node ygg-patch <status|apply|revert|timeout> [-json]")
	}
	action := args[0]
	args = args[1:]
	switch action {
	case "status":
		return yggPatchStatusCommand(args)
	case "apply":
		return yggPatchApplyCommand(args)
	case "revert":
		return yggPatchRevertCommand(args)
	case "timeout":
		return yggPatchTimeoutCommand(args)
	default:
		return fmt.Errorf("unknown ygg-patch action %q", action)
	}
}

// yggPatchStatusCommand prints what the binary is and whether it is patched.
func yggPatchStatusCommand(args []string) error {
	fs := flag.NewFlagSet("ygg-patch status", flag.ContinueOnError)
	jsonOut := fs.Bool("json", false, "print the result as JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	info := yggPatchInspect(yggBinaryPath())
	if *jsonOut {
		raw, err := json.Marshal(info)
		if err != nil {
			return err
		}
		fmt.Println(string(raw))
		return nil
	}
	fmt.Printf("binary:   %s\n", info.Path)
	fmt.Printf("version:  %s (%s)\n", fallback(info.Version, "unknown"), fallback(info.Arch, "unknown"))
	switch {
	case info.Patched:
		fmt.Printf("patched:  yes, peer timeout %ds\n", info.Timeout)
	case info.CanPatch:
		fmt.Println("patched:  no")
	default:
		fmt.Println("patched:  no")
	}
	if info.Reason != "" {
		fmt.Printf("note:     %s\n", info.Reason)
	}
	if info.BackupFound {
		fmt.Printf("backup:   %s\n", info.Backup)
	}
	return nil
}

func yggPatchApplyCommand(args []string) error {
	fs := flag.NewFlagSet("ygg-patch apply", flag.ContinueOnError)
	yggConf := fs.String("ygg-conf", "", "path to yggdrasil.conf (default: from the install manifest)")
	timeout := fs.Int("timeout", 0, fmt.Sprintf("peer timeout in seconds (default %d, or the value in yggdrasil.conf)", yggPatchDefault))
	noRestart := fs.Bool("no-restart", false, "do not restart yggdrasil after patching")
	jsonOut := fs.Bool("json", false, "print the result as JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	info, err := yggPatchApplyAction(yggConfPathFor(*yggConf), *timeout, !*noRestart, true)
	if err != nil {
		return err
	}
	if *jsonOut {
		raw, marshalErr := json.Marshal(info)
		if marshalErr != nil {
			return marshalErr
		}
		fmt.Println(string(raw))
		return nil
	}
	fmt.Printf("patched %s: peer timeout %ds\n", info.Path, info.Timeout)
	fmt.Printf("original kept in %s\n", info.Backup)
	return nil
}

func yggPatchRevertCommand(args []string) error {
	fs := flag.NewFlagSet("ygg-patch revert", flag.ContinueOnError)
	noRestart := fs.Bool("no-restart", false, "do not restart yggdrasil after the revert")
	jsonOut := fs.Bool("json", false, "print the result as JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	info, err := yggPatchRevertAction(!*noRestart, true)
	if err != nil {
		return err
	}
	if *jsonOut {
		raw, marshalErr := json.Marshal(info)
		if marshalErr != nil {
			return marshalErr
		}
		fmt.Println(string(raw))
		return nil
	}
	fmt.Printf("restored the original %s\n", info.Path)
	return nil
}

func yggPatchTimeoutCommand(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: x-node ygg-patch timeout <seconds> [-config PATH]")
	}
	seconds, err := parsePeerTimeout(args[0])
	if err != nil {
		return err
	}
	fs := flag.NewFlagSet("ygg-patch timeout", flag.ContinueOnError)
	yggConf := fs.String("ygg-conf", "", "path to yggdrasil.conf (default: from the install manifest)")
	noRestart := fs.Bool("no-restart", false, "do not restart yggdrasil")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	info, err := yggTimeoutAction(yggConfPathFor(*yggConf), seconds, !*noRestart)
	if err != nil {
		return err
	}
	if info.Patched {
		fmt.Printf("peer timeout is now %ds\n", info.Timeout)
	} else {
		fmt.Printf("saved %ds in the configuration; yggdrasil is not patched, so the value is not used yet\n", seconds)
	}
	return nil
}

// yggPatchApplyAction is the whole apply: patch the binary, write the timeout
// into yggdrasil.conf, hold the package and restart the unit.
func yggPatchApplyAction(configPath string, explicit int, restart, hold bool) (yggPatchInfo, error) {
	bin := yggBinaryPath()
	before := yggPatchInspect(bin)
	if !before.CanPatch {
		if before.Reason != "" {
			return before, errors.New(before.Reason)
		}
		return before, errors.New("the binary cannot be patched")
	}
	seconds := yggPatchEffectiveTimeout(configPath, explicit)
	if err := yggPatchApplyFile(bin, seconds); err != nil {
		return yggPatchInspect(bin), err
	}
	if configPath != "" {
		if _, err := os.Stat(configPath); err == nil {
			if err := yggConfigSetTimeout(configPath, seconds); err != nil {
				return yggPatchInspect(bin), fmt.Errorf("the binary is patched, but %s was not updated: %w", configPath, err)
			}
		}
	}
	if hold {
		if err := yggAptHold(true); err != nil {
			fmt.Fprintf(os.Stderr, "warning: %v\n", err)
		}
	}
	if restart {
		if err := yggRestart(); err != nil {
			return yggPatchInspect(bin), err
		}
	}
	return yggPatchInspect(bin), nil
}

// yggPatchRevertAction restores the original binary and releases the hold.
func yggPatchRevertAction(restart, hold bool) (yggPatchInfo, error) {
	bin := yggBinaryPath()
	if err := yggPatchRevertFile(bin); err != nil {
		return yggPatchInspect(bin), err
	}
	if hold {
		if err := yggAptHold(false); err != nil {
			fmt.Fprintf(os.Stderr, "warning: %v\n", err)
		}
	}
	if restart {
		if err := yggRestart(); err != nil {
			return yggPatchInspect(bin), err
		}
	}
	return yggPatchInspect(bin), nil
}

// yggTimeoutAction stores a new timeout and, when the binary is patched,
// writes it into the binary as well.
func yggTimeoutAction(configPath string, seconds int, restart bool) (yggPatchInfo, error) {
	if seconds < yggPatchMin || seconds > yggPatchMax {
		return yggPatchInfo{}, fmt.Errorf("the peer timeout must be between %d and %d seconds", yggPatchMin, yggPatchMax)
	}
	bin := yggBinaryPath()
	info := yggPatchInspect(bin)
	if configPath != "" {
		if _, err := os.Stat(configPath); err == nil {
			if err := yggConfigSetTimeout(configPath, seconds); err != nil {
				return info, err
			}
		}
	}
	if !info.Patched {
		return info, nil
	}
	if err := yggPatchSetValue(bin, seconds); err != nil {
		return info, err
	}
	if restart {
		if err := yggRestart(); err != nil {
			return yggPatchInspect(bin), err
		}
	}
	return yggPatchInspect(bin), nil
}

// yggConfigPathFor honours -config, then the path recorded by the installer.
func yggConfPathFor(explicit string) string {
	if strings.TrimSpace(explicit) != "" {
		return strings.TrimSpace(explicit)
	}
	return yggConfigPath()
}

func parsePeerTimeout(value string) (int, error) {
	seconds := 0
	if _, err := fmt.Sscanf(strings.TrimSpace(value), "%d", &seconds); err != nil {
		return 0, fmt.Errorf("%q is not a number of seconds", value)
	}
	if seconds < yggPatchMin || seconds > yggPatchMax {
		return 0, fmt.Errorf("the peer timeout must be between %d and %d seconds", yggPatchMin, yggPatchMax)
	}
	return seconds, nil
}

func fallback(value, other string) string {
	if value == "" {
		return other
	}
	return value
}
