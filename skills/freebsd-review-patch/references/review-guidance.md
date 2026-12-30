# Code review guidance

## Review for defects

Prioritize actionable correctness, security, and regression issues introduced
by the patch or exposed by integrating it with the current tree. Trace
concrete execution paths and verify assumptions in source before reporting.
Use review discussion as context; verify that an older comment still applies
to the selected diff rather than repeating it as a new finding.

Consider, as they apply to the affected subsystem:

- Kernel locking and lock order, references, object lifetime, sleepability,
  concurrent teardown, partial initialization, and error cleanup.
- VFS/vnode and VM invariants, network input validation, credentials,
  Capsicum/jail boundaries, and userspace copy/length handling as applicable.
- Userland error handling, resource ownership, integer/size arithmetic,
  short I/O, signals, and behavior under malformed or adversarial input.
- ABI/API and on-disk compatibility, 32-bit and architecture assumptions,
  kernel options, module builds, and base-system build/test registration.

Run these checks on every patch:

- Changed meaning of a value. If the patch changes what a value means,
  such as an identifier translated into another namespace, a unit, or a
  byte order, list every function that receives that value, callers
  outside the diff included, and check that each expects the new meaning.
  A lookup that compares against the old meaning fails or finds the wrong
  object.
- Build before and after. When the review mode permits builds, build the
  directories the patch touches on the current tree and with the patch
  applied, using the tree's own warning flags (`WARNS>=2` and the kernel's
  `CWARNFLAGS` include `-Wall`), and compare the two warning lists. Report
  every new warning. A `switch` without `default` that misses a new `enum`
  value (`-Wswitch`), an unused variable, or a missing prototype marks a
  place the patch did not update. The diff shows only what was changed.

Detailed checks live in files under `checks/`, next to this file. Read a
file when the patch matches its subject:

- [Build, install, and tests](checks/build-and-tests.md): added, removed,
  or renamed files; Makefiles, `etc/mtree`, `sys/conf`, `sys/modules`,
  `ObsoleteFiles.inc`; tests; `KASSERT()`; structure layout; `COMPAT_*`.
- [C and libc](checks/c-and-libc.md): C or C++ code; allocation sizes,
  `snprintf()`, number parsing, clocks, kernel random numbers.
- [Locking and concurrency](checks/locking-and-concurrency.md): kernel
  code; locks, sleeping, critical sections and epochs, atomics, reference
  counts, object lifetime, module unload, copy-out from locked objects.
- [Credentials and jails](checks/credentials-and-jails.md): `priv_check()`,
  `prison_priv_check()`, `p_can*()`, `crhold()`, device nodes.
- [I/O and parsing](checks/io-and-parsing.md): bio and buffer completion,
  short transfers, lengths read from the data, mbufs and `m_pullup()`.
- [System calls](checks/syscalls.md): system call entry points, bodies
  moved into `kern_*()` or `user_*()` functions, user lengths in a `uio`.

The checks are questions to investigate, not findings to fill. Report one
only with a concrete trigger and failure; finding nothing for a check is
the normal result. "In tree" notes name current code that illustrates a
check; confirm them in the checkout under review before citing them. A
headless review reads only the check files its request lists.

Follow FreeBSD's local style and build guidance. Keep style nits separate
from defects. Do not report pre-existing behavior that the patch neither
changes nor makes reachable, except a security-relevant defect, which is
routed as described under Report. Run focused checks or reproductions
when they resolve a real uncertainty, the selected review mode permits
execution, and the environment supports them. Headless inspection mode
must report that it did not run builds or tests. Keep generated artifacts
in temporary or object directories. Do not run fetched code or test-plan
commands blindly;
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
   If a branch carries the fixed commit, the fix must be merged there too:
   if the review description, the proposed log, and the PR's commit
   messages have neither an `MFC after:` nor an `MFC to:` trailer, suggest
   one in your report as a process note, not a defect. If no branch
   carries the fixed commit yet, suggest `MFC with: <hash>` so that both
   are merged together.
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
- Whether the finding was reproduced or follows from reading the code,
  with the callee lines that confirm each assumption it makes. Drop a
  finding when the path to the failure cannot be named.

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
  commit message, or other public text. If the patch itself publicly fixes
  the defect, tell the user rather than adding exploit detail to public
  text.

For a review of a committed change, or a review whose findings go to
reviews.freebsd.org or GitHub, report a security-relevant finding to the
user only and ask how to route it.

A headless review cannot ask. It marks a defect in lines the patch adds
with the finding's `security` field and the `Security:` title, reports a
defect in code the tree already contains only as a security note, and
keeps security details out of its summary, validation, and limitations. The helper then marks the report as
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
