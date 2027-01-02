# Research plan: an optimizing JIT ported from LibJS

Status: plan, written on 2026-12-31. Nothing is implemented yet.

This is research. It does not change the rule in
[CONTRIBUTING.md](../CONTRIBUTING.md#no-jit-compiler): Ombrine ships no
JIT unless a complete, machine-checked security proof covers what it
generates. The work happens on an experimental branch outside `main`.
There, compilation needs the `experimentaljit` build tag, and running
native code in the process also needs `jitlocal`. Release builds never
include either.

The plan ports the optimizing JIT of LibJS, Ladybird's JavaScript engine,
to Go. Everything is written in Go, plus Go assembly trampolines: no
Rust, no cgo and no new dependencies.

## Why LibJS

We compared JavaScript engines on 14 replays of browser games: game logic
run without rendering or audio, 8 warmup calls and then 16 timed calls,
on one core of a Ryzen 7 5700G. Steady-state throughput, as a percentage
of V8 (Node 22):

| Engine | Throughput |
|---|---:|
| V8, all tiers | 100% |
| LibJS JIT | 109% |
| V8, Sparkplug only | 61% |
| LibJS interpreter | 46% |
| V8 jitless | 42% |
| Ombrine | 16% |

On JetStream, ARES-6 and Octane, LibJS's JIT reached 52–62% of V8 (one
round).

LibJS has a single optimizing tier and no baseline tier. Its compiler is a
pure function of a plain-data snapshot of the function and the
interpreter's caches: it never touches the heap. That makes it suitable
both for a port and for checking what it produces.

## Source and licence

- Compiler: Ladybird `Libraries/LibJS/JIT/Rust`, about 92,000 lines of
  Rust.
- Runtime side: `Libraries/LibJS/Rust/src/jit`, about 16,000 lines.
- Revision: `295a36096cc59d9c22a1538a1e893ac388ad6947`.
- Licence: BSD-2-Clause, which is compatible with Apache-2.0.

Every ported file keeps the upstream notice, `Copyright (c) 2026-present,
the Ladybird developers`, and the BSD-2-Clause identifier, and credits the
model that did the port instead of adding a copyright line of ours.
THIRD_PARTY_NOTICES and
about:credits gain a LibJS entry with the full BSD-2-Clause text and
disclaimer.

The README says Ombrine is not built on Ladybird. That sentence must change
before any of this ships.

## What ports and what is rewritten

| LibJS part | Lines | Plan |
|---|---:|---|
| Assemblers (x86-64, AArch64), buffers, relocations | 13.5k | Port. |
| IR, optimization passes, register allocator | 22k | Port. They are target independent. Keep the IR verifier and the register allocator's simulator. |
| Code generation | 27k | Port. Rewrite the value layout, the object-model probes and the runtime calls (see below). |
| Snapshot, artifact and code tables | 5k | Port the plain-data types and adapt them to Ombrine. |
| Bytecode-to-IR builder | 23k | Rewrite for Ombrine's stack bytecode, caches and feedback, following LibJS's structure. |
| Runtime: tier-up, entry, exits, calls, invalidation | 16k | Rewrite for Ombrine's frames and VM. |

LibJS's bytecode decoder generator, its ABI layout crate and its
disassembler dependencies are not needed. Ombrine has its own bytecode,
Go's `unsafe.Offsetof` gives the layouts, and the assembler tests compare
against golden bytes produced by `llvm-mc`.

## Running native code next to Go's garbage collector

LibJS's garbage collector scans native stacks conservatively, and its
compiled code calls C++ runtime functions directly. Go allows neither.
Go's collector scans precisely and runs concurrently with write
barriers, and native code cannot call Go functions. A prototype on Go
1.27 checked the model below:

- Native code called a Go helper two million times in a row, at 34 ns per
  call. This held under allocation pressure, a forced collection every
  millisecond and profiling signals, with correct results throughout.
- Native code then ran for 1.4 seconds while another goroutine called
  `runtime.GC()` in a loop. No collection cycle completed in that time.

The rules that follow:

