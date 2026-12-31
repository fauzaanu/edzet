package updater

import (
	"bytes"
	"context"
	"debug/elf"
	"debug/macho"
	"debug/pe"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const bundleID = "com.edzet.app"

// plistStrings reads the top-level string values of an XML property list.
func plistStrings(data []byte) (map[string]string, error) {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	values := map[string]string{}
	depth, key := 0, ""
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			return values, nil
		}
		if err != nil {
			return nil, errors.New("the app's Info.plist is unreadable")
		}
		switch element := token.(type) {
		case xml.StartElement:
			depth++
			// plist is depth 1, its dictionary 2 and the dictionary's own
			// keys and values 3.
			if depth != 3 {
				continue
			}
			switch element.Name.Local {
			case "key", "string":
				var text string
				if err := decoder.DecodeElement(&text, &element); err != nil {
					return nil, errors.New("the app's Info.plist is unreadable")
				}
				depth--
				if element.Name.Local == "key" {
					key = text
				} else if key != "" {
					values[key], key = text, ""
				}
			default:
				key = ""
			}
		case xml.EndElement:
			depth--
		}
	}
}

// checkBundle validates a staged Edzet.app before it may replace anything.
func (u *Updater) checkBundle(ctx context.Context, app, version string) error {
	data, err := os.ReadFile(filepath.Join(app, "Contents", "Info.plist"))
	if err != nil {
		return errors.New("the download is not an Edzet app")
	}
	values, err := plistStrings(data)
	if err != nil {
		return err
	}
	if values["CFBundleIdentifier"] != bundleID {
		return fmt.Errorf("the download has bundle identifier %q, not %s", values["CFBundleIdentifier"], bundleID)
	}
	if got := values["CFBundleShortVersionString"]; got != strings.SplitN(version, "-", 2)[0] && got != version {
		return fmt.Errorf("the download is version %q, not %s", got, version)
	}
	executable := values["CFBundleExecutable"]
	if executable == "" || executable != filepath.Base(executable) {
		return errors.New("the app names no executable")
	}
	if err := u.checkExecutable(filepath.Join(app, "Contents", "MacOS", executable)); err != nil {
		return err
	}
	// When packaged with the Electron layout, verify the bundled edzet-core
	// binary and Electron entrypoint too.
	resourcesDir := filepath.Join(app, "Contents", "Resources")
	if isDir(filepath.Join(resourcesDir, "bin")) || isDir(filepath.Join(resourcesDir, "app")) {
		if err := u.checkExecutable(filepath.Join(resourcesDir, "bin", "edzet-core")); err != nil {
			return fmt.Errorf("the download is missing its core executable: %w", err)
		}
		for _, rel := range []string{
			filepath.Join("app", "package.json"),
			filepath.Join("app", "dist", "main.js"),
		} {
			fi, err := os.Lstat(filepath.Join(resourcesDir, rel))
			if err != nil || !fi.Mode().IsRegular() || fi.Size() == 0 {
				return fmt.Errorf("the download is missing Contents/Resources/%s", filepath.ToSlash(rel))
			}
		}
	}
	return u.signature(ctx, app)
}

// checkAppDir validates a staged Windows or Linux Electron app directory
// (Edzet-windows-<arch>/ or Edzet-linux-<arch>/) before it may replace
// anything.
func (u *Updater) checkAppDir(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() {
		return errors.New("the download is not an Edzet app")
	}
	launcher := "edzet"
	core := "edzet-core"
	if u.goos == "windows" {
		launcher = "Edzet.exe"
		core = "edzet-core.exe"
	}
	if err := u.checkExecutable(filepath.Join(dir, launcher)); err != nil {
		return err
	}
	if err := u.checkExecutable(filepath.Join(dir, "resources", "bin", core)); err != nil {
		return fmt.Errorf("the download is missing its core executable: %w", err)
	}
	for _, rel := range []string{
		filepath.Join("resources", "app", "package.json"),
		filepath.Join("resources", "app", "dist", "main.js"),
	} {
		fi, err := os.Lstat(filepath.Join(dir, rel))
		if err != nil || !fi.Mode().IsRegular() || fi.Size() == 0 {
			return fmt.Errorf("the download is missing %s", filepath.ToSlash(rel))
		}
	}
	return nil
}

func (u *Updater) checkExecutable(file string) error {
	info, err := os.Lstat(file)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return errors.New("the download has no Edzet executable")
	}
	if u.goos != "windows" && runtime.GOOS != "windows" && info.Mode()&0o111 == 0 {
		return errors.New("the downloaded Edzet is not executable")
	}
	return u.binary(file)
}

// binaryFor reports whether file is a native executable for the platform.
func binaryFor(file, goos, goarch string) error {
	wrong := fmt.Errorf("the download is not a %s/%s program", goos, goarch)
	arm := goarch == "arm64"
	switch goos {
	case "darwin":
		f, err := macho.Open(file)
		if err != nil {
			return wrong
		}
		defer f.Close()
		if (f.Cpu == macho.CpuArm64) != arm {
			return wrong
		}
	case "linux":
		f, err := elf.Open(file)
		if err != nil {
			return wrong
		}
		defer f.Close()
		if (arm && f.Machine != elf.EM_AARCH64) || (!arm && f.Machine != elf.EM_X86_64) {
			return wrong
		}
	case "windows":
		f, err := pe.Open(file)
		if err != nil {
			return wrong
		}
		defer f.Close()
		if (arm && f.Machine != pe.IMAGE_FILE_MACHINE_ARM64) || (!arm && f.Machine != pe.IMAGE_FILE_MACHINE_AMD64) {
			return wrong
		}
	default:
		return wrong
	}
	return nil
}

// codesignVerify checks the bundle's code signature on macOS.
func codesignVerify(ctx context.Context, app string) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	if err := exec.CommandContext(ctx, "/usr/bin/codesign", "--verify", "--strict", app).Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("the app's code signature does not verify")
	}
	return nil
}
