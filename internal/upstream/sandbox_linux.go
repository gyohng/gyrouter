package upstream

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"slices"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// What Landlock can refuse on a file, and on top of that on a directory.
const (
	reads  = unix.LANDLOCK_ACCESS_FS_EXECUTE | unix.LANDLOCK_ACCESS_FS_READ_FILE
	writes = unix.LANDLOCK_ACCESS_FS_WRITE_FILE | unix.LANDLOCK_ACCESS_FS_TRUNCATE
	inDirs = unix.LANDLOCK_ACCESS_FS_READ_DIR

	makes = unix.LANDLOCK_ACCESS_FS_REMOVE_DIR | unix.LANDLOCK_ACCESS_FS_REMOVE_FILE |
		unix.LANDLOCK_ACCESS_FS_MAKE_CHAR | unix.LANDLOCK_ACCESS_FS_MAKE_DIR |
		unix.LANDLOCK_ACCESS_FS_MAKE_REG | unix.LANDLOCK_ACCESS_FS_MAKE_SOCK |
		unix.LANDLOCK_ACCESS_FS_MAKE_FIFO | unix.LANDLOCK_ACCESS_FS_MAKE_BLOCK |
		unix.LANDLOCK_ACCESS_FS_MAKE_SYM | unix.LANDLOCK_ACCESS_FS_REFER
)

// devices are those that lead nowhere. The terminals of other accounts are not among them.
var devices = []string{"/dev/null", "/dev/zero", "/dev/full", "/dev/random", "/dev/urandom",
	"/dev/tty", "/dev/ptmx"}

// Confine is gyrouter run as its own helper: it gives up everything but what the arguments
// leave it — home to write, the rest to read — and then becomes the command after the --.
func Confine(args []string) error {
	at := slices.Index(args, "--")
	if at < 1 || at == len(args)-1 {
		return errors.New("usage: gyrouter confine <home> [readable…] -- <command…>")
	}

	home, readable, argv := args[0], args[1:at], args[at+1:]

	// The rules bind the thread that asks for them, and it is that thread that has to
	// become the command.
	runtime.LockOSThread()

	abi, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, 0, 0,
		unix.LANDLOCK_CREATE_RULESET_VERSION)
	if errno != 0 {
		return fmt.Errorf("this kernel has no Landlock: %w", errno)
	}

	set := unix.LandlockRulesetAttr{Handled_access_fs: reads | writes | inDirs | makes}

	// Each kernel refuses what it does not know yet. Without the first a rename to another
	// directory fails, and programs copy instead; the second is what the filter below is for.
	if abi < 2 {
		set.Handled_access_fs &^= unix.LANDLOCK_ACCESS_FS_REFER
	}
	if abi < 3 {
		set.Handled_access_fs &^= unix.LANDLOCK_ACCESS_FS_TRUNCATE
	}
	if abi >= 6 {
		set.Scoped = unix.LANDLOCK_SCOPE_SIGNAL | unix.LANDLOCK_SCOPE_ABSTRACT_UNIX_SOCKET
	}

	ruleset, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET,
		uintptr(unsafe.Pointer(&set)), unsafe.Sizeof(set), 0)
	if errno != 0 {
		return fmt.Errorf("landlock: %w", errno)
	}

	allow := func(path string, access uint64) error {
		fd, err := unix.Open(path, unix.O_PATH|unix.O_CLOEXEC, 0)
		if err != nil {
			return nil // not every system has it
		}
		defer unix.Close(fd)

		var info unix.Stat_t
		if unix.Fstat(fd, &info) == nil && info.Mode&unix.S_IFMT != unix.S_IFDIR {
			access &= reads | writes
		}

		rule := unix.LandlockPathBeneathAttr{
			Allowed_access: access & set.Handled_access_fs, Parent_fd: int32(fd),
		}

		_, _, errno := unix.Syscall6(unix.SYS_LANDLOCK_ADD_RULE, ruleset,
			unix.LANDLOCK_RULE_PATH_BENEATH, uintptr(unsafe.Pointer(&rule)), 0, 0, 0)
		if errno != 0 {
			return fmt.Errorf("landlock: %s: %w", path, errno)
		}

		return nil
	}

	for _, path := range append(readable, "/proc") {
		if err := allow(path, reads|inDirs); err != nil {
			return err
		}
	}

	for _, path := range devices {
		if err := allow(path, reads|writes); err != nil {
			return err
		}
	}

	if err := allow(home, reads|writes|inDirs|makes); err != nil {
		return err
	}

	dropCapabilities()

	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		return err
	}

	if _, _, errno := unix.Syscall(unix.SYS_LANDLOCK_RESTRICT_SELF, ruleset, 0, 0); errno != 0 {
		return fmt.Errorf("landlock: %w", errno)
	}

	if err := filter(); err != nil {
		return err
	}

	return syscall.Exec(argv[0], argv, os.Environ())
}

