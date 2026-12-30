<!--
paths: sys/** lib/libthr/**
patch: \b(mtx_\w+|sx_\w+|rw_\w+|rm_\w+|lockmgr|critical_(enter|exit)|epoch_\w+|NET_EPOCH\w*|atomic_\w+|refcount_\w+|msleep|tsleep|cv_\w+|pthread_\w+|EVENTHANDLER\w*|eventhandler_\w+|MOD_UNLOAD)\b
-->
# Sleeping, locking, and concurrency checks

Read these checks when the patch changes kernel code, or code that takes
locks, sleeps, waits, uses atomics or reference counts, or registers
hooks. Each check is a question to investigate; report a finding only
with a concrete trigger and failure. "In tree" notes were read in `main`
at 4dc5ef514432 (2026-11-24) and fabdac3abcbb0 (2026-11-13).

## Call that can sleep under a mutex

- **When:** code runs with a mutex held.
- **Check:** do the callees, not only the lines in the diff, allocate with
  `M_WAITOK`, wait for I/O, or call `copyin()`, `copyout()`, or `msleep()`
  on another lock? Was the console of the test run read for `WITNESS`
  lines?
- **Finding:** a sleep with a mutex held. For an allocation from a zone
  `WITNESS` prints a warning and the run goes on, so the tests pass; the
  panic comes when the allocation really sleeps.
- **Fix:** allocate before locking; `M_NOWAIT` with a fallback; or an sx
  lock.
- **In tree:** `g_stripe` and `g_shsec` allocate with `M_NOWAIT` in their
  start routines, which run in `g_down` with `THREAD_NO_SLEEPING`.

## Existing code moved into a critical section or an epoch

- **When:** a change puts existing code inside `critical_enter()`, a spin
  lock, or an epoch section.
- **Check:** does any callee call `malloc()`, `free()`, or `realloc()`, on
  the rare branches as well (a pool that ran empty, a surplus object given
  back)? Does a callee sleep?
- **Finding:** `malloc(9)`, `free(9)`, and `realloc(9)` assert "called
  with spinlock or critical section held", whatever the wait flag.
  `epoch_enter()` (a non-preemptible epoch) is a critical section, so the
  same applies there. A preemptible epoch (`NET_EPOCH`) only marks the
  thread as not sleeping: an `M_WAITOK` allocation asserts, but `M_NOWAIT`
  and `free()` are allowed. Short tests miss the rare branch, and without
  `INVARIANTS` nothing reports it.
- **Fix:** allocate before the section and free after it, or keep the
  objects in a private pool.

## Wait under a lock that the wakeup needs

- **When:** code waits with a lock held: for I/O, for a count to drop, for
  an item of a limited zone, or for another object's lock.
- **Check:** which event ends the wait, in which thread, and which locks
  does that thread take first? Is there anything that causes the event, or
  does the loop only `pause()`?
- **Finding:** a deadlock. Examples of the event: a write completion that
  runs `b_iodone` before the output count is dropped; a free into a zone
  at its `uma_zone_set_max()` limit; a second vnode locked against the
  order of lookup and rename.
- **Fix:** wait before taking the lock; take the other lock with
  `LK_NOWAIT` and skip; allocate with `M_NOWAIT`.
- **In tree:** `bufdone()` calls `b_iodone` before `bufobj_wdrop()`.
  `softdep_request_cleanup_flush()` takes each other vnode with
  `LK_EXCLUSIVE | LK_NOWAIT`.

## Test and update under different locks

- **When:** code reads a flag or state without its lock and then calls a
  setter; or one bit of a flag word serves as a lock.
- **Check:** is the decision made again under the lock the setter takes?
  Does every read-modify-write of the word, for any bit, hold the mutex
  that guards the lock bit?
- **Finding:** two threads both see "not set" and both set; a setter that
  asserts the old state panics. An unlocked `flags |= X` can store a stale
  lock bit back; the lock is then held by nobody, and `WITNESS` does not
  see it.
- **Fix:** test again under the lock, or use the conditional setter; change
  the whole word under one mutex.
- **In tree:** `vn_irflag_set()` asserts, `vn_irflag_set_cond()` does not.
  `sys_pipe.c` changes `PIPE_LOCKFL` with the pipe mutex held.

## Memory rewritten while others read it

- **When:** a function fills a live shared structure in place (`bzero()`
  plus assignments), or starts an asynchronous write from memory that
  other code updates.
- **Check:** list every reader and writer. Is each one excluded until the
  last assignment, or until the write has completed?
- **Finding:** readers see a zeroed or half-filled state. A device reads
  the memory at some point during the write, so the disk gets a mix of two
  states, such as a checksum that does not match its body.
- **Fix:** fill a local copy and copy it in under the readers' lock; write
  a private copy taken under the lock.
- **In tree:** `ffs_sbupdate()` copies the superblock into a buffer under
  `UFS_LOCK`; `ffs_sbput()` computes `fs_ckhash` on the copy.

## Object used after its lookup lock is dropped

- **When:** code looks an object up and uses it after the lookup lock is
  dropped, or without one; or tests `obj->state` and then takes a
  reference.
- **Check:** what keeps the object alive until the last use, the moment
  before the reference included? What does the free path wait for?
- **Finding:** use after free. A critical section stops preemption on one
  CPU only. A count inside the object does not protect the path that leads
  to it: a destroyer can see 0 between the test and the increment.
- **Fix:** a lifetime from outside (lock, epoch, type-stable memory);
  acquire if not zero, test again, back out.
- **In tree:** `fget_unlocked()` uses `refcount_acquire_if_not_zero()` and
  then checks the table again.

## Copy-out from an object after its lock is dropped, or under it

- **When:** a system call copies fields of a kernel object to userland.
- **Check:** is the source of each `copyout()` a local copy, or a pointer
  into the object (`mod->name`) that is used after the unlock? Is a lock
  held across `copyin()` or `copyout()`?
- **Finding:** after the unlock the object can be freed, and `copyout()`
  reads freed memory (7f8c2056db1e). Keeping the lock over the copy lets a
  user hold it for ever with a page fault that is never resolved
  (1ebf46ecb627).
- **Fix:** allocate a kernel buffer, fill it under the lock, unlock, then
  one `copyout()`.
- **In tree:** `kern_modstat()` and `freebsd32_modstat()`.

## Store, then load, without a full fence

- **When:** two sides each store one variable and then load the other's (a
  count and a pointer, a flag and a queue).
- **Check:** is there a full fence between the store and the load on both
  sides?
- **Finding:** acquire and release do not order a store before a later
  load, not on x86 either. Both sides can read the old value.
- **Fix:** `atomic_thread_fence_seq_cst()` on both sides. Where one side is
  hot, `atomic_interrupt_fence()` there and `cpus_fence_seq_cst()` on the
  rare side.
- **In tree:** the rms lock in `kern_rmlock.c` uses the second form.

## Done announced, or count dropped, before the last access

- **When:** a thread tells a waiter that it is done, or drops a count a
  destroyer waits for.
- **Check:** does it touch the object, its lock, or module code after that?
- **Finding:** the waiter can free the object, or unmap the module, in
  between.
- **Fix:** announce with the lock held and do nothing after the unlock;
  drop the count last. To end a kernel process, sleep on its
  `struct proc`, which `kproc_exit()` wakes; for a thread from
  `kthread_add()`, sleep on its `struct thread`, which `kthread_exit()`
  wakes. Both wakeups run from kernel code.
- **In tree:** `ald_shutdown()` in `kern_alq.c` sleeps on `ald_proc`.

## Unload while a hook is being called

- **When:** a module stores a function pointer that the kernel calls, and
  clears it on unload; or frees through an epoch.
- **Check:** how does unload wait for a thread that read the pointer before
  the clear? Are epoch callbacks drained before what they use is
  destroyed?
- **Finding:** the thread runs into unmapped text or freed data.
- **Fix:** `eventhandler(9)`; a count around the call that unload drains,
  with the fences of "Store, then load, without a full fence"; or, where
  the hook does not
  sleep, a critical section around the call and `quiesce_all_critical()`
  after the clear.
- **In tree:** `eventhandler_deregister()` sleeps until no invocation of
  the list is still running; `eventhandler_deregister_nowait()` and
  `EVENTHANDLER_DEREGISTER_NOWAIT()` do not wait. `if_bridge`, `if_tuntap`, `if_wg`, and `if_ovpn` call
  `NET_EPOCH_DRAIN_CALLBACKS()`.
