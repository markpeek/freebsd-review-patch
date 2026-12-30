<!--
paths: sys/kern/kern_jail.c sys/kern/kern_prot.c sys/kern/kern_priv.c sys/sys/priv.h sys/sys/jail.h sys/sys/ucred.h sys/security/**
patch: \b(priv_check\w*|prison_\w+|p_can(see|signal|sched|debug)|crhold|crfree|crget|crcopy|ucred|cr_[re]?[ug]id|make_dev\w*|cdevsw|d_open|PRIV_\w+)\b
-->
# Credential and jail checks

Read these checks when the patch changes privilege checks, credentials,
jails, access decisions between processes, or device nodes. Each check is
a question to investigate; report a finding only with a concrete trigger
and failure. "In tree" notes were read in `main` at 4dc5ef514432
(2026-11-24).

## Private access rule

- **When:** a subsystem compares uids or gids itself to decide whether one
  process may act on another.
- **Check:** does `p_cansee()`, `p_cansignal()`, `p_cansched()`, or
  `p_candebug()` answer the question? Who is the subject at this call?
- **Finding:** the private rule lacks the jail, MAC, and `P_SUGID` checks.
  `p_candebug()` requires `td == curthread` and returns 0 for the thread's
  own process.
- **Fix:** call the predicate.

## prison_priv_check()

- **When:** a change adds a `PRIV_*` value that a jail may have, or a
  condition in the switch of `prison_priv_check()` in
  `sys/kern/kern_jail.c`.
- **Check:** run `git grep -n 'PRIV_<NAME>' sys/` and read every
  `priv_check()` and `priv_check_cred()` call that passes the privilege.
  Which case labels above the change fall through into it?
- **Finding:** the jail gets every operation behind that privilege, not
  only the one the change is for. A condition without a return governs
  every label that falls into it. Report each call whose operation must
  stay unavailable inside a jail.
- **Fix:** split the privilege; end the cases above with their own return.
- **In tree:** the `VIMAGE` switch tests `prison_check_nfsd()` for three
  NFS labels and then falls into the network list on purpose.

## Credential held by a long-lived object

- **When:** a change stores `crhold()` in an object that outlives the
  process: a socket, a mount, a cache entry.
- **Check:** which event calls `crfree()`, and is it bounded?
- **Finding:** the credential holds its prison; a removed jail stays
  "dying" until then.
- **Fix:** release on a bounded event, or copy the fields needed.
- **In tree:** `so_cred` of a socket is held this way until the socket is
  freed.

## Device node with no check in open

- **When:** a change adds a device whose only access control is the mode of
  its node, or exposes a node in a jail.
- **Check:** does `d_open` call `priv_check()` with a privilege that jails
  are denied?
- **Finding:** whoever can open the node, jail root with the node in its
  devfs ruleset included, gets everything the device does.
- **Fix:** `priv_check()` in `d_open`.
- **In tree:** `ioopen()` calls `priv_check()` and tests the securelevel;
  `memopen()` checks `PRIV_KMEM_READ` for reading, and `PRIV_KMEM_WRITE`
  and the securelevel for writing.
