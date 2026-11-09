# Repository guidance

<!-- Installed as AGENTS.md in a FreeBSD source checkout. -->

This repository is the FreeBSD base system source tree, not the ports tree.
Keep changes focused on the requested subsystem and follow nearby code and
build conventions. Read any applicable nested `AGENTS.md` before editing.
Preserve unrelated changes, including untracked files.

## Sources of guidance

- `README.md` describes the source layout.
- `CONTRIBUTING.md` describes contribution, review, and submission rules.
- `UPDATING` records compatibility and upgrade requirements. Read relevant
  entries before changing build, installation, or upgrade behavior.
- `share/man/man7/build.7` documents the build system; `tests/README` and
  `share/man/man7/tests.7` describe testing.
- `sys/README.md` describes kernel organization and configurations.
- Prefer documentation in this checkout when installed manual pages describe
  a different FreeBSD revision.

## Source layout

- `sys/`: kernel, drivers, filesystems, networking, architecture support,
  and modules. Public kernel interfaces generally live in `sys/sys/`.
- `bin/`, `sbin/`, `usr.bin/`, `usr.sbin/`, `libexec/`: base utilities and
  daemons, usually with their manual pages and tests nearby.
- `lib/` and `include/`: libraries and installed headers.
- `stand/`: boot loaders; `etc/`: system configuration templates.
- `share/`: shared resources, manual pages, and BSD make infrastructure.
- `tests/`: test suite infrastructure and cross-subsystem tests. Also look
  for tests alongside the affected component and under `tools/test/`.
- `tools/`: development utilities and additional tests; `release/` and
  `packages/`: release and base package build machinery.
- `contrib/`, `crypto/`, and imported subtrees under `sys/` and `cddl/`:
  check upstream ownership and local integration rules before editing.

## Implementation and style

- Follow `style(9)` (`share/man/man9/style.9`) for native C code and the
  surrounding subsystem's conventions. Use tabs for indentation and keep
  lines near 80 columns where practical. Avoid unrelated formatting churn.
- When `clang-format` is available, format changed lines of native code
  with `git clang-format`, which applies the root `.clang-format`. Where
  its output, `checkstyle9.pl`, and `style(9)` disagree, follow `style(9)`
  and the surrounding code.
- Follow `style.Makefile(5)`, `style.mdoc(5)`, and `style.lua(9)` for those
  file types. Base shell scripts use FreeBSD `/bin/sh`; avoid Bash extensions
  and GNU-specific utility assumptions.
- Preserve copyright notices, SPDX identifiers, and imported code style.
  Follow `CONTRIBUTING.md` for changes that belong upstream.
- Change generator inputs rather than only generated outputs. Inspect the
  relevant Makefiles and regenerate derived files with the documented tools.
- After changing `sys/kern/syscalls.master`, run `make sysent` from the
  source root; it also regenerates the 32-bit compatibility files under
  `sys/compat/freebsd32/`. A system call allowed in capability mode
  carries `CAPENABLED` in its `syscalls.master` entry.
- Register added, removed, and renamed files: test programs in their
  directory's Makefile (`ATF_TESTS_*`, `PLAIN_TESTS_*`, `TAP_TESTS_*`,
  `GTESTS`); new test directories in `etc/mtree/BSD.tests.dist` and in
  the parent Makefile (`TESTS_SUBDIRS`, or `HAS_TESTS=` with
  `SUBDIR.${MK_TESTS}+= tests`); kernel sources in `sys/conf/files*` or
  the module Makefile under `sys/modules/`; removed installed files,
  libraries, and directories in `ObsoleteFiles.inc`; manual pages in
  `MAN` and their additional names in `MLINKS`.
- Edit these lists in the current checkout rather than copying them from
  another revision. Check that `git diff` removes no entry for a file the
  change keeps.
- Preserve userland ABI, kernel interfaces, on-disk formats, and documented
  behavior unless the task requires a change. Inspect compatibility paths,
  architecture assumptions, and callers when changing shared interfaces.
