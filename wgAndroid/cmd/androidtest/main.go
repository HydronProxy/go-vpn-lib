// Command androidtest runs go test for packages that only build for Android,
// executing the test binaries on the attached device or emulator through adb.
//
// Usage: ANDROID_API=25 go run ./wgAndroid/cmd/androidtest [packages] [go test flags]
//
// The build environment is set up exactly as gomobile does (see ndk.go).
//
// go test handles building, flags and reporting. It calls this command again as go_android_GOARCH_exec
// for every test binary, and each binary is pushed to the device, run and then removed.
//
// With -exec, go test runs the binaries through the given program instead, and they're built for this machine's architecture.
package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// execEnv is set when go test calls this command as go_android_GOARCH_exec.
const execEnv = "ANDROIDTEST_EXEC"

func main() {
	var err error
	if os.Getenv(execEnv) == "" {
		err = goTest(os.Args[1:])
	} else {
		err = execOnDevice(os.Args[1], os.Args[2:])
	}

	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		os.Exit(exitErr.ExitCode())
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "androidtest:", err)
		os.Exit(1)
	}
}

func goTest(args []string) error {
	var err error
	onDevice := !hasExecFlag(args)
	goarch := runtime.GOARCH
	if onDevice {
		goarch, err = deviceGoarch()
		if err != nil {
			return err
		}
	}

	buildAndroidAPI, err = strconv.Atoi(os.Getenv("ANDROID_API"))
	if err != nil {
		return fmt.Errorf("invalid ANDROID_API: %w", err)
	}
	// Like gomobile bind, report NDK errors through ndkRoot, because envInit ignores them.
	if err := envInit(); err != nil {
		return err
	}
	if _, err := ndkRoot(targetInfo{platform: "android", arch: goarch}); err != nil {
		return err
	}

	cmd := exec.Command("go", append([]string{"test"}, args...)...)
	cmd.Env = append(os.Environ(), androidEnv[goarch]...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if onDevice {
		// go test runs test binaries through go_GOOS_GOARCH_exec if it finds one in PATH,
		// so link this command into a temporary directory under that name.
		self, err := os.Executable()
		if err != nil {
			return err
		}
		dir, err := os.MkdirTemp(filepath.Dir(self), "")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		if err := os.Link(self, filepath.Join(dir, "go_android_"+goarch+"_exec"+filepath.Ext(self))); err != nil {
			return err
		}
		cmd.Env = append(cmd.Env, "PATH="+dir+string(filepath.ListSeparator)+os.Getenv("PATH"), execEnv+"=1")
	}
	return cmd.Run()
}

func hasExecFlag(args []string) bool {
	for _, arg := range args {
		if arg == "-exec" || strings.HasPrefix(arg, "-exec=") {
			return true
		}
	}
	return false
}

// deviceGoarch returns the GOARCH of the attached device.
func deviceGoarch() (string, error) {
	// This also fails right away if no device is attached.
	out, err := adb("shell", "getprop", "ro.product.cpu.abi")
	if err != nil {
		return "", err
	}
	abi := strings.TrimSpace(out)

	for arch, toolchain := range ndk {
		if toolchain.abi == abi {
			return arch, nil
		}
	}
	return "", fmt.Errorf("unsupported device abi %q", abi)
}

func execOnDevice(bin string, args []string) error {
	// The pid keeps binaries of same-named packages from colliding, because go test runs them in parallel.
	remote := fmt.Sprintf("/data/local/tmp/androidtest-%d-%s", os.Getpid(), filepath.Base(bin))
	if _, err := adb("push", bin, remote); err != nil {
		return err
	}
	defer adb("shell", "rm", "-f", remote)

	command := []string{"cd", "/data/local/tmp", "&&", "chmod", "755", remote, "&&", shellQuote(remote)}
	for _, arg := range args {
		command = append(command, shellQuote(arg))
	}

	// adb shell passes on the exit code of the remote command.
	cmd := exec.Command("adb", append([]string{"shell"}, command...)...)
	// Like go_android_exec, wrap the writers so the output goes through a pipe of this process.
	// That way a hanging adb can't hold go test's output open after go test kills this process on a timeout.
	cmd.Stdout = struct{ io.Writer }{os.Stdout}
	cmd.Stderr = struct{ io.Writer }{os.Stderr}
	return cmd.Run()
}

// shellQuote quotes s for the device shell, because adb shell joins its arguments into a single command line.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// adb runs adb quietly, because its output would otherwise mix with the test output.
func adb(args ...string) (string, error) {
	out, err := exec.Command("adb", args...).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("adb %s: %v: %s", strings.Join(args, " "), err, bytes.TrimSpace(out))
	}
	return string(out), nil
}