// dropCapabilities leaves root, which gyrouter is in a container, what it takes to handle the
// files in a home, whoever owns them. Anybody else has none to lose.
func dropCapabilities() {
	kept := []uintptr{unix.CAP_CHOWN, unix.CAP_DAC_OVERRIDE, unix.CAP_FOWNER}

	for c := range uintptr(unix.CAP_LAST_CAP + 1) {
		if !slices.Contains(kept, c) {
			_ = unix.Prctl(unix.PR_CAPBSET_DROP, c, 0, 0, 0)
		}
	}

	_ = unix.Prctl(unix.PR_CAP_AMBIENT, unix.PR_CAP_AMBIENT_CLEAR_ALL, 0, 0, 0)
}

// filter refuses the system calls that lead around Landlock: a socket to a service of this
// machine, such as Docker's, which is no file to it, and truncation, which it knows since
// Linux 6.2.
func filter() error {
	arch := map[string]uint32{"amd64": unix.AUDIT_ARCH_X86_64, "arm64": unix.AUDIT_ARCH_AARCH64}
	if arch[runtime.GOARCH] == 0 {
		return errors.New("the Landlock sandbox is for amd64 and arm64")
	}

	const (
		nr, archOf, arg = 0, 4, 16 // offsets into what the filter is shown of a call
		x32             = 0x40000000
	)

	load := func(at uint32) unix.SockFilter {
		return unix.SockFilter{Code: unix.BPF_LD | unix.BPF_W | unix.BPF_ABS, K: at}
	}
	unless := func(op uint16, k uint32, skip int) unix.SockFilter {
		return unix.SockFilter{Code: unix.BPF_JMP | unix.BPF_K | op, K: k, Jf: uint8(skip)}
	}
	refuse := func(errno unix.Errno) unix.SockFilter {
		return unix.SockFilter{Code: unix.BPF_RET, K: unix.SECCOMP_RET_ERRNO | uint32(errno)}
	}
	allow := unix.SockFilter{Code: unix.BPF_RET, K: unix.SECCOMP_RET_ALLOW}

	// flags looks at bits of an argument, and refuses the call where they are as given.
	flags := func(call uint32, n uint32, mask, are uint32) []unix.SockFilter {
		return []unix.SockFilter{
			unless(unix.BPF_JEQ, call, 5),
			load(arg + 8*n),
			{Code: unix.BPF_ALU | unix.BPF_AND | unix.BPF_K, K: mask},
			unless(unix.BPF_JEQ, are, 1),
			refuse(unix.EACCES),
			allow,
		}
	}

	program := []unix.SockFilter{
		load(archOf),
		{Code: unix.BPF_JMP | unix.BPF_K | unix.BPF_JEQ, K: arch[runtime.GOARCH], Jt: 1},
		refuse(unix.ENOSYS), // a 32-bit program, whose calls have other numbers
		load(nr),
		unless(unix.BPF_JGE, x32, 1), refuse(unix.ENOSYS),
		unless(unix.BPF_JEQ, unix.SYS_IO_URING_SETUP, 1), refuse(unix.ENOSYS),
		unless(unix.BPF_JEQ, unix.SYS_OPENAT2, 1), refuse(unix.ENOSYS),
		unless(unix.BPF_JEQ, unix.SYS_TRUNCATE, 1), refuse(unix.EACCES),
	}

	const all = ^uint32(0)
	program = append(program, flags(unix.SYS_SOCKET, 0, all, unix.AF_UNIX)...)

	// A pair is between the two, but one of datagrams can be connected elsewhere.
	program = append(program, flags(unix.SYS_SOCKETPAIR, 1, 0xf, unix.SOCK_DGRAM)...)

	const how = unix.O_TRUNC | unix.O_ACCMODE // opened to read, and emptied
	program = append(program, flags(unix.SYS_OPENAT, 2, how, unix.O_TRUNC)...)
	if runtime.GOARCH == "amd64" {
		const open = 2
		program = append(program, flags(open, 1, how, unix.O_TRUNC)...)
	}

	program = append(program, allow)

	loaded := unix.SockFprog{Len: uint16(len(program)), Filter: &program[0]}

	_, _, errno := unix.Syscall(unix.SYS_SECCOMP, unix.SECCOMP_SET_MODE_FILTER, 0,
		uintptr(unsafe.Pointer(&loaded)))
	if errno != 0 {
		return fmt.Errorf("seccomp: %w", errno)
	}

	return nil
}