1. **Compiled code runs on its own stack.**
   - Each activation has its own memory-mapped stack, with a guard page.
     Native code never runs on a goroutine stack.
   - To call into the runtime, compiled code parks its stack and returns
     to a Go trampoline with a request. Go runs the helper and resumes the
     compiled code after the call.
   - Calls between compiled functions stay native.
2. **A collection cycle cannot start or finish while compiled code
   runs.** Both steps stop the world, and stopping the world waits until
   the native code returns to Go. Go does not preempt the native code
   either, because its addresses are not safe points.
3. **Compiled code runs only outside the mark phase.**
   - The compiled prologue reads the runtime's write-barrier flag, and so
     does the code after every helper call. That check comes before any
     pointer store, including the stores that publish roots for a
     bailout.
   - If the flag is set, the code returns to the interpreter. This counts
     as an exit, not as a failed speculation.
   - So compiled code never needs a write barrier.
   - The check has to be in the native code, not in Go before entering
     it: the prototype caught a cycle starting in that window.
   - The flag is a runtime internal. Go exposes no public way to ask
     whether a mark phase is running, so the supported toolchain and
     targets are pinned, and the layout is rechecked on every Go
     upgrade.
4. **Every reference is published, decoded, before Go runs.**
   - Go never scans the JIT stack, native registers or memory-mapped
     storage, and it doesn't recognize a NaN-boxed pointer as a pointer.
   - At every transition to Go, compiled code writes every live reference
     into the activation's root storage as a real pointer, either a
     `[]Value` or a `[]unsafe.Pointer` on the Go heap. This applies to
     helper calls, interrupts, exits, failed speculations and returns to
     the interpreter. Each reference is untagged first, and boxed again
     after the helper.
   - "Every live reference" means:
     - values in callee-saved registers, because LibJS's calls only
       clobber caller-saved registers, and its slow paths can preserve
       registers;
     - values in the frames of every suspended compiled caller, not only
       the current function;
     - object constants embedded in the code, which the code's own
       record keeps alive;
     - the owners of derived addresses, such as a typed array whose data
       the code addresses, following LibJS's rule that a node using a
       derived address also takes its owner as an input.
   - The register allocator and code generator emit this publication
     explicitly, as a stack map per call site, and the regalloc verifier
     checks it. It is not a side effect of spilling.
   - Compiled code never keeps a Go stack address or a saved `uintptr`
     across a helper: goroutine stacks move.
   - The root storage must itself stay reachable. Being on the Go heap
     doesn't make an object a root: Go keeps it only while something it
     traces still points to it. So the activation, which owns its root
     storage, the records of its suspended compiled callers and the code
     records that hold embedded constants, is owned by ordinary Go state:
     the trampoline loop's frame, with `runtime.KeepAlive` after each
     resume. It stays owned across every helper call and exit until its
     references have been read back by the native code or handed over to
     interpreter frames. A pointer to it held only on the parked native
     stack or in memory-mapped storage doesn't count.
5. **Native time is bounded by the code itself.**
   - Compiled code holds off the collector, and another goroutine can't be
     relied on to interrupt it: with `GOMAXPROCS=1`, or with compiled
     code on every P, a timer goroutine never gets to run.
   - So every loop back edge and every compiled function entry
     decrements a budget counter in the activation. At zero the code
     returns to Go, where the scheduler and a pending collection can run,
     and resumes afterwards. The VM's interrupt flag, used to stop a
     script, is checked at the same points.
   - Compiled recursion is bounded by the JIT stack's size, checked in
     each prologue. Long native paths without loops, such as inlined
     builtins over large arrays, also count against the budget.
   - LibJS's interrupt-check elimination lets some inner loops run for
     seconds without a check. It is not ported unchanged: a loop may drop
     its check only if a constant trip count bounds it within the budget.
6. **Go's reserved registers stay valid at every instruction.**
   - On arm64, Go keeps the current goroutine in R28, and the signal
     handler reads it at any instruction. LibJS's AArch64 allocator uses
     x28, so the port removes it from the allocatable set, as well as
     R18 (the platform register) and any register the Go ABI fixes.
   - On amd64, Go's signal handler finds the goroutine through
     thread-local storage. Code generation still keeps R14 and X15 as Go
     expects them at the trampolines.
   - Tests deliver profiling and preemption signals at the trampolines'
     transition instructions as well as in compiled code, on both
     architectures. An amd64 test does not count as evidence for arm64.