- For kernel work, check locking, reference ownership, object lifetime,
  sleepability, error cleanup, and teardown paths. Account for concurrent
  operations and partial initialization rather than only the success path.
- Update relevant manual pages when interfaces or behavior change. Use
  one sentence per source line in mdoc and follow the repository's rules
  for document dates.

## Building and validation

Use FreeBSD's BSD make infrastructure, not GNU make. Check the host OS,
architecture, available toolchain, and local build configuration first.
On non-FreeBSD hosts, consult `tools/build/make.py` and its prerequisites;
do not assume native build commands work unchanged.

Choose validation that exercises the change. Start with the affected
component and relevant tests, then broaden for shared headers, libraries,
kernel interfaces, or build infrastructure changes. Documentation-only
changes do not require a world or kernel build.

Typical commands on a configured FreeBSD build host, from the source root:

```sh
# Build a userland component using its existing Makefile.
make -C usr.bin/example obj
make -C usr.bin/example all

# Broader builds when warranted; choose a suitable job count.
make -j4 buildworld
make -j4 buildkernel KERNCONF=GENERIC

# Run the relevant installed test subtree and inspect its results.
kyua test -k /usr/tests/usr.bin/example/Kyuafile
kyua report --results-file=/usr/tests/usr.bin/example

# Check the working diff for whitespace errors.
git diff --check
```

Replace `example` with the affected component. For cross builds, specify
the appropriate `TARGET` and `TARGET_ARCH`; select a suitable `KERNCONF`
for kernel work. Keep build products in object directories and temporary
artifacts outside the source tree. Do not run `universe` or `tinderbox`
as a routine check for a small change.

- Inspect a component's test Makefile before using `make check`. Ensure
  tests exercise newly built binaries or the changed kernel; installed
  `/usr/tests` may otherwise exercise an older system.
- Without `--results-file`, `kyua report` reads the latest results of the
  test suite rooted at the current directory, not those of the last
  `kyua test` run. Pass the directory that holds the `Kyuafile`.
- `ATF_TESTS_SH` sources are built into test programs with an `atf-sh`
  interpreter line. Run the built or installed program; a `.sh` source
  copied into `/usr/tests` is an invalid test program.
- Add regression coverage for behavior changes where practical, using
  existing ATF/Kyua conventions and the registration listed under
  Implementation and style. Include failure and cleanup paths when
  relevant.
- Run `tools/build/checkstyle9.pl` on relevant source diffs as described
  in `CONTRIBUTING.md`; review findings against the style guide. Every
  run begins with the same "highly experimental" warning, which is not a
  finding. Fix each reported error or document the exception as
  `CONTRIBUTING.md` requires; code that keeps the style of the source it
  was imported from is the expected exception.
- Test kernel changes on a kernel with `INVARIANTS` and `WITNESS`.
  `GENERIC` on `main` enables them through `sys/conf/std.debug`; on stable
  branches it does not, so include `std.debug` in the kernel configuration.
- To produce a compilation database for a source build, point the build
  at a directory whose compiler programs are wrappers that log their
  arguments (with `tools/build/make.py`, through `--cross-bindir`).
  `LD_PRELOAD` tracers such as `bear` have produced an empty database for
  `buildkernel` run through `make.py`.
- For manual page changes, run `mandoc -Tlint` and, when available, `igor`.
  For shell changes, run an appropriate syntax check such as `sh -n`.
- Use a disposable VM or other suitable isolated test environment for
  kernel panic reproductions, destructive filesystem tests, and tests that
  alter system networking or storage.
- Treat installation, module loading, rebooting, and changes to the running
  host as separate from building. Perform them only within the task's
  authorized scope; use a staging `DESTDIR` when appropriate.
- Report what was tested, the relevant configuration, and results. State
  unavailable checks and remaining limitations explicitly; a successful
  compile alone does not establish runtime correctness.

## Security issues

If the work finds a vulnerability in code that the tree already contains,
report it to the user and keep it out of public reviews, pull requests,
issues, and commit messages. FreeBSD receives such reports privately at
secteam@FreeBSD.org (https://www.freebsd.org/security/).
