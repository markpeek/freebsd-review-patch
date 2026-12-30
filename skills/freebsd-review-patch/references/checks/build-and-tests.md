<!--
paths: Makefile* *.mk ObsoleteFiles.inc OptionalObsoleteFiles.inc etc/mtree/** sys/conf/** sys/modules/** tests/** **/tests/** **/*_test.c **/*_test.sh **/*_test.py
patch: (?m)^(new file mode|deleted file mode|rename from|rename to) |KASSERT|MPASS|COMPAT_(FREEBSD[0-9]+|43)|sbrk\(|^\+\s*struct\s+\w+\s*\{
-->
# Build, install, and test checks

Read these checks when the patch adds, removes, or renames a file, edits a
Makefile, build list, or test, adds assertions or structure members, or
moves code under a `COMPAT_*` option. Each check is a question to
investigate; report a finding only with a concrete trigger and failure.
"In tree" notes were read in `main` at 4dc5ef514432 (2026-11-24) and
fabdac3abcbb0 (2026-11-13).

## Removed entry in a build, install, or test list

- **When:** the diff removes a line from a list that the build, the
  installer, or the test runner reads (Makefiles, `etc/mtree/*.dist`,
  `sys/conf/files*`, `ObsoleteFiles.inc`), and does not add it again in
  edited form in the same hunk.
- **Check:** does the entry name a file, directory, test, or option that
  the change keeps? Find the commit that added it:
  `git log -n 1 --format='%h %s' -S'<entry>' -- <file>`.
- **Finding:** the file is no longer built, installed, or run. A diff made
  against an outdated copy of a shared file deletes the newer entries and
  still applies cleanly.
- **Fix:** restore the entry; regenerate the diff against the current file.

Removed lines in source code are part of the change; review them as code.

## File without its entries

- **When:** the change adds, removes, or renames a file, or module code
  starts to call a function in another file.
- **Check:**
  - A kernel source file is listed in `sys/conf/files`,
    `sys/conf/files.<arch>`, and in `SRCS` of each module under
    `sys/modules/` that uses it, for every architecture that builds the
    caller.
  - A test program is listed in its directory's Makefile under the
    variable for its language and framework: `ATF_TESTS_C`,
    `ATF_TESTS_CXX`, `ATF_TESTS_SH`, `ATF_TESTS_PYTEST`, `PLAIN_TESTS_*`,
    `TAP_TESTS_*`, or `GTESTS` (`share/mk/*.test.mk`).
  - A new test directory has an entry in `etc/mtree/BSD.tests.dist` and is
    listed in its parent Makefile: `TESTS_SUBDIRS` under `tests/`, or
    `HAS_TESTS=` with `SUBDIR.${MK_TESTS}+= tests` for a component's
    `tests` directory.
  - A removed installed file, library, or directory is listed in
    `ObsoleteFiles.inc` under `OLD_FILES`, `OLD_LIBS`, or `OLD_DIRS`, as
    the header of that file describes, or in
    `tools/build/mk/OptionalObsoleteFiles.inc` when a build option decides
    about it.
  - A new manual page is listed in its Makefile's `MAN`, and every other
    name it documents is listed in `MLINKS`.
- **Finding:** the file is not built, not installed, or not run, or stays
  on updated systems. A module with a missing source file builds and fails
  at kldload ("symbol ... undefined"); for a module in `loader.conf` that
  is at boot.
- **Fix:** add or remove the entries in the same change.
- **In tree:** `sys/conf/kmod.mk` links the module with `ld -r` (on amd64;
  elsewhere it then links again with `-Bshareable`). Neither link rejects
  undefined symbols; the kernel linker reports them at kldload.

## Test that does not depend on the change

- **When:** the change adds or alters a test, or names test results as
  evidence.
- **Check:** would the test fail without the change? Does it run the newly
  built code and not the installed copy (a test built in its own directory
  links the host's libraries)? Did the case run, or was it skipped?
- **Finding:** a test that passes either way says nothing about the change.
  A skipped ATF case exits 0, so a script that looks at the exit status
  counts it as passed.
- **Fix:** make the test reach the changed code, and run it once against
  the unfixed code; report passed, failed, and skipped separately.
- **In tree:** `skip()` in `contrib/atf/atf-c/tc.c` exits with
  `EXIT_SUCCESS` and writes "skipped" to the result file.

## Unmapped test address taken from sbrk()

- **When:** a test needs an address that is not mapped, or measures the
  heap with `sbrk()`.
- **Check:** does it derive the address from `sbrk(0)`?
- **Finding:** libc exports `sbrk()` only on amd64, arm, i386, powerpc,
  and powerpc64, so the test is compiled out or skipped on the others, and
  the log of 4a6091a88701 (for the `telldir_leak` test) says it will not
  be exported in future. That the page after the break is unmapped is
  luck.
- **Fix:** `mmap()` one page, `munmap()` it, and use that address.
- **In tree:** `mlock_err` in
  `contrib/netbsd-tests/lib/libc/sys/t_mlock.c` (74ec4ca76b97).

## Existing behavior moved under a COMPAT_* option

- **When:** a change puts code that was always built under
  `#ifdef COMPAT_FREEBSD<N>` or `COMPAT_43`.
- **Check:** do the tests of that behavior accept that it is absent? Is
  `errno` compared before any other library call?
- **Finding:** the test fails on a kernel built without the option
  (ef726c645300). `feature_present()` can overwrite `errno`
  (`sysctlbyname()` fails when the feature is absent), so a comparison of
  `errno` after it tests the wrong call (acd270c8c654).
- **Fix:** where `feature_present("compat_freebsd<N>")` is false, accept
  the documented error. `COMPAT_43` has no feature node, so there accept
  the error unconditionally. Compare `errno` first.
- **In tree:** `modstat_v1` and `modstat_v2` in
  `tests/sys/kern/module_test.c`.

## Assertions that were never compiled

- **When:** the change adds or imports code with `KASSERT()` or `MPASS()`,
  and the evidence is a build without `INVARIANTS`, or of a stable
  branch's `GENERIC`.
- **Check:** was a kernel with `INVARIANTS` built? And one without it, for
  variables that only an assertion uses?
- **Finding:** without `INVARIANTS` the expression is not compiled; an
  error in it breaks someone else's debug build. A variable only an
  assertion uses breaks the build without `INVARIANTS`.
- **Fix:** build both configurations.
- **In tree:** `GENERIC` on amd64 includes `std.debug` (`INVARIANTS`,
  `WITNESS`) on `main`. `GENERIC` on `stable/14` and `stable/15` sets
  neither.

## Layout claimed, not measured

- **When:** a change adds a member to a structure and says that the size or
  the layout stays the same.
- **Check:** was the layout read from the compiled type (`ptype /o` in gdb,
  or pahole) on an LP64 architecture and on a 32-bit one?
- **Finding:** padding differs by architecture. A member that fits a hole
  on LP64 can grow the structure on a 32-bit architecture.
- **Fix:** measure both; place the member at its natural alignment.

## CFLAGS assigned, not extended

- **When:** a Makefile in the base system sets `CFLAGS`, `CXXFLAGS`, or
  `LDFLAGS`.
- **Check:** is the assignment `+=`?
- **Finding:** `sys.mk` sets the default and reads `make.conf` and
  `src.conf` before the Makefile, so `CFLAGS=` drops everything they put
  there, and the directory is built with other flags than the rest of the
  tree.
- **Fix:** `CFLAGS+=`.
- **In tree:** `lib/libpam/modules/pam_krb5/Makefile` since 9e99355a33f2.
