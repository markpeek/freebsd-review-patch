<!--
paths: sys/kern/syscalls.master sys/sys/syscallsubr.h sys/sys/sysproto.h sys/compat/freebsd32/**
patch: \buap->|\bsys_\w+\(|syscallsubr|uio_resid|iov_len|IOSIZE_MAX
-->
# System call checks

Read these checks when the patch adds or changes a system call, moves the
body of one into another function, or builds a `uio` from user lengths.
Each check is a question to investigate; report a finding only with a
concrete trigger and failure. The checks come from the system call
wrapper series (freebsd-src pull request 2284) and the fixes that
followed it; "In tree" notes were read in `main` at fabdac3abcbb0
(2026-11-13). Copy-out under or after a lock is in
[locking and concurrency](locking-and-concurrency.md).

## Argument lost or left constant when a body moves

- **When:** a change moves the body of a system call into another function,
  or makes one function serve two system calls.
- **Check:** does every `uap` member the old body read arrive as an
  argument, and is it used? In a function that serves two system calls, is
  every value that was fixed for one of them an argument (`AT_FDCWD`, a
  `FOLLOW` flag)? Is every parameter used, and does an `enum uio_seg`
  parameter reach `NDINIT()` or the uio?
- **Finding:** `user_connectat()` was made from the body of `sys_connect()`
  and passed `AT_FDCWD` to `kern_connectat()`, so `connectat(2)` ignored
  its directory descriptor (65e94d4621c8, fixed by 431cc94c0395).
  `kern_undelete()` took `pathseg` and gave `UIO_USERSPACE` to `NDINIT()`
  (7273d80ba18c, fixed by b75412fea1da). The compiler reports neither.
- **Fix:** pass the value through, or remove a parameter no caller needs.
  Run the tests of every system call the change touches;
  `tests/sys/kern/unix_connectat` fails on the first case.
- **In tree:** `user_connectat()` and `kern_undelete()` after the fixes;
  `kern_swapoff()` hands `name_seg` to `NDINIT()`.

## User length stored in uio_resid

- **When:** a `size_t` length from userland is stored in `uio_resid` or
  `iov_len`.
- **Check:** is it compared with `IOSIZE_MAX` first?
- **Finding:** `uio_resid` is an `ssize_t`; a larger length becomes
  negative there and the kernel panics further down (118067f51c11).
- **Fix:** `if (nbytes > IOSIZE_MAX) return (EINVAL);` in the function that
  builds the uio.
- **In tree:** `user_read()`, `kern_pread()`, `kern_write()`,
  `kern_pwrite()`, `user_extattr_list_fd()`, `user_extattr_list_path()`.
