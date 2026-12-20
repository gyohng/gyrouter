package upstream

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// What Landlock can refuse on a file, and on top of that on a directory. Truncation is
// the newest of them and came with Linux 6.2; without it a file opened for reading could
// still be emptied.
const (
	reads = unix.LANDLOCK_ACCESS_FS_EXECUTE | unix.LANDLOCK_ACCESS_FS_READ_FILE

	writes = unix.LANDLOCK_ACCESS_FS_WRITE_FILE | unix.LANDLOCK_ACCESS_FS_TRUNCATE

	inDirs = unix.LANDLOCK_ACCESS_FS_READ_DIR

	makes = unix.LANDLOCK_ACCESS_FS_REMOVE_DIR | unix.LANDLOCK_ACCESS_FS_REMOVE_FILE |
		unix.LANDLOCK_ACCESS_FS_MAKE_CHAR | unix.LANDLOCK_ACCESS_FS_MAKE_DIR |
		unix.LANDLOCK_ACCESS_FS_MAKE_REG | unix.LANDLOCK_ACCESS_FS_MAKE_SOCK |
		unix.LANDLOCK_ACCESS_FS_MAKE_FIFO | unix.LANDLOCK_ACCESS_FS_MAKE_BLOCK |
		unix.LANDLOCK_ACCESS_FS_MAKE_SYM | unix.LANDLOCK_ACCESS_FS_REFER
)

// Confine is gyrouter run as its own helper: it gives up the file system but for what the
// arguments leave it — home and /dev to write, shared and the system around the hidden
// directories to read — and then becomes the command after the --.
func Confine(args []string) error {
	at := slices.Index(args, "--")
	if at < 2 || at == len(args)-1 {
		return errors.New("usage: gyrouter confine <home> <shared> [hidden…] -- <command…>")
	}

	home, shared, hidden, argv := args[0], args[1], args[2:at], args[at+1:]

	// The rules bind the thread that asks for them, and it is that thread that has to
	// become the command.
	runtime.LockOSThread()

	set := unix.LandlockRulesetAttr{Handled_access_fs: reads | writes | inDirs | makes}

	ruleset, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET,
		uintptr(unsafe.Pointer(&set)), unsafe.Sizeof(set), 0)
	if errno != 0 {
		return fmt.Errorf("this kernel has no Landlock that stops truncation: %w", errno)
	}

	allow := func(path string, access uint64) error {
		fd, err := unix.Open(path, unix.O_PATH|unix.O_CLOEXEC, 0)
		if err != nil {
			return nil // gone since it was listed
		}
		defer unix.Close(fd)

		var info unix.Stat_t
		if unix.Fstat(fd, &info) == nil && info.Mode&unix.S_IFMT != unix.S_IFDIR {
			access &= reads | writes
		}

		rule := unix.LandlockPathBeneathAttr{Allowed_access: access, Parent_fd: int32(fd)}

		_, _, errno := unix.Syscall6(unix.SYS_LANDLOCK_ADD_RULE, ruleset,
			unix.LANDLOCK_RULE_PATH_BENEATH, uintptr(unsafe.Pointer(&rule)), 0, 0, 0)
		if errno != 0 {
			return fmt.Errorf("landlock: %s: %w", path, errno)
		}

		return nil
	}

	for _, path := range around("/", hidden) {
		if err := allow(path, reads|inDirs); err != nil {
			return err
		}
	}

	for path, access := range map[string]uint64{
		shared: reads | inDirs, home: reads | writes | inDirs | makes, "/dev": reads | writes | inDirs,
	} {
		if err := allow(path, access); err != nil {
			return err
		}
	}

	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		return err
	}

	if _, _, errno := unix.Syscall(unix.SYS_LANDLOCK_RESTRICT_SELF, ruleset, 0, 0); errno != 0 {
		return fmt.Errorf("landlock: %w", errno)
	}

	return syscall.Exec(argv[0], argv, os.Environ())
}

// around lists what there is under root that holds none of hidden: everything to be seen
// without seeing into them.
func around(root string, hidden []string) []string {
	entries, _ := os.ReadDir(root)

	var out []string

	for _, e := range entries {
		path := filepath.Join(root, e.Name())
		within := func(dir string) bool { return strings.HasPrefix(dir, path+"/") }

		switch {
		case slices.Contains(hidden, path):
		case slices.ContainsFunc(hidden, within):
			out = append(out, around(path, hidden)...)
		default:
			out = append(out, path)
		}
	}

	return out
}
