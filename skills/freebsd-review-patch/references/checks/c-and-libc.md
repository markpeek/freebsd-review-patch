<!--
paths: *.c *.h *.cc *.cpp *.cxx *.hpp *.y *.l
patch:
-->
# C and libc checks

Read these checks when the patch changes C or C++ code. Each check is a
question to investigate; report a finding only with a concrete trigger
and failure. "In tree" notes were read in `main` at 4dc5ef514432
(2026-11-24).

## Product passed to an allocator

- **When:** a product or a sum is passed to `malloc()`, `realloc()`, or
  `malloc(9)`.
- **Check:** can a factor come from input? Is the multiplication checked or
  done by the allocator? In the kernel: does a count from userland have a
  bound of its own?
- **Finding:** the product wraps, the allocation succeeds small, and the
  loop after it writes past the end. `mallocarray(9)` is not a check for
  userland input: on overflow it panics.
- **Fix:** `reallocarray()` or `calloc()`; in the kernel a bound on the
  count first, then `mallocarray()`.
- **In tree:** `mallocarray()` calls `panic()` when `ckd_mul()` reports an
  overflow.

## Return value of snprintf() used as a length

- **When:** the return value of `snprintf()` is added to a cursor or used
  as a length, or is ignored where the output must be complete.
- **Check:** is it compared with the size before it is used? Can the cursor
  pass the end of the buffer?
- **Finding:** `snprintf()` returns the length the output would have had,
  in the kernel too. After one truncation the cursor is past the end and
  the remaining size converts to a huge `size_t`.
- **Fix:** test before adding; or `sbuf(9)`, where `sbuf_finish()` reports
  an overflow.
- **In tree:** `SNPARGS()` in `sys/netpfil/ipfw/ip_fw_log.c` makes the size
  0 once the cursor has passed the end.

## Text converted to a number

- **When:** `atoi()`, `sscanf("%d")`, `strtol()`, or a sibling reads text
  from outside the program.
- **Check:** are "no digits", trailing characters, overflow, and the range
  of the target type each rejected? Is `errno` set to 0 before `strtol()`?
  Is a leading `-` rejected for `strtoul()`?
- **Finding:** `atoi()` has no error return. A stale `ERANGE` is read as an
  overflow. A `long` stored in an `int` wraps. The kernel's `strtol()` has
  no `errno` at all.
- **Fix:** `strtonum()` in userland. In the kernel compare the result with
  the limit the code has, which must be below `LONG_MAX`.
- **In tree:** `strtonum()` makes all the tests in one call; the kernel's
  `strtol()` (`sys/libkern/strtol.c`) returns `LONG_MAX` or `LONG_MIN` on
  overflow and reports nothing.

## Duration taken on the wall clock

- **When:** two time readings are subtracted, or a reading is compared with
  a deadline.
- **Check:** do both come from the same clock, and is it monotonic
  (`CLOCK_MONOTONIC`; `getsbinuptime()`, `time_uptime` in the kernel)?
- **Finding:** `time()`, `gettimeofday()`, and `CLOCK_REALTIME` step when
  the clock is set. The difference is wrong by the step, and a timeout
  fires at once or never.
- **Fix:** the monotonic clock for both; the wall clock for time stamps.

## Random numbers in the kernel

- **When:** a kernel change calls `random()`, writes a generator of its
  own, or reduces a random value with `%`.
- **Check:** must the value be unpredictable (key, identifier, port,
  cookie)?
- **Finding:** `random()` is not for unpredictable values: it returns the
  low 31 bits of `prng32()`. `random(9)` calls it deprecated and obsolete.
  `%` skews a range that does not divide the generator's.
- **Fix:** `arc4random()`, `arc4random_buf()`, `arc4random_uniform()` for
  unpredictable values; `prng(9)` for jitter and sampling.
