# Catchable interrupts with staged escalation (Issue #814)

[日本語版はこちら](interrupt-catchable-814-ja.md)

## Problem

A host (asagao-browser) runs page jobs under a watchdog. When a job
exceeds its time limit the host calls `Runtime.Interrupt`, which raises
an *uncatchable* `InterruptedError`: the VM unwinds with a Go panic, so
JavaScript `catch` and `finally` blocks do not run in the normal way.
The finally-only propagation added for this issue lets `finally`
blocks execute while the interrupt unwinds, which is enough for
scheduler-style cleanup, but real React 18 still does not recover:
ReactDOM restores its `executionContext` in straight-line code after a
`do { try { workLoop } catch { handleError } } while (true)` loop, so
recovery requires the interrupt to be deliverable to a `catch` block.

Making `Interrupt` itself catchable is not an option: its uncatchable
contract is established and tested (a host function that interrupts
inside a JS `try/catch` loop must still surface `InterruptedError` to
Go). So the catchable form is a separate, opt-in API with staged
escalation.

## Design

### New API: `Runtime.InterruptCatchable(v)`

Escalation is staged per job. The stage state lives in the VM and is
reset by `ClearInterrupt()` and when control returns to the outermost
Go caller (`leave` / `leaveAbrupt`), which are the only job boundaries
the engine can see; hosts that run several jobs on one runtime (asagao)
already call `ClearInterrupt()` after every job.

1. **Soft (first `InterruptCatchable`)**: the interrupt is delivered as
   a catchable JavaScript exception — an `Error` instance whose `name`
   is `"InterruptError"` and whose `message` is the interrupt value
   rendered as a string. `catch` and `finally` run with ordinary
   exception semantics. If the exception propagates uncaught to a Go
   boundary or the top of the stack, the Go caller receives the
   original `*InterruptedError`, not a plain `*Exception`, so existing
   host error handling is unchanged.
2. **Hard (second `InterruptCatchable`, or a plain `Interrupt` while a
   soft interrupt is in flight or was caught)**: the interrupt becomes
   uncatchable, with the finally-only propagation of the earlier
   prototype. The Go caller receives `*InterruptedError`.
3. **Fatal (any interrupt request while a hard interrupt is
   unwinding)**: immediate panic; `finally` blocks are abandoned. This
   is the fail-safe for a `finally` block that itself never finishes.

A new exception thrown from a `catch` or `finally` block supersedes
the soft interrupt (ordinary JS semantics), but it does **not** reset
the escalation: the "a soft interrupt was already delivered" fact is
kept until the job boundary, so a script cannot regain a fresh soft
stage by throwing its own errors.

A hard interrupt, by contrast, is **not** an ordinary JS exception and
cannot be discarded by abrupt completions in a `finally` block: an
exception thrown from the `finally` block is discarded and the
interrupt keeps unwinding, and `return`, `break`, or `continue` that
would leave the `try` from inside its `finally` block rethrow the
interrupt instead of swallowing it. (For the soft stage and for
ordinary exceptions, all of these keep their usual JS semantics.)
Without this, a single `finally { return ...; }` would cancel a host
abort completely.

Requests that accumulate before delivery keep their force: if several
`InterruptCatchable` calls arrive while the job cannot reach a
safepoint (for example while it is stuck in a native Go call and the
host's staged timers keep firing), the delivery at the next safepoint
is hard directly, not soft. A pending request also survives the stage
reset at a job boundary: the reset is skipped while a request is
pending, so a request issued just before a run returns is delivered,
with its accumulated count, to the next run.

The soft error's `name` is defined as an own data property of the
error object rather than assigned through `[[Set]]`, so constructing
the interrupt cannot run a page-installed setter.

### Why an identifiable error

The delivered value is an `Error` with `name === "InterruptError"`.
Libraries do not need to identify it — React's recovery works because
it treats *every* thrown value uniformly — but hosts, tests, and page
scripts can distinguish a watchdog interrupt from a genuine bug, which
an anonymous `Error` would make impossible. Identification is
advisory only: nothing in the engine trusts the name (a page can forge
it), and protection against swallowing is the hard stage, not the
name.

### Plain `Interrupt` is unchanged

`Interrupt(v)` keeps its contract: uncatchable, finally blocks run
while it unwinds (see the finally-propagation notes in `runtime.go`),
and a second interrupt abandons the unwinding. Memory-limit watchdogs
keep using it: memory is a process-global resource, and letting a job
catch a memory interrupt and keep allocating risks an OOM for the
whole host. The memory decision is already exact (the watchdog
collects before interrupting), unlike a time limit, which cannot
distinguish "slow but recovering" from "stuck".

### Host staging (asagao-browser)

The per-job time watchdog becomes three staged timers with limit `L`
(default 5s):

| Stage | At | Action |
|---|---|---|
| soft | `L` | `InterruptCatchable("time limit exceeded")` |
| hard | `L + L` | `InterruptCatchable` again (VM escalates to hard) |
| fatal | `L + L + min(1s, L)` | `InterruptCatchable` again (VM escalates to fatal) |

The soft grace equals `L`: a library's error handling plus a retry
render can itself take seconds, and a short grace (e.g. 1s) would kill
legitimate recovery mid-retry and recreate the original bug. The hard
grace is short because a hard unwind is expected to complete quickly;
the fatal stage only fires if it does not. The worst case for one job
is therefore bounded at `2L + min(1s, L)` (11s at the default), and
only jobs that catch the soft interrupt and keep running ever consume
more than `L`. The staged timers belong to the per-job guard and are
disarmed when the job ends, so a previous job's stages can never fire
into the next job.

## Limitations

- Interrupts are only detected at JS safepoints; a job stuck inside a
  native Go (host) function is not interrupted by any stage, as
  before.
- A soft interrupt that is caught is invisible in the job's return
  value by design; the host logs the stage transitions instead.
