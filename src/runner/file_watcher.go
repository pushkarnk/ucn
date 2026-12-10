package runner

import (
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/pushkarnk/ucn/src/util"
)

const watchMask = syscall.IN_CREATE | syscall.IN_CLOSE_WRITE | syscall.IN_DELETE | syscall.IN_MOVED_FROM | syscall.IN_MOVED_TO

type callback func(name string, config util.UcnConfig) error

func watch(cb callback, name string, config util.UcnConfig) error {
	fd, err := syscall.InotifyInit1(0)
	if err != nil {
		return err
	}
	defer syscall.Close(fd)

	paths := []string{"."}
	var ignore []string
	if config.Run.Watch != nil {
		if config.Run.Watch.Paths != nil {
			paths = config.Run.Watch.Paths
		}
		ignore = config.Run.Watch.Ignore
	}

	watches := make(map[int32]string)
	for _, path := range paths {
		if err := addWatchRecursive(fd, path, watches, ignore); err != nil {
			return err
		}
	}
	util.Logf("info", "runner", "Watching %d directories for changes", len(watches))

	var buffer [4096]byte
	for {
		n, err := syscall.Read(fd, buffer[:])
		if err != nil {
			return err
		}
		for i := 0; i < n; {
			if i+syscall.SizeofInotifyEvent > n {
				return io.ErrUnexpectedEOF
			}
			wd := int32(binary.NativeEndian.Uint32(buffer[i : i+4]))
			mask := binary.NativeEndian.Uint32(buffer[i+4 : i+8])
			eventLen := int(binary.NativeEndian.Uint32(buffer[i+12 : i+16]))
			next := i + syscall.SizeofInotifyEvent + eventLen
			if next > n {
				return io.ErrUnexpectedEOF
			}

			fileName := ""
			if eventLen > 0 {
				fileName = strings.TrimRight(string(buffer[i+syscall.SizeofInotifyEvent:next]), "\x00")
			}
			i = next

			if mask&syscall.IN_Q_OVERFLOW != 0 {
				util.Logf("warn", "runner", "Event queue overflowed, some events may have been lost")
				continue
			}
			if shouldIgnore(fileName, ignore) {
				continue
			}
			dir := watches[wd]
			if dir == "" {
				dir = "?"
			}

			if mask&syscall.IN_ISDIR != 0 && mask&(syscall.IN_CREATE|syscall.IN_MOVED_TO) != 0 {
				newDir := filepath.Join(dir, fileName)
				if err := addWatchRecursive(fd, newDir, watches, ignore); err != nil {
					util.Logf("warn", "runner", "Failed to watch new directory %s: %v", newDir, err)
				}
			}
			if mask&watchMask != 0 {
				util.Logf("info", "runner", "Detected change in %s/%s", dir, fileName)
				if err := cb(name, config); err != nil {
					return err
				}
			}
		}
	}
}

func addWatchRecursive(fd int, path string, watches map[int32]string, ignore []string) error {
	wd, err := syscall.InotifyAddWatch(fd, path, watchMask)
	if err != nil {
		return err
	}
	watches[int32(wd)] = path

	entries, err := os.ReadDir(path)
	if err != nil {
		if !errors.Is(err, syscall.ENOTDIR) {
			util.Logf("warn", "runner", "Cannot open %s for watching: %v", path, err)
		}
		return nil
	}
	for _, entry := range entries {
		if !entry.IsDir() || shouldIgnoreDir(entry.Name(), ignore) {
			continue
		}
		if err := addWatchRecursive(fd, filepath.Join(path, entry.Name()), watches, ignore); err != nil {
			return err
		}
	}
	return nil
}

func shouldIgnore(name string, ignore []string) bool {
	if name == "" || name[0] == '.' || strings.HasSuffix(name, "~") || strings.HasSuffix(name, ".tmp") {
		return true
	}
	allDigits := true
	for i := 0; i < len(name); i++ {
		if name[i] < '0' || name[i] > '9' {
			allDigits = false
			break
		}
	}
	return allDigits || isIgnored(name, ignore)
}

func shouldIgnoreDir(name string, ignore []string) bool {
	if name == "" || name[0] == '.' || strings.HasSuffix(name, ".egg-info") {
		return true
	}
	for _, ignored := range []string{"__pycache__", "vendor", "deps", "obj", "bin"} {
		if name == ignored {
			return true
		}
	}
	return isIgnored(name, ignore)
}

func isIgnored(name string, ignore []string) bool {
	for _, entry := range ignore {
		if name == entry {
			return true
		}
	}
	return false
}
