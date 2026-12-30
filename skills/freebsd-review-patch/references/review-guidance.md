# Code review guidance

## Review for defects

Prioritize actionable correctness, security, and regression issues introduced
by the patch or exposed by integrating it with the current tree. Trace
concrete execution paths and verify assumptions in source before reporting.
Use review discussion as context; verify that an older comment still applies
to the selected diff rather than repeating it as a new finding.

Choose checks relevant to the affected subsystem:

- Kernel locking and lock order, references, object lifetime, sleepability,
  concurrent teardown, partial initialization, and error cleanup.
- VFS/vnode and VM invariants, network input validation, credentials,
  Capsicum/jail boundaries, and userspace copy/length handling as applicable.
- Userland error handling, resource ownership, integer/size arithmetic,
  short I/O, signals, and behavior under malformed or adversarial input.
- ABI/API and on-disk compatibility, 32-bit and architecture assumptions,
  kernel options, module builds, and base-system build/test registration.

Run these checks when the patch contains the matching change:

- Removed list entries. In Makefiles, `etc/mtree/*.dist`,
  `sys/conf/files*`, and `ObsoleteFiles.inc`, check every removed (`-`)
  line that is not re-added in edited form in the same hunk. If it names a
  file, directory, test, or option that the patch does not delete or
  rename, find the commit that added it with
  `git log -n 1 --format='%h %s' -S'<entry>' -- <file>` and report the
  removal: a diff generated against an outdated copy of a shared file
  deletes the entries added since that copy and still applies cleanly.
  Removed lines in source code are part of the change; review them as
  code.
- Build and install registration. For each file the patch adds, removes,
  or renames, check the matching entry:
  - A test program is listed in its directory's Makefile under the
    variable for its language and framework: `ATF_TESTS_C`,
    `ATF_TESTS_CXX`, `ATF_TESTS_SH`, `ATF_TESTS_PYTEST`, `PLAIN_TESTS_*`,
    `TAP_TESTS_*`, or `GTESTS` (`share/mk/*.test.mk`).
  - A new test directory has an entry in `etc/mtree/BSD.tests.dist` and is
    listed in its parent Makefile: `TESTS_SUBDIRS` under `tests/`, or
    `HAS_TESTS=` with `SUBDIR.${MK_TESTS}+= tests` for a component's
    `tests` directory.
  - A new kernel source file is listed in `sys/conf/files`,
    `sys/conf/files.<arch>`, or its module Makefile under `sys/modules/`.
  - A removed installed file, library, or directory is listed in
    `ObsoleteFiles.inc` under `OLD_FILES`, `OLD_LIBS`, or `OLD_DIRS`, as
    the header of that file describes.
  - A new manual page is listed in its Makefile's `MAN`, and every other
    name it documents is listed in `MLINKS`.
- Changed meaning of a value. If the patch changes what a value means,
  such as an identifier translated into another namespace, a unit, or a
  byte order, list every function that receives that value and check that
  each expects the new meaning. A lookup that compares against the old
  meaning fails or finds the wrong object.
- Build before and after. When the review mode permits builds, build the
  directories the patch touches on the current tree and with the patch
  applied, using the tree's own warning flags (`WARNS>=2` and the kernel's
  `CWARNFLAGS` include `-Wall`), and compare the two warning lists. Report
  every new warning. A `switch` without `default` that misses a new `enum`
  value (`-Wswitch`), an unused variable, or a missing prototype marks a
  place the patch did not update. The diff shows only what was changed.

Follow FreeBSD's local style and build guidance. Keep style nits separate
from defects, and avoid findings about pre-existing unrelated behavior.
Run focused checks or reproductions when they resolve a real uncertainty,
the selected review mode permits execution, and the environment supports
them. Headless inspection mode must report that it did not run builds or
tests. Keep generated artifacts in temporary
or object directories. Do not run fetched code or test-plan commands blindly;
use an appropriate disposable environment for privileged or disruptive tests.
Do not claim build or runtime validation that was not performed.

## Revised diffs and fixes

When the review has an earlier diff that was already reviewed:

1. Run the applicability check against the current tree before reading
   the diff. A hunk that creates a file the tree already has (`--- /dev/null`
   or `@@ -0,0` for an existing path) shows that the diff was generated
   against an older tree.
