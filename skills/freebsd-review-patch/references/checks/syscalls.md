<!--
paths: syscalls.master sys/sys/syscallsubr.h sys/sys/sysproto.h sys/compat/freebsd32/**
patch: (?m)^[-+].*(\buap->|\bsys_\w+\(|syscallsubr|uio_resid|iov_len|IOSIZE_MAX)
-->
# System call checks

Read these checks when the patch adds or changes a system call, moves the
body of one into another function, or builds a `uio` from user lengths.
Copy-out under or after a lock is in
[locking and concurrency](locking-and-concurrency.md).

## Argument lost or left constant when a body moves

- **When:** a change moves the body of a system call into another function,
  or makes one function serve two system calls.
- **Check:** does every `uap` member the old body read arrive as an
  argument, and is it used? In a function that serves two system calls, is
  every value that was fixed for one of them an argument (`AT_FDCWD`, a
  `FOLLOW` flag)? Is every parameter used, and does an `enum uio_seg`
  parameter reach `NDINIT()` or the uio?
- **Finding:** the new function hard-codes a value the old caller fixed
  (for example `AT_FDCWD` in a body that now also serves an `*at()` call),
  so one system call silently ignores an argument; or an `enum uio_seg`
  parameter is accepted but a constant `UIO_USERSPACE` reaches `NDINIT()`,
  so a kernel caller's pointer is treated as a user address. The compiler
  reports neither.
- **Fix:** pass the value through, or remove a parameter no caller needs.
  Run the existing tests of every system call the change touches,
  including its `*at()` variants and in-kernel callers.
- **In tree:** `kern_swapoff()` passes its `name_seg` argument to
  `NDINIT()`.

## User length stored in uio_resid

- **When:** a `size_t` length from userland is stored in `uio_resid` or
  `iov_len`.
- **Check:** is it compared with `IOSIZE_MAX` first?
- **Finding:** `uio_resid` is an `ssize_t`; a larger length becomes
  negative there and the kernel panics further down.
- **Fix:** `if (nbytes > IOSIZE_MAX) return (EINVAL);` in the function that
  builds the uio.
- **In tree:** `user_read()` and `kern_pwrite()`.
