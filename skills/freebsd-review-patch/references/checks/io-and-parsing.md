<!--
paths: sys/geom/** sys/cam/** sys/dev/** sys/fs/** sys/ufs/** sys/net/** sys/netinet/** sys/netinet6/** sys/netpfil/** sys/kern/vfs_bio.c
patch: \b(m_pullup|mtod|m_copydata|bio_\w+|g_io_\w+|bufdone|brelse|b_iodone|B_INVAL|dxfer_len|resid)\b
-->
# I/O and data from outside checks

Read these checks when the patch issues or completes I/O requests, handles
buffers or mbufs, or parses data that arrives from a device, the network,
or a file. Each check is a question to investigate; report a finding only
with a concrete trigger and failure. "In tree" notes were read in `main`
at 4dc5ef514432 (2026-11-24).

## Short transfer without an error

- **When:** code issues its own bio or read and uses the result.
- **Check:** is the transferred length compared with the length that was
  requested, and not with a field the lower layer may change?
- **Finding:** `g_io_check()` shortens `bio_length` itself at the end of
  the provider, and a request that starts there completes with 0 bytes and
  no error. The caller uses memory that was never read.
- **Fix:** keep the requested length and fail a shorter transfer.
- **In tree:** `g_read_data()` compares `bio_completed` with its argument.

## Parent completed by summed lengths

- **When:** a completion routine folds several children into a parent.
- **Check:** does it count the children? Are the updates of the parent
  under a lock or atomic?
- **Finding:** a failed child adds no length, so the sum is never reached
  and the waiter sleeps for ever. Children complete on several CPUs at
  once when direct completion is in use; an unlocked count is lost or
  reached twice.
- **Fix:** count children, keep an error, lock or use atomics.
- **In tree:** `g_concat_done()` holds `sc_completion_lock`;
  `aio_biowakeup()` uses atomics and `refcount_release()`. `g_std_done()`
  counts without a lock.

## Write that fails for ever

- **When:** a strategy or completion routine fails a write with an error
  that will not go away.
- **Check:** is `B_INVAL` set before the buffer is released? Does a later
  system call on the file report the loss?
- **Finding:** `brelse()` marks a failed write dirty again unless
  `B_INVAL` or `B_INVALONERR` is set, or the error is `ENXIO` and the
  buffer has no soft-updates dependencies (`b_dep`). The buffer fails again
  without end, and enough of them make writers sleep in `bwillwrite()`.
- **Fix:** set `B_INVAL` (or `B_INVALONERR` before the write), keep the
  error for the next call; retry only transient errors, with a bound.
- **In tree:** `ncl_doio()` in the NFS client sets `B_INVAL` for a write
  error it does not retry.

## Length field taken from the data being parsed

- **When:** code walks a response or packet by a length that is inside it.
- **Check:** is the walk bounded by the bytes that arrived? Does the field
  count itself? Are only whole entries read?
- **Finding:** a read past the valid data or past the buffer.
- **Fix:** valid = min(field plus what it does not count, bytes received);
  loop while a whole entry fits.
- **In tree:** `da(4)` takes the valid length from
  `csio->dxfer_len - csio->resid`.

## m_pullup()

- **When:** a change adds `m_pullup()`, makes its length a constant, or
  reads packet data with `mtod()` on the output path before the driver.
- **Check:** is the packet known to be that long? Is the old pointer unused
  after `NULL`? Can the chain hold unmapped (`M_EXTPG`) mbufs?
- **Finding:** `m_pullup()` frees a chain that is shorter, so a valid short
  packet is dropped; a second `m_freem()` is a double free. Unmapped mbufs
  trip an assertion under `INVARIANTS`; without it the copy reads from an
  invalid address.
- **Fix:** bound by `m_pkthdr.len`; pull up headers only; `m_copydata()`
  or `mb_unmapped_to_ext()` for payload.
- **In tree:** pf calls `mb_unmapped_to_ext()` before `m_unshare()`.