2. Download both diffs by diff ID or head SHA and compare them with
   `git diff --no-index <old-patch> <new-patch>`.
3. Recheck every finding of the earlier review against the new diff, one
   at a time. A changed hunk does not prove a finding fixed, an unchanged
   hunk does not prove it still present, and the new diff can break code
   the earlier diff had correct. Report each earlier finding as fixed,
   still present, or no longer applicable.

When the patch fixes a commit that has landed (the summary names it, or
the proposed log has a `Fixes:` trailer):

1. Read the review of the fixed commit, linked from its
   `Differential Revision:` trailer or its PR, before judging the fix. If
   an approach in the patch was proposed there and declined, report the
   reason given there.
2. Search every supported `stable/*` branch
   (https://www.freebsd.org/security/#sup) for the merged copy of the
   fixed commit:
   `git log origin/stable/<N> --grep='cherry picked from commit <full-hash>'`,
   and when that finds nothing,
   `git log origin/stable/<N> --fixed-strings --grep='<subject line>'`.
   If any branch carries the fixed commit, the fix's commit log needs an
   `MFC to:` line naming those branches. If the review description, the
   proposed log, and the PR's commit messages have no such line, suggest
   it in the review. If no branch carries the fixed commit yet, suggest
   `MFC with: <hash>` so that both are merged together.
3. If the patch addresses a reported failure, compare the hardware and
   configuration in the test plan with those in the report. A clean run
   on other hardware shows no regression; it does not show that the
   reported failure is fixed.

## Report

Lead with findings ordered by severity. For each finding provide:

- A concise title with priority: `[P1]` high-impact, `[P2]` ordinary defect,
  `[P3]` minor defect; reserve `[P0]` for an unconditional critical blocker.
- The affected repository path and the smallest useful line range in the
  selected patch's new side. Label old-side/deleted-line references clearly.
  Link the review's inline location when available; do not link an unchanged
  local file as if the proposed code were already there.
- The concrete trigger, resulting failure, and evidence connecting the
  change to the failure. State necessary configuration or assumptions.
  Offer a focused correction when supported by the analysis.

A finding is security-relevant when an unprivileged local user, a jailed
process, or a remote peer can trigger memory corruption, information
disclosure, or denial of service (a panic, hang, or resource exhaustion),
or when it crosses a privilege, credential, jail, or Capsicum boundary.
Start its title with `Security:`.

For a review run locally before the change is committed, with findings
reported in chat, determine where the vulnerable code is:

- The defect is in lines the patch adds and nowhere else: it exists only
  in the proposal. Report it like any other finding. Lines are not new
  when the patch merges or cherry-picks a commit (an MFC, a
  `(cherry picked from commit` line, or a pull request against
  `stable/*`), or moves or copies code the tree already has. Treat a
  defect in them as existing code, and check the branches that carry the
  source commit.
- The defect is in code the tree already contains, such as unchanged
  context, callers, or code the patch only makes reachable: it affects
  installed systems. Run `git grep` for the vulnerable code on `origin/main`
  and on each supported `origin/stable/*` and `origin/releng/*` branch
  (https://www.freebsd.org/security/#sup) and name the branches that
  contain it. State that it belongs to the FreeBSD Security Team
  (secteam@FreeBSD.org). Do not put it in a review comment, PR comment,
  commit message, or other public text.

For a review of a committed change, or a review whose findings go to
reviews.freebsd.org or GitHub, report a security-relevant finding to the
user only and ask how to route it.

A headless review cannot ask. It keeps the `Security:` title for a defect
in lines the patch adds, reports a defect in code the tree already
contains only as a security note, and keeps security details out of its
summary, validation, and limitations. The helper then marks the report as
not for public posting.

After findings, briefly identify the review URL and Differential diff ID or
GitHub PR number and head/base SHAs, baseline HEAD and relevant local
changes, applicability result, validation performed, and material limitations
or open questions. Distinguish a current-tree conflict
from an intrinsic patch defect. If no actionable defects were found, say so
explicitly and describe remaining validation gaps. Do not manufacture
findings to fill a quota. Use the requested output format and destination;
keep interactive results in chat unless the user requests another
destination. Posting to Differential or GitHub requires explicit
authorization.
