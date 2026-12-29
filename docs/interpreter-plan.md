# Ombrine interpreter performance plan

Starting point is main at `b4ede4ba4` on 2026-12-29. Work stays on
`perf/interpreter-0.7` until integration is requested. The goal is lower
latency and allocation traffic on ordinary stock builds, including devices
where executable memory is unavailable.

## 1. Measure the shared VM changes

Build an untagged jsrun from the starting point. Import the following
changes individually from the JIT worktree so each can be tested or
removed independently. The hashes identify the original commits.

| Area | Source | First check |
|---|---|---|
| Short decimal parsing | 9d1a2c444 | Signs, negative zero and fallback syntax |
| Immutable symbol switches | a1589beb0 | Identity, duplicates and mutable bindings |
| Private RegExp results | a29d6a9bb | Captures, lastIndex and escaping values |
| Numeric property updates | ae435753b | Earthflax, accessors and coercions |
| Dictionary write hints | 505456931 | Cinderwatch, HexGL and changed descriptors |
| Small negative integer strings | 29cbd6a9e | Conversion boundaries and sharing |
| Bounded Map and Set reuse | 0ffdca58f | Pirate Fleet Commander, iteration and retained capacity |
| Three inline object slots | 4b79a3221 | Pumpkin Hunt, growth and memory accounting |
| Default arguments and receiver stores | e73595c1b | Undefined arguments, setters and prototype changes |

Run the full JS package tests and the self-checking benchmark corpus.
Compare the combined build with the starting binary on all 14 pc4 game
replays. Use the same scripts, CPU, build flags and seeds. Alternate
process order in pairs. Record the median paired elapsed change and
win count per workload. Repeat apparent regressions with more pairs and
isolate the responsible change before recommending integration. Previous
JIT timings motivate experiments but do not predict stock results.

## 2. Try one interpreter change at a time

Start each trial from the last accepted stock build. Profile that build
before choosing a shortcut. Keep game scripts unchanged for decisions.

| Order | Experiment | Evidence to collect |
|---|---|---|
| 1 | Reduce overhead forwarding arguments to small methods | Count existing quick returns and frame setup in Murk and Astray. Check the cost on unrelated calls. |
| 2 | Combine dense element and own field loads | Measure the nearest-point loop in Turbo Kart Rally. Preserve hole, prototype and getter behavior. |
| 3 | Reduce callback setup in array iteration | Measure Earthflax and test length changes, deleted elements and exceptions. |
| 4 | Reduce constructor forwarding and initialization cost | Profile Astray allocations and test replacement constructors and observable writes. |
| 5 | Reduce temporary pair allocation | Confirm pair lifetime and identity in Murk before attempting storage reuse. |
| 6 | Specialize numeric Map and Set operations | Measure actual key types first. Check NaN, signed zero and iterator order. |
| 7 | Fuse frequent arithmetic and property updates | Count remaining hot sequences after phase 1. Check debug stepping and fallback. |

The earlier Murk JIT guard saved about 4% there and hurt Earthflax and
2048. Include both controls in the first trial. Avoid a new dispatch
case unless the measured benefit survives the cost on unrelated code.

## 3. Decide what to carry forward

For every candidate, record the base, trial, checked answers, timings,
allocation counts where relevant and rejected alternatives. Recheck
mixed results with a same-binary switch when feasible. Inspect cold
startup and representative browsing interactions separately from warm
shell throughput. Repeat promising results on a target device before
making platform-wide claims. Keep the ordinary fallback and debugger
semantics intact. Leave inconclusive prototypes out of the landing set.

## Trial log

[First stock comparison and follow-ups](interpreter-pc4.md) cover the nine
imports and the first call profiles. Isolate regressions before adding
more work to the dispatch loop.

[Follow-up measurements](interpreter-dispatch.md) cover the isolated
imports, object growth and numeric squares. The next trial should profile
Murk's tile lookup with the updated interpreter and test a general
indexed-load improvement on an unrelated workload as well.