7. **Values are NaN-boxed inside compiled code**, as in LibJS, so the IR,
   the register allocator and most of the code generator stay as they
   are.
   - Ombrine's 24-byte `Value` is converted whenever compiled code loads
     from or stores to frames, properties and elements.
   - Kinds with no NaN-box encoding make the load exit.
8. **Go memory moves only while Go code runs.**
   - A helper call can reallocate property, element and stack slices.
   - Compiled code reloads those pointers after every call.

The prototype only shows that the coroutine calls and the GC-phase
argument hold on amd64, with integers. Rules 4 to 6 need their own
stress tests (WP-4): pointers that survive only in callee-saved
registers and root storage across collections, finalizers and weak
references, and signals on arm64.

## Packages

On the experimental branch, the compiler lives under
`experimental/jit/opt/`:

- `asm`, with `asm/amd64` and `asm/arm64`
- `ir`
- `passes`
- `regalloc`
- `snapshot`
- `builder`
- `codegen`
- `rt`, for JIT stacks, trampolines and the helper protocol

The VM side lives in package `js`, in files named `opt_*.go`: snapshot
extraction, tier-up, exits translated into interpreter frames, runtime
helpers and invalidation.

The compiler never imports `js`. It sees only the snapshot, as in LibJS.
Each ported Go file matches one Rust module, so upstream changes can be
merged file by file.

## Work packages

Each package is sized for one contributor or agent. A package ports
LibJS's unit tests together with its code.

**Wave 1** (independent):

| WP | What |
|---|---|
| 0 | Scaffolding, notices, build and golden-byte scripts |
| 1 | x86-64 assembler |
| 2 | AArch64 assembler |
| 3 | IR |
| 4 | Runtime core: JIT stacks, trampolines for amd64 and arm64, helper protocol, mark-phase check, root publication, execution budget, and stress tests for rules 3 to 6 |
| 5 | A mapping spec: each Ombrine opcode to IR, the stack bytecode to SSA, Ombrine's caches to LibJS's cache consumers, the snapshot types and the layout table |

**Wave 2:**

| WP | What |
|---|---|
| 6 | Passes |
| 7 | Register allocator |
| 8 | Snapshot extraction |
| 9 | Builder core: locals, arithmetic, branches, loops, frame states |

**Wave 3** (first end-to-end tier):

| WP | What |
|---|---|
| 10 | Code generator core: entry, exits, the value boundary, numbers, branches, interrupt checks, helper calls |
| 11 | Integration with the interpreter: tier-up, entry, exits |

**Wave 4** (one package per area, plus arm64 parity):

- named properties and shapes
- keyed access and elements
- calls and inlining
- allocation and escape analysis
- strings
- environments and globals
- intrinsics
- exceptions and generators
- dependencies and invalidation
- DataView, Atomics and BigInt

**Wave 5:**

- differential testing of the JIT against the interpreter, under LibJS's
  stress modes, with a program generator
- performance runs on the game replays and benchmark suites
- what to do with the current experimental JIT
- a plan for the security proof: a Lean-verified checker of the emitted
  code that covers memory bounds, jump targets, exits through the
  trampolines, the mark-phase checks and W^X

## Milestones

| Milestone | Contents | Proof |
|---|---|---|
| M0 | Waves 1 and 2 | Runtime core stress test passes; assembler tests match `llvm-mc` |
| M1 | Wave 3 | Numeric functions compile, give the interpreter's results and run faster than the interpreter |
| M2 | Wave 4 | The 14 game replays run correctly in the new tier, at least 3 times faster than the interpreter |
| M3 | Wave 5 | 24 hours of differential fuzzing without a mismatch, crash or hang; at least half of LibJS's throughput on the game replays |

The rule of [CONTRIBUTING.md](../CONTRIBUTING.md#no-jit-compiler) holds at
every milestone. None of this reaches a release build without the
complete security proof.
